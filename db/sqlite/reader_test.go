package sqlite

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"
)

// sqliteCLI returns the system sqlite3 binary. It is used only as a test
// oracle; the engine itself never invokes it.
func sqliteCLI(t *testing.T) string {
	t.Helper()
	path, err := exec.LookPath("sqlite3")
	if err != nil {
		t.Skip("sqlite3 CLI is not available; it is only used as a test oracle")
	}
	return path
}

func runSQL(t *testing.T, path string, statements ...string) {
	t.Helper()
	command := exec.Command(sqliteCLI(t), path)
	command.Stdin = strings.NewReader(strings.Join(statements, ";\n") + ";\n")
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("sqlite3: %v\n%s", err, output)
	}
}

func querySQL(t *testing.T, path, query string) string {
	t.Helper()
	output, err := exec.Command(sqliteCLI(t), path, query).CombinedOutput()
	if err != nil {
		t.Fatalf("sqlite3 query: %v\n%s", err, output)
	}
	return strings.TrimSpace(string(output))
}

func TestReadBasicTable(t *testing.T) {
	path := filepath.Join(t.TempDir(), "basic.db")
	runSQL(t, path,
		`CREATE TABLE people (
			id INTEGER,
			name TEXT NOT NULL,
			score REAL,
			data BLOB,
			note TEXT
		)`,
		`INSERT INTO people VALUES (1, 'alice', 1.5, x'00ff', NULL)`,
		`INSERT INTO people VALUES (2, 'wörld', -2.25, x'deadbeef', '')`,
		`INSERT INTO people VALUES (3, '', 0.0, x'', 'text')`,
	)

	db, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer db.Close()

	table, ok := db.Table("people")
	if !ok {
		t.Fatalf("people not found in %v", db.Tables())
	}
	if table.RootPage < 2 {
		t.Errorf("root page = %d", table.RootPage)
	}
	if !strings.Contains(strings.ToUpper(table.SQL), "CREATE TABLE") {
		t.Errorf("sql = %q", table.SQL)
	}

	columns, err := db.Columns("people")
	if err != nil {
		t.Fatalf("Columns: %v", err)
	}
	wantColumns := []string{"id", "name", "score", "data", "note"}
	if len(columns) != len(wantColumns) {
		t.Fatalf("columns = %v", columns)
	}
	for i, want := range wantColumns {
		if columns[i].Name != want {
			t.Errorf("column %d = %q, want %q", i, columns[i].Name, want)
		}
	}

	type row struct {
		rowid  int64
		values []any
	}
	var rows []row
	if err := db.ScanTable("people", func(rowid int64, values []any) error {
		rows = append(rows, row{rowid: rowid, values: values})
		return nil
	}); err != nil {
		t.Fatalf("ScanTable: %v", err)
	}
	if len(rows) != 3 {
		t.Fatalf("rows = %d", len(rows))
	}
	first := rows[0]
	if first.rowid != 1 || first.values[0] != int64(1) || first.values[1] != "alice" {
		t.Fatalf("first row = %+v", first)
	}
	if score, ok := first.values[2].(float64); !ok || score != 1.5 {
		t.Errorf("score = %#v", first.values[2])
	}
	if blob, ok := first.values[3].([]byte); !ok || !bytes.Equal(blob, []byte{0x00, 0xff}) {
		t.Errorf("blob = %#v", first.values[3])
	}
	if first.values[4] != nil {
		t.Errorf("NULL note = %#v", first.values[4])
	}
	if rows[1].values[1] != "wörld" {
		t.Errorf("unicode text = %#v", rows[1].values[1])
	}
	if rows[2].values[1] != "" || rows[2].values[4] != "text" {
		t.Errorf("third row = %#v", rows[2].values)
	}

	// Differential check: the same aggregates computed by SQLite itself.
	output := strings.Split(querySQL(t, path, `SELECT count(*), sum(id), max(length(name)) FROM people`), "|")
	if len(output) != 3 {
		t.Fatalf("unexpected sqlite3 output %q", output)
	}
	var scannedCount, scannedSum int64
	maxLength := 0
	for _, item := range rows {
		scannedCount++
		scannedSum += item.values[0].(int64)
		if length := utf8.RuneCountInString(item.values[1].(string)); length > maxLength {
			maxLength = length
		}
	}
	if strconv.FormatInt(scannedCount, 10) != output[0] ||
		strconv.FormatInt(scannedSum, 10) != output[1] ||
		strconv.Itoa(maxLength) != output[2] {
		t.Errorf("differential mismatch: ours = %d/%d/%d, sqlite = %v",
			scannedCount, scannedSum, maxLength, output)
	}
}

