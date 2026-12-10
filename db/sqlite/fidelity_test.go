package sqlite

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
)

func TestRewritePreservesNullAndDefaults(t *testing.T) {
	path := filepath.Join(t.TempDir(), "fidelity.db")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	for _, statement := range []string{
		`CREATE TABLE parents (id INTEGER PRIMARY KEY)`,
		`CREATE TABLE items (
			id INTEGER PRIMARY KEY,
			name TEXT NOT NULL DEFAULT 'anon',
			count INTEGER DEFAULT 7,
			flag INTEGER NOT NULL DEFAULT 0,
			code TEXT,
			parent_id INTEGER REFERENCES parents (id) ON DELETE CASCADE
		)`,
	} {
		if _, err := db.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(ctx, `INSERT INTO items (id) VALUES (?)`, 1); err != nil {
		t.Fatal(err)
	}
	if err := db.alterColumnType("items", "count", "INTEGER"); err != nil {
		t.Fatal(err)
	}
	entry, _ := db.Table("items")
	for _, want := range []string{"NOT NULL", "DEFAULT 'anon'", "DEFAULT 7", "DEFAULT 0", `REFERENCES "parents"`} {
		if !strings.Contains(entry.SQL, want) {
			t.Errorf("rewritten schema missing %q:\n%s", want, entry.SQL)
		}
	}
	if _, err := db.Exec(ctx, `INSERT INTO items (id) VALUES (?)`, 2); err != nil {
		t.Fatal(err)
	}
	rows, err := db.loadRawRows("items")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("rows = %d", len(rows))
	}
	values := rows[1].values
	if values[1] != "anon" || values[2] != int64(7) || values[3] != int64(0) {
		t.Fatalf("defaults after rewrite = %#v", values)
	}
	if output := querySQL(t, path, `PRAGMA integrity_check`); output != "ok" {
		t.Fatalf("integrity = %q", output)
	}
}
