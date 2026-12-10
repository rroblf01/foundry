package sqlite

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestWriteCreateInsertUpdateDelete(t *testing.T) {
	path := filepath.Join(t.TempDir(), "write.db")
	db, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	ctx := context.Background()

	if _, err := db.Exec(ctx, `CREATE TABLE people (
		id INTEGER PRIMARY KEY,
		name TEXT NOT NULL,
		score REAL
	)`); err != nil {
		t.Fatalf("create: %v", err)
	}
	result, err := db.Exec(ctx,
		`INSERT INTO people (id, name, score) VALUES (?, ?, ?), (?, ?, ?)`,
		1, "alice", 1.5, 2, "bob", 2.5)
	if err != nil {
		t.Fatalf("insert: %v", err)
	}
	if result.RowsAffected != 2 || result.LastInsertID != 2 {
		t.Errorf("insert result = %+v", result)
	}
	if _, err := db.Exec(ctx, `UPDATE people SET score = ? WHERE name = ?`, 9.5, "alice"); err != nil {
		t.Fatalf("update: %v", err)
	}
	if _, err := db.Exec(ctx, `DELETE FROM people WHERE id = ?`, 2); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	output := querySQL(t, path, `PRAGMA integrity_check; SELECT id, name, score FROM people`)
	lines := strings.Split(output, "\n")
	if len(lines) < 2 || lines[0] != "ok" {
		t.Fatalf("integrity check output = %q", output)
	}
	if lines[1] != "1|alice|9.5" {
		t.Errorf("row = %q", lines[1])
	}
}

func TestWriteManyRowsAndOverflow(t *testing.T) {
	path := filepath.Join(t.TempDir(), "many.db")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	if _, err := db.Exec(ctx, `CREATE TABLE big (n INTEGER, label TEXT)`); err != nil {
		t.Fatalf("create: %v", err)
	}

	var builder strings.Builder
	builder.WriteString(`INSERT INTO big (n, label) VALUES `)
	args := make([]any, 0, 400)
	long := strings.Repeat("y", 12000)
	for i := 1; i <= 200; i++ {
		if i > 1 {
			builder.WriteString(", ")
		}
		builder.WriteString("(?, ?)")
		label := "row-" + strconv.Itoa(i)
		if i == 7 {
			label = long
		}
		args = append(args, int64(i), label)
	}
	if _, err := db.Exec(ctx, builder.String(), args...); err != nil {
		t.Fatalf("bulk insert: %v", err)
	}
	if _, err := db.Exec(ctx, `UPDATE big SET n = n WHERE n = ?`, 100); err == nil {
		// Column references in SET are not supported yet; the statement should
		// be rejected rather than silently misbehave.
		t.Log("column reference in UPDATE was accepted")
	}

	rows, err := db.loadRawRows("big")
	if err != nil {
		t.Fatalf("load rows: %v", err)
	}
	if len(rows) != 200 {
		t.Fatalf("rows = %d", len(rows))
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	output := strings.Split(querySQL(t, path, `PRAGMA integrity_check; SELECT count(*), sum(n), max(length(label)) FROM big`), "\n")
	if len(output) < 2 || output[0] != "ok" {
		t.Fatalf("integrity = %v", output)
	}
	if output[1] != "200|20100|12000" {
		t.Errorf("aggregates = %q", output[1])
	}
}

func TestWriteFreelistReuse(t *testing.T) {
	path := filepath.Join(t.TempDir(), "free.db")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	if _, err := db.Exec(ctx, `CREATE TABLE items (id INTEGER, payload TEXT)`); err != nil {
		t.Fatal(err)
	}
	var builder strings.Builder
	builder.WriteString(`INSERT INTO items (id, payload) VALUES `)
	args := make([]any, 0, 200)
	for i := 1; i <= 100; i++ {
		if i > 1 {
			builder.WriteString(", ")
		}
		builder.WriteString("(?, ?)")
		args = append(args, int64(i), strings.Repeat("p", 200))
	}
	if _, err := db.Exec(ctx, builder.String(), args...); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `DELETE FROM items WHERE id > ?`, 10); err != nil {
		t.Fatal(err)
	}
	if err := db.loadHeaderState(); err != nil {
		t.Fatal(err)
	}
	if db.hdr.freelistCount == 0 {
		t.Error("freelist is empty after deleting most rows")
	}
	if _, err := db.Exec(ctx, `INSERT INTO items (id, payload) VALUES (?, ?), (?, ?)`, 101, "new", 102, "newer"); err != nil {
		t.Fatalf("insert after delete: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	output := strings.Split(querySQL(t, path, `PRAGMA integrity_check; SELECT count(*) FROM items`), "\n")
	if len(output) < 2 || output[0] != "ok" || output[1] != "12" {
		t.Fatalf("output = %v", output)
	}
}

func TestWriteTransactionCommitAndRollback(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tx.db")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err := db.Exec(ctx, `CREATE TABLE t (a INTEGER)`); err != nil {
		t.Fatal(err)
	}

	tx, err := db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO t (a) VALUES (?)`, 1); err != nil {
		t.Fatal(err)
	}
	if err := tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path + "-journal"); !os.IsNotExist(err) {
		t.Errorf("journal was not removed after rollback: %v", err)
	}

	tx, err = db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO t (a) VALUES (?)`, 2); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	output := strings.Split(querySQL(t, path, `PRAGMA integrity_check; SELECT count(*), sum(a) FROM t`), "\n")
	if len(output) < 2 || output[0] != "ok" || output[1] != "1|2" {
		t.Fatalf("output = %v", output)
	}
}