func TestReadOverflowAndInteriorPages(t *testing.T) {
	path := filepath.Join(t.TempDir(), "big.db")
	runSQL(t, path,
		`PRAGMA page_size = 512`,
		`CREATE TABLE big (n INTEGER, label TEXT)`,
		`WITH RECURSIVE cnt(x) AS (
			SELECT 1
			UNION ALL
			SELECT x + 1 FROM cnt WHERE x < 1000
		)
		INSERT INTO big (n, label)
		SELECT x, printf('row-%d-', x) || replace(hex(zeroblob(300)), '00', 'ab') FROM cnt`,
	)

	db, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer db.Close()
	if db.PageSize() != 512 {
		t.Fatalf("page size = %d", db.PageSize())
	}

	var count, sum int64
	maxLength := 0
	var firstLabel string
	if err := db.ScanTable("big", func(rowid int64, values []any) error {
		count++
		sum += values[0].(int64)
		label := values[1].(string)
		if rowid == 1 {
			firstLabel = label
		}
		if len(label) > maxLength {
			maxLength = len(label)
		}
		return nil
	}); err != nil {
		t.Fatalf("ScanTable: %v", err)
	}
	if count != 1000 || sum != 500500 {
		t.Fatalf("count/sum = %d/%d", count, sum)
	}
	if !strings.HasPrefix(firstLabel, "row-1-") {
		t.Errorf("first label = %.20q", firstLabel)
	}

	output := strings.Split(querySQL(t, path,
		`SELECT count(*), sum(n), max(length(label)) FROM big`), "|")
	if len(output) != 3 {
		t.Fatalf("unexpected sqlite3 output %v", output)
	}
	if strconv.FormatInt(count, 10) != output[0] {
		t.Errorf("count = %d, sqlite = %s", count, output[0])
	}
	if strconv.FormatInt(sum, 10) != output[1] {
		t.Errorf("sum = %d, sqlite = %s", sum, output[1])
	}
	if strconv.Itoa(maxLength) != output[2] {
		t.Errorf("max length = %d, sqlite = %s", maxLength, output[2])
	}

	// A payload larger than a page needs the overflow chain and must decode to
	// exactly its original length.
	if maxLength <= 512 {
		t.Fatalf("test did not exercise overflow pages, max length = %d", maxLength)
	}
}

func TestReadSchemaWithIndexes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "schema.db")
	runSQL(t, path,
		`CREATE TABLE alpha (id INTEGER, name TEXT)`,
		`CREATE TABLE beta (id INTEGER, alpha_id INTEGER, value REAL)`,
		`CREATE INDEX beta_name_idx ON beta (alpha_id)`,
		`INSERT INTO alpha VALUES (1, 'one'), (2, 'two')`,
		`INSERT INTO beta VALUES (10, 1, 1.25), (11, 2, 2.5)`,
	)

	db, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer db.Close()

	tables := db.Tables()
	names := make([]string, len(tables))
	for i, table := range tables {
		names[i] = table.Name
	}
	if len(tables) != 2 || names[0] != "alpha" || names[1] != "beta" {
		t.Fatalf("tables = %v", names)
	}
	if tables[0].RootPage == tables[1].RootPage {
		t.Errorf("tables share root page %d", tables[0].RootPage)
	}

	var betaCount int
	if err := db.ScanTable("beta", func(_ int64, _ []any) error {
		betaCount++
		return nil
	}); err != nil {
		t.Fatalf("ScanTable: %v", err)
	}
	if betaCount != 2 {
		t.Errorf("beta rows = %d", betaCount)
	}

	if _, err := db.Columns("missing"); err == nil {
		t.Error("Columns accepted an unknown table")
	}
	if err := db.ScanTable("missing", func(int64, []any) error { return nil }); err == nil {
		t.Error("ScanTable accepted an unknown table")
	}
}

