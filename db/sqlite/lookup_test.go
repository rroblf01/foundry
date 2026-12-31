package sqlite

import (
	"context"
	"fmt"
	"math/rand"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

func lookupQuery(t *testing.T, db *DB, statement string, args ...any) []string {
	t.Helper()
	rows, err := db.Query(context.Background(), statement, args...)
	if err != nil {
		t.Fatalf("%s %v: %v", statement, args, err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var a, b any
		if err := rows.Scan(&a, &b); err != nil {
			t.Fatal(err)
		}
		out = append(out, fmt.Sprintf("%v|%v", a, b))
	}
	sort.Strings(out)
	return out
}

// The indexed table must answer every query exactly like its unindexed copy.
func TestIndexedReadsMatchScans(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "lookup.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	exec := func(statement string, args ...any) {
		t.Helper()
		if _, err := db.Exec(ctx, statement, args...); err != nil {
			t.Fatalf("%s: %v", statement, err)
		}
	}
	for _, table := range []string{"indexed", "plain"} {
		exec(`CREATE TABLE ` + table + ` (id INTEGER PRIMARY KEY, word TEXT, num INTEGER)`)
	}
	exec(`CREATE INDEX indexed_word ON indexed (word, num)`)
	exec(`CREATE INDEX indexed_num ON indexed (num)`)
	random := rand.New(rand.NewSource(1))
	words := []any{nil, "", "a", "b", "B", "ñandú", strings.Repeat("long", 2000)}
	for i := range 1500 {
		words = append(words[:7], fmt.Sprintf("w%d", i%900))
		word := words[random.Intn(len(words))]
		var num any = int64(random.Intn(400))
		if random.Intn(10) == 0 {
			num = nil
		}
		for _, table := range []string{"indexed", "plain"} {
			exec(`INSERT INTO `+table+` (word, num) VALUES (?, ?)`, word, num)
		}
	}
	for _, table := range []string{"indexed", "plain"} {
		exec(`UPDATE ` + table + ` SET word = 'moved' WHERE id < 20`)
		exec(`DELETE FROM ` + table + ` WHERE id > 100 AND id < 160`)
	}
	compare := func(where string, args ...any) {
		t.Helper()
		for _, suffix := range []string{"", " ORDER BY id DESC"} {
			got := lookupQuery(t, db, `SELECT id, word FROM indexed WHERE `+where+suffix, args...)
			want := lookupQuery(t, db, `SELECT id, word FROM plain WHERE `+where+suffix, args...)
			if strings.Join(got, ";") != strings.Join(want, ";") {
				t.Fatalf("WHERE %s %v%s: %d rows with indexes, %d without", where, args, suffix, len(got), len(want))
			}
		}
	}
	for _, word := range []any{"", "a", "b", "B", "ñandú", "moved", "absent", words[6], nil, 5} {
		compare(`word = ?`, word)
	}
	for i := range 60 {
		compare(`num = ?`, random.Intn(420))
		compare(`word = ?`, fmt.Sprintf("w%d", i*7%900))
		compare(`word IN (?, ?, ?)`, fmt.Sprintf("w%d", i), "a", "a")
		compare(`word = ? AND num = ?`, "a", i)
		compare(`id = ?`, random.Intn(3100))
		compare(`id IN (?, ?) AND num > ?`, i, i*13, 10)
	}
	compare(`num = ?`, "7")
	compare(`num = ?`, 7.0)
	compare(`num = ?`, 7.5)
	compare(`id = ?`, "7")
	compare(`id = ?`, 7.5)
}

func TestHashJoinsMatchNestedLoops(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "join.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	for _, statement := range []string{
		`CREATE TABLE a (id INTEGER PRIMARY KEY, k INTEGER, name TEXT)`,
		`CREATE TABLE b (id INTEGER PRIMARY KEY, k INTEGER, name TEXT)`,
		`INSERT INTO a (k, name) VALUES (1, 'x'), (2, 'y'), (NULL, 'z'), (1, 'w'), (9, 'v')`,
		`INSERT INTO b (k, name) VALUES (1, 'p'), (1, 'q'), (2, 'r'), (NULL, 's'), (3, 't')`,
	} {
		if _, err := db.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	for query, want := range map[string]string{
		`SELECT a.name, b.name FROM a INNER JOIN b ON a.k = b.k`:                        "w|p;w|q;x|p;x|q;y|r",
		`SELECT a.name, b.name FROM a LEFT JOIN b ON b.k = a.k`:                         "v|<nil>;w|p;w|q;x|p;x|q;y|r;z|<nil>",
		`SELECT a.name, b.name FROM a LEFT JOIN b ON a.k = b.k AND b.name = 'q'`:        "v|<nil>;w|q;x|q;y|<nil>;z|<nil>",
		`SELECT a.name, b.name FROM a INNER JOIN b ON a.k = b.k WHERE a.name = 'x'`:     "x|p;x|q",
		`SELECT a.name, b.name FROM a INNER JOIN b ON a.k = b.k WHERE a.id = 1`:         "x|p;x|q",
		`SELECT a.name, c.name FROM a INNER JOIN b AS c ON a.k = c.k WHERE a.id IN (2)`: "y|r",
	} {
		if got := strings.Join(lookupQuery(t, db, query), ";"); got != want {
			t.Errorf("%s = %s, want %s", query, got, want)
		}
	}
}

// Indexes written by the reference implementation have their own page layout.
func TestIndexedReadsOfForeignDatabase(t *testing.T) {
	cli, err := exec.LookPath("sqlite3")
	if err != nil {
		t.Skip("sqlite3 is not installed")
	}
	path := filepath.Join(t.TempDir(), "foreign.db")
	script := `CREATE TABLE t (id INTEGER PRIMARY KEY, word TEXT, folded TEXT);
CREATE INDEX t_word ON t (word);
CREATE INDEX t_folded ON t (folded COLLATE NOCASE);
WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i < 20000)
INSERT INTO t (word, folded) SELECT 'w' || (i % 3000), CASE i % 2 WHEN 0 THEN 'Ab' ELSE 'aa' END FROM n;`
	if out, err := exec.Command(cli, path, script).CombinedOutput(); err != nil {
		t.Fatalf("sqlite3: %v: %s", err, out)
	}
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for i := 0; i < 3000; i += 37 {
		rows := lookupQuery(t, db, `SELECT id, word FROM t WHERE word = ?`, fmt.Sprintf("w%d", i))
		want := 7
		if i == 0 || i > 2000 {
			want = 6
		}
		if len(rows) != want {
			t.Fatalf("word w%d = %d rows, want %d", i, len(rows), want)
		}
	}
	// A collated index is not ordered the way the evaluator compares.
	if rows := lookupQuery(t, db, `SELECT id, word FROM t WHERE folded = ? AND id < 10`, "Ab"); len(rows) != 4 {
		t.Fatalf("folded = %d rows", len(rows))
	}
}

// A row that spills into overflow pages is read directly, not by scanning.
func TestPointReadOfLongRow(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "long.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	if _, err := db.Exec(ctx, `CREATE TABLE post (id INTEGER PRIMARY KEY, body TEXT)`); err != nil {
		t.Fatal(err)
	}
	body := strings.Repeat("abcdefghij", 3000)
	for range 50 {
		if _, err := db.Exec(ctx, `INSERT INTO post (body) VALUES (?)`, body); err != nil {
			t.Fatal(err)
		}
	}
	entry, _ := db.Table("post")
	values, found, err := db.readRowByID(entry.RootPage, 37)
	if err != nil || !found || values[1] != body {
		t.Fatalf("found = %v, %v", found, err)
	}
	if rows := lookupQuery(t, db, `SELECT id, body FROM post WHERE id = ?`, 37); len(rows) != 1 || rows[0] != "37|"+body {
		t.Fatalf("rows = %d", len(rows))
	}
}