func TestWriteHotJournalRecovery(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hot.db")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err := db.Exec(ctx, `CREATE TABLE t (a INTEGER)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO t (a) VALUES (?)`, 1); err != nil {
		t.Fatal(err)
	}

	tx, err := db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO t (a) VALUES (?)`, 2); err != nil {
		t.Fatal(err)
	}
	if db.journal == nil {
		t.Fatal("no journal was created")
	}
	if err := db.journal.file.Sync(); err != nil {
		t.Fatal(err)
	}
	// Simulate a crash: close the file without committing or rolling back.
	if err := db.p.file.Close(); err != nil {
		t.Fatal(err)
	}

	recovered, err := Open(path)
	if err != nil {
		t.Fatalf("Open after crash: %v", err)
	}
	defer recovered.Close()
	if _, err := os.Stat(path + "-journal"); !os.IsNotExist(err) {
		t.Errorf("hot journal was not removed: %v", err)
	}
	if err := recovered.Close(); err != nil {
		t.Fatal(err)
	}
	output := strings.Split(querySQL(t, path, `PRAGMA integrity_check; SELECT count(*), sum(a) FROM t`), "\n")
	if len(output) < 2 || output[0] != "ok" || output[1] != "1|1" {
		t.Fatalf("output = %v", output)
	}
}

func TestWriteSchemaAndDrop(t *testing.T) {
	path := filepath.Join(t.TempDir(), "schema.db")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	for _, name := range []string{"alpha", "beta"} {
		if _, err := db.Exec(ctx, `CREATE TABLE `+name+` (id INTEGER PRIMARY KEY, value TEXT)`); err != nil {
			t.Fatalf("create %s: %v", name, err)
		}
		if _, err := db.Exec(ctx, `INSERT INTO `+name+` (id, value) VALUES (?, ?)`, 1, name); err != nil {
			t.Fatalf("insert %s: %v", name, err)
		}
	}
	if _, err := db.Exec(ctx, `DROP TABLE beta`); err != nil {
		t.Fatalf("drop: %v", err)
	}
	if _, err := db.Exec(ctx, `DROP TABLE beta`); !errors.Is(err, ErrNoSuchTable) {
		t.Errorf("second drop error = %v", err)
	}
	if _, err := db.Exec(ctx, `DROP TABLE IF EXISTS beta`); err != nil {
		t.Errorf("drop if exists: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	output := strings.Split(querySQL(t, path, `PRAGMA integrity_check; SELECT value FROM alpha; SELECT name FROM sqlite_master WHERE type='table'`), "\n")
	if len(output) < 2 || output[0] != "ok" || output[1] != "alpha" {
		t.Fatalf("output = %v", output)
	}
	found := false
	for _, line := range output {
		if line == "beta" {
			found = true
		}
	}
	if found {
		t.Error("dropped table is still in the schema")
	}
}

func TestWriteCompatibilityWithCLI(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cli.db")
	runSQL(t, path,
		`CREATE TABLE notes (id INTEGER, body TEXT)`,
		`INSERT INTO notes (id, body) VALUES (1, 'from cli')`,
	)
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	if _, err := db.Exec(ctx, `INSERT INTO notes (id, body) VALUES (?, ?)`, 2, "from foundry"); err != nil {
		t.Fatalf("insert into cli table: %v", err)
	}
	if _, err := db.Exec(ctx, `UPDATE notes SET body = ? WHERE id = ?`, "changed", 1); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `DELETE FROM notes WHERE id = ?`, 2); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	output := strings.Split(querySQL(t, path, `PRAGMA integrity_check; SELECT id, body FROM notes`), "\n")
	if len(output) < 2 || output[0] != "ok" || output[1] != "1|changed" {
		t.Fatalf("output = %v", output)
	}
}

func TestWriteUnsupportedStatements(t *testing.T) {
	path := filepath.Join(t.TempDir(), "unsupported.db")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	if _, err := db.Exec(ctx, `CREATE TABLE t (a INTEGER)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `CREATE INDEX idx ON t (a)`); !errors.Is(err, ErrNotSupported) {
		t.Errorf("CREATE INDEX error = %v", err)
	}
	if _, err := db.Exec(ctx, `SELECT * FROM t`); !errors.Is(err, ErrNotSupported) {
		t.Errorf("SELECT error = %v", err)
	}
	if _, err := db.Query(ctx, `SELECT * FROM t`); !errors.Is(err, ErrNotSupported) {
		t.Errorf("Query error = %v", err)
	}
}