func TestScanStopsOnCallbackError(t *testing.T) {
	path := filepath.Join(t.TempDir(), "stop.db")
	runSQL(t, path,
		`CREATE TABLE items (id INTEGER)`,
		`WITH RECURSIVE cnt(x) AS (SELECT 1 UNION ALL SELECT x+1 FROM cnt WHERE x<10)
		 INSERT INTO items SELECT x FROM cnt`,
	)
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	stop := errors.New("stop")
	calls := 0
	err = db.ScanTable("items", func(int64, []any) error {
		calls++
		return stop
	})
	if !errors.Is(err, stop) || calls != 1 {
		t.Fatalf("err = %v, calls = %d", err, calls)
	}
}

func TestOpenErrors(t *testing.T) {
	dir := t.TempDir()

	badMagic := filepath.Join(dir, "bad.db")
	if err := os.WriteFile(badMagic, make([]byte, headerSize), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(badMagic); !errors.Is(err, ErrInvalidFormat) {
		t.Errorf("bad magic error = %v", err)
	}

	short := filepath.Join(dir, "short.db")
	if err := os.WriteFile(short, []byte("SQLite"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(short); !errors.Is(err, ErrInvalidFormat) {
		t.Errorf("short file error = %v", err)
	}

	truncated := filepath.Join(dir, "truncated.db")
	runSQL(t, truncated, `CREATE TABLE t (a INTEGER)`, `INSERT INTO t VALUES (1)`)
	data, err := os.ReadFile(truncated)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(truncated, data[:60], 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(truncated); err == nil {
		t.Error("Open accepted a truncated file")
	}

	// Missing files are created as empty databases, mirroring SQLite.
	created := filepath.Join(dir, "created.db")
	createdDB, err := Open(created)
	if err != nil {
		t.Fatalf("Open(missing) = %v, want a new database", err)
	}
	if err := createdDB.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(created); err != nil {
		t.Errorf("database was not created: %v", err)
	}
}

func TestWALIsDetected(t *testing.T) {
	dir := t.TempDir()
	original := filepath.Join(dir, "source.db")
	runSQL(t, original, `CREATE TABLE t (a INTEGER)`, `INSERT INTO t VALUES (1)`)

	data, err := os.ReadFile(original)
	if err != nil {
		t.Fatal(err)
	}
	due := filepath.Join(dir, "wal.db")
	// Mark the header as WAL mode (write and read versions 2).
	data[18] = 2
	data[19] = 2
	if err := os.WriteFile(due, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(due+"-wal", make([]byte, 32), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(due); !errors.Is(err, ErrWAL) {
		t.Fatalf("WAL error = %v", err)
	}

	// Without a pending WAL file the data is checkpointed and safe to read.
	if err := os.Remove(due + "-wal"); err != nil {
		t.Fatal(err)
	}
	db, err := Open(due)
	if err != nil {
		t.Fatalf("Open after removing WAL: %v", err)
	}
	defer db.Close()
	var rows int
	if err := db.ScanTable("t", func(int64, []any) error { rows++; return nil }); err != nil {
		t.Fatal(err)
	}
	if rows != 1 {
		t.Errorf("rows = %d", rows)
	}
}

func TestWithoutRowIDRead(t *testing.T) {
	path := filepath.Join(t.TempDir(), "kv.db")
	runSQL(t, path,
		`CREATE TABLE kv (k TEXT PRIMARY KEY, v TEXT) WITHOUT ROWID`,
		`CREATE INDEX kv_v ON kv (v)`,
		`INSERT INTO kv (k, v) VALUES ('a', 'one'), ('b', 'two')`,
	)
	db, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer db.Close()
	if _, ok := db.Table("kv"); !ok {
		t.Fatal("kv table not found")
	}
	var rows [][]any
	if err := db.ScanTable("kv", func(_ int64, values []any) error {
		rows = append(rows, append([]any(nil), values...))
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("rows = %+v", rows)
	}
	byKey := make(map[string]string)
	for _, row := range rows {
		byKey[fmt.Sprint(row[0])] = fmt.Sprint(row[1])
	}
	if byKey["a"] != "one" || byKey["b"] != "two" {
		t.Fatalf("rows = %+v", rows)
	}
	ctx := context.Background()
	if _, err := db.Exec(ctx, `INSERT INTO kv (k, v) VALUES ('c', 'three')`); err != nil {
		t.Fatalf("insert: %v", err)
	}
	if _, err := db.Exec(ctx, `UPDATE kv SET v = 'TWO' WHERE k = 'b'`); err != nil {
		t.Fatalf("update: %v", err)
	}
	if _, err := db.Exec(ctx, `DELETE FROM kv WHERE k = 'a'`); err != nil {
		t.Fatalf("delete: %v", err)
	}
	rows = rows[:0]
	if err := db.ScanTable("kv", func(_ int64, values []any) error {
		rows = append(rows, append([]any(nil), values...))
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("rows after writes = %+v", rows)
	}
	byKey = make(map[string]string)
	for _, row := range rows {
		byKey[fmt.Sprint(row[0])] = fmt.Sprint(row[1])
	}
	if byKey["b"] != "TWO" || byKey["c"] != "three" {
		t.Fatalf("rows after writes = %+v", rows)
	}
	if err := db.CreateIndex(ctx, "kv", "kv_kv", []string{"k", "v"}, false); err != nil {
		t.Fatalf("create secondary index: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if output := querySQL(t, path, `PRAGMA integrity_check; SELECT k, v FROM kv ORDER BY k; SELECT v FROM kv INDEXED BY kv_v WHERE v = 'TWO'; SELECT v FROM kv INDEXED BY kv_kv WHERE k = 'c'`); output != "ok\nb|TWO\nc|three\nTWO\nthree" {
		t.Fatalf("oracle output = %q", output)
	}
}

func TestClosedDatabase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "closed.db")
	runSQL(t, path, `CREATE TABLE t (a INTEGER)`)
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("second Close: %v", err)
	}
	if err := db.ScanTable("t", func(int64, []any) error { return nil }); !errors.Is(err, ErrClosed) {
		t.Fatalf("error = %v, want ErrClosed", err)
	}
}

func TestWithoutRowIDCreateSQL(t *testing.T) {
	path := filepath.Join(t.TempDir(), "create_kv.db")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err := db.Exec(ctx, `CREATE TABLE kv (k TEXT PRIMARY KEY, v TEXT) WITHOUT ROWID`); err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO kv (k, v) VALUES ('a', 'one'), ('b', 'two')`); err != nil {
		t.Fatalf("insert: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if output := querySQL(t, path, `PRAGMA integrity_check; SELECT k, v FROM kv ORDER BY k; SELECT sql FROM sqlite_master WHERE name = 'kv'`); !strings.Contains(output, "ok\n") ||
		!strings.Contains(output, "a|one\nb|two") || !strings.Contains(strings.ToUpper(output), "WITHOUT ROWID") {
		t.Fatalf("query = %q", output)
	}
	if _, err := Open(path); err != nil {
		t.Fatalf("reopen: %v", err)
	}

	bad, err := Open(filepath.Join(t.TempDir(), "bad.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer bad.Close()
	if _, err := bad.Exec(ctx, `CREATE TABLE bad (k TEXT) WITHOUT ROWID`); err == nil {
		t.Fatal("WITHOUT ROWID without a primary key was accepted")
	}
}
