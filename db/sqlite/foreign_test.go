package sqlite

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

func TestForeignKeyDeleteActions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "foreign.db")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	for _, statement := range []string{
		`CREATE TABLE parents (id INTEGER PRIMARY KEY, name TEXT)`,
		`CREATE TABLE children (id INTEGER PRIMARY KEY, parent_id INTEGER REFERENCES parents (id) ON DELETE CASCADE, name TEXT)`,
		`CREATE TABLE null_children (id INTEGER PRIMARY KEY, parent_id INTEGER REFERENCES parents (id) ON DELETE SET NULL, name TEXT)`,
		`CREATE TABLE restricted (id INTEGER PRIMARY KEY, parent_id INTEGER REFERENCES parents (id) ON DELETE RESTRICT, name TEXT)`,
	} {
		if _, err := db.Exec(ctx, statement); err != nil {
			t.Fatalf("schema: %v", err)
		}
	}
	if _, err := db.Exec(ctx, `INSERT INTO parents (id, name) VALUES (?, ?), (?, ?)`, 1, "one", 2, "two"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO children (id, parent_id, name) VALUES (?, ?, ?), (?, ?, ?)`,
		10, 1, "a", 11, 2, "b"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO null_children (id, parent_id, name) VALUES (?, ?, ?)`, 20, 1, "n"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO restricted (id, parent_id, name) VALUES (?, ?, ?)`, 30, 2, "r"); err != nil {
		t.Fatal(err)
	}
	if err := db.CreateIndex(ctx, "children", "children_parent_idx", []string{"parent_id"}, false); err != nil {
		t.Fatalf("index: %v", err)
	}

	if _, err := db.Exec(ctx, `DELETE FROM parents WHERE id = ?`, 1); err != nil {
		t.Fatalf("cascade delete: %v", err)
	}
	if count, err := tableCount(db, "children"); err != nil || count != 1 {
		t.Fatalf("children after cascade = %d, %v", count, err)
	}
	rows, err := db.loadRawRows("null_children")
	if err != nil || len(rows) != 1 || rows[0].values[1] != nil {
		t.Fatalf("set null = %+v, %v", rows, err)
	}

	// RESTRICT aborts and rolls back the whole statement.
	if _, err := db.Exec(ctx, `DELETE FROM parents WHERE id = ?`, 2); !errors.Is(err, ErrConstraint) {
		t.Fatalf("restrict error = %v", err)
	}
	if count, err := tableCount(db, "parents"); err != nil || count != 1 {
		t.Fatalf("parents after restrict = %d, %v", count, err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	output := strings.Split(querySQL(t, path,
		`PRAGMA integrity_check; SELECT count(*) FROM pragma_foreign_key_check; SELECT sql FROM sqlite_master WHERE name='children'`), "\n")
	if len(output) < 3 || output[0] != "ok" {
		t.Fatalf("integrity output = %v", output)
	}
	if output[1] != "0" {
		t.Errorf("foreign_key_check reported violations: %v", output)
	}
	if !strings.Contains(strings.ToUpper(output[2]), "REFERENCES") {
		t.Errorf("schema lost REFERENCES: %q", output[2])
	}
}

func tableCount(db *DB, table string) (int, error) {
	rows, err := db.loadRawRows(table)
	return len(rows), err
}
