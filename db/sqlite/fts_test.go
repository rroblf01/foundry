package sqlite

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
)

func queryFTSRows(t *testing.T, db *DB, statement string, args ...any) [][]any {
	t.Helper()
	rows, err := db.Query(context.Background(), statement, args...)
	if err != nil {
		t.Fatalf("query %q: %v", statement, err)
	}
	defer rows.Close()
	var out [][]any
	for rows.Next() {
		record := make([]any, len(rows.Columns()))
		dest := make([]any, len(record))
		for i := range record {
			dest[i] = &record[i]
		}
		if err := rows.Scan(dest...); err != nil {
			t.Fatal(err)
		}
		out = append(out, record)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestSQLiteFTS5Basics(t *testing.T) {
	path := filepath.Join(t.TempDir(), "fts.db")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	statements := []string{
		`CREATE VIRTUAL TABLE docs USING fts5(title, body)`,
		`INSERT INTO docs (title, body) VALUES ('Go web framework', 'Build a Django-like site in Go')`,
		`INSERT INTO docs (title, body) VALUES ('Cooking', 'Bread and butter')`,
		`INSERT INTO docs (title, body) VALUES ('Go tutorial', 'Routing, templates and the ORM')`,
	}
	for _, statement := range statements {
		if _, err := db.Exec(ctx, statement); err != nil {
			t.Fatalf("%s: %v", statement, err)
		}
	}
	// Table metadata and rowid projection work through the virtual table.
	if _, err := db.Exec(ctx, `CREATE VIRTUAL TABLE IF NOT EXISTS docs USING fts5(title, body)`); err != nil {
		t.Fatalf("IF NOT EXISTS: %v", err)
	}
	if _, err := db.Exec(ctx, `CREATE VIRTUAL TABLE IF NOT EXISTS notes USING fts5(title, tokenize = 'unicode61')`); err != nil {
		t.Fatalf("fts5 options: %v", err)
	}
	rows := queryFTSRows(t, db, `SELECT rowid, title FROM docs WHERE docs MATCH ? ORDER BY rowid`, "go")
	if len(rows) != 2 || rows[0][0] != int64(1) || rows[0][1] != "Go web framework" {
		t.Fatalf("MATCH go rows = %v", rows)
	}
	rows = queryFTSRows(t, db, `SELECT title FROM docs WHERE docs MATCH 'bread'`)
	if len(rows) != 1 || rows[0][0] != "Cooking" {
		t.Fatalf("MATCH bread rows = %v", rows)
	}
	rows = queryFTSRows(t, db, `SELECT title FROM docs WHERE docs MATCH '"web framework"'`)
	if len(rows) != 1 || rows[0][0] != "Go web framework" {
		t.Fatalf("phrase rows = %v", rows)
	}
	rows = queryFTSRows(t, db, `SELECT title FROM docs WHERE docs MATCH 'fra*'`)
	if len(rows) != 1 || rows[0][0] != "Go web framework" {
		t.Fatalf("prefix rows = %v", rows)
	}
	rows = queryFTSRows(t, db, `SELECT title FROM docs WHERE docs MATCH 'bread OR tutorial' ORDER BY rowid`)
	if len(rows) != 2 || rows[1][0] != "Go tutorial" {
		t.Fatalf("OR rows = %v", rows)
	}
	rows = queryFTSRows(t, db, `SELECT title FROM docs WHERE docs MATCH 'go NOT tutorial'`)
	if len(rows) != 1 || rows[0][0] != "Go web framework" {
		t.Fatalf("NOT rows = %v", rows)
	}
	rows = queryFTSRows(t, db, `SELECT title FROM docs WHERE docs MATCH 'go' AND rowid = 3`)
	if len(rows) != 1 || rows[0][0] != "Go tutorial" {
		t.Fatalf("combined predicate rows = %v", rows)
	}
	rows = queryFTSRows(t, db, `SELECT title FROM docs WHERE title MATCH 'cooking'`)
	if len(rows) != 1 || rows[0][0] != "Cooking" {
		t.Fatalf("column MATCH rows = %v", rows)
	}
	rows = queryFTSRows(t, db, `SELECT title FROM docs WHERE docs NOT MATCH 'go'`)
	if len(rows) != 1 || rows[0][0] != "Cooking" {
		t.Fatalf("NOT MATCH rows = %v", rows)
	}
	// Select * expands the fts5 columns, not the shadow table.
	rows = queryFTSRows(t, db, `SELECT * FROM docs WHERE docs MATCH 'tutorial'`)
	if len(rows) != 1 || len(rows[0]) != 2 || rows[0][1] != "Routing, templates and the ORM" {
		t.Fatalf("SELECT * rows = %v", rows)
	}
	// Updates and deletes reindex the shadow table.
	if _, err := db.Exec(ctx, `UPDATE docs SET body = 'Python and Ruby' WHERE title = 'Cooking'`); err != nil {
		t.Fatal(err)
	}
	rows = queryFTSRows(t, db, `SELECT title FROM docs WHERE docs MATCH 'bread'`)
	if len(rows) != 0 {
		t.Fatalf("stale term after update = %v", rows)
	}
	rows = queryFTSRows(t, db, `SELECT title FROM docs WHERE docs MATCH 'python'`)
	if len(rows) != 1 || rows[0][0] != "Cooking" {
		t.Fatalf("updated term rows = %v", rows)
	}
	if _, err := db.Exec(ctx, `DELETE FROM docs WHERE docs MATCH 'cooking'`); err != nil {
		t.Fatal(err)
	}
	rows = queryFTSRows(t, db, `SELECT title FROM docs WHERE docs MATCH 'python'`)
	if len(rows) != 0 {
		t.Fatalf("deleted doc still matched: %v", rows)
	}
	if _, err := db.Exec(ctx, `CREATE VIRTUAL TABLE bad USING unknown(value)`); err == nil {
		t.Fatal("unknown virtual table module accepted")
	}
	if _, err := db.Exec(ctx, `CREATE VIRTUAL TABLE broken USING fts5()`); err == nil {
		t.Fatal("fts5 without columns accepted")
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	// Reopen from disk: the virtual table and its shadow index persist.
	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	if !reopened.isFTS5Table("docs") {
		t.Fatal("virtual table was not detected after reopen")
	}
	rows = queryFTSRows(t, reopened, `SELECT title FROM docs WHERE docs MATCH 'django'`)
	if len(rows) != 1 || rows[0][0] != "Go web framework" {
		t.Fatalf("reopened match = %v", rows)
	}
	if _, err := reopened.Exec(ctx, `DROP TABLE docs`); err != nil {
		t.Fatal(err)
	}
	if _, ok := reopened.Table("docs"); ok {
		t.Fatal("dropped virtual table still exists")
	}
	if _, ok := reopened.Table(ftsShadowName("docs")); ok {
		t.Fatal("dropped virtual table left its shadow index")
	}
	if _, err := reopened.Query(ctx, `SELECT * FROM docs WHERE docs MATCH 'go'`); err == nil || !strings.Contains(err.Error(), "no table") {
		t.Fatalf("query on dropped table = %v", err)
	}
}
