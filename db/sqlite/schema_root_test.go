package sqlite

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
)

func TestSchemaRootAcrossPages(t *testing.T) {
	path := filepath.Join(t.TempDir(), "schema-root.db")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	const tables = 40
	for i := 0; i < tables; i++ {
		name := fmt.Sprintf("table_%02d", i)
		if _, err := db.Exec(ctx, fmt.Sprintf(
			`CREATE TABLE %s (id INTEGER PRIMARY KEY, name TEXT NOT NULL)`, name)); err != nil {
			t.Fatalf("create %s: %v", name, err)
		}
	}
	for i := 0; i < tables; i++ {
		name := fmt.Sprintf("table_%02d", i)
		if _, ok := db.Table(name); !ok {
			t.Fatalf("table %s missing from schema", name)
		}
	}
	if got := querySQL(t, path, "SELECT count(*) FROM sqlite_master WHERE type='table'"); got != fmt.Sprint(tables) {
		t.Fatalf("sqlite_master tables = %s, want %d", got, tables)
	}
	if got := querySQL(t, path, "PRAGMA integrity_check"); got != "ok" {
		t.Fatalf("integrity_check = %s", got)
	}
	if _, err := db.Exec(ctx, `INSERT INTO table_39 (name) VALUES ('after')`); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	if got := len(reopened.Tables()); got != tables {
		t.Fatalf("reopened tables = %d, want %d", got, tables)
	}
	if got := querySQL(t, path, "SELECT name FROM table_39 WHERE id = 1"); got != "after" {
		t.Fatalf("inserted row = %q", got)
	}
}