// Writes narrowed by an index change the same rows as writes that scan.
func TestIndexedWritesMatchScans(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "writes.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	exec := func(statement string, args ...any) int64 {
		t.Helper()
		result, err := db.Exec(ctx, statement, args...)
		if err != nil {
			t.Fatalf("%s %v: %v", statement, args, err)
		}
		return result.RowsAffected
	}
	for _, table := range []string{"indexed", "plain"} {
		exec(`CREATE TABLE ` + table + ` (id INTEGER PRIMARY KEY, word TEXT, num INTEGER)`)
	}
	exec(`CREATE UNIQUE INDEX indexed_word ON indexed (word)`)
	exec(`CREATE INDEX indexed_num ON indexed (num)`)
	for _, table := range []string{"indexed", "plain"} {
		for i := range 400 {
			word := fmt.Sprintf("w%d", i)
			if i == 7 {
				word = strings.Repeat("long", 3000)
			}
			exec(`INSERT INTO `+table+` (word, num) VALUES (?, ?)`, word, i%100)
		}
	}
	both := func(statement string, args ...any) {
		t.Helper()
		got := exec(fmt.Sprintf(statement, "indexed"), args...)
		want := exec(fmt.Sprintf(statement, "plain"), args...)
		if got != want {
			t.Fatalf("%s %v affected %d rows, %d without indexes", statement, args, got, want)
		}
	}
	for i := range 40 {
		both(`UPDATE %s SET num = 500 WHERE word = ?`, fmt.Sprintf("w%d", i*11))
		both(`UPDATE %s SET word = ? WHERE word = ? AND num > ?`, fmt.Sprintf("renamed%d", i), fmt.Sprintf("w%d", i*7), 3)
		both(`DELETE FROM %s WHERE word = ?`, fmt.Sprintf("w%d", i*13))
		both(`UPDATE %s SET num = num + 1 WHERE num = ?`, i)
		both(`DELETE FROM %s WHERE num = ? AND id < ?`, i*3, 200)
		both(`UPDATE %s SET num = 1 WHERE word = ?`, "absent")
	}
	both(`UPDATE %s SET num = 9 WHERE word = ?`, strings.Repeat("long", 3000))
	both(`DELETE FROM %s WHERE word = ?`, strings.Repeat("long", 3000))
	got := lookupQuery(t, db, `SELECT word, num FROM indexed`)
	want := lookupQuery(t, db, `SELECT word, num FROM plain`)
	if strings.Join(got, ";") != strings.Join(want, ";") {
		t.Fatalf("tables differ: %d rows with indexes, %d without", len(got), len(want))
	}
	// The indexes still agree with the rows they cover.
	for i := range 500 {
		a := lookupQuery(t, db, `SELECT id, word FROM indexed WHERE num = ?`, i)
		b := lookupQuery(t, db, `SELECT id, word FROM plain WHERE num = ?`, i)
		if strings.Join(a, ";") != strings.Join(b, ";") {
			t.Fatalf("num %d: %d rows with indexes, %d without", i, len(a), len(b))
		}
	}
}

func TestConcatenationOperator(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "concat.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	for _, statement := range []string{
		`CREATE TABLE t (id INTEGER PRIMARY KEY, a TEXT, b TEXT)`,
		`INSERT INTO t (a, b) VALUES ('x', 'y'), ('z', NULL)`,
		`UPDATE t SET a = a || '-' || id WHERE a || b = 'xy'`,
	} {
		if _, err := db.Exec(ctx, statement); err != nil {
			t.Fatalf("%s: %v", statement, err)
		}
	}
	got := strings.Join(lookupQuery(t, db, `SELECT a, a || b FROM t`), ";")
	if want := "x-1|x-1y;z|<nil>"; got != want {
		t.Fatalf("rows = %s, want %s", got, want)
	}
}
