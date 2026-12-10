package sqlite

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
)

func TestUniquePreservedAfterRewrite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "unique_rewrite.db")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	if _, err := db.Exec(ctx, `CREATE TABLE t (
		id INTEGER PRIMARY KEY,
		code TEXT UNIQUE,
		a TEXT,
		b TEXT,
		UNIQUE (a, b)
	)`); err != nil {
		t.Fatal(err)
	}
	indexes, err := db.indexesFor("t")
	if err != nil {
		t.Fatal(err)
	}
	if len(indexes) != 2 {
		t.Fatalf("unique indexes = %+v", indexes)
	}
	if _, err := db.Exec(ctx, `INSERT INTO t (id, code, a, b) VALUES (?, ?, ?, ?)`, 1, "one", "x", "y"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO t (id, code, a, b) VALUES (?, ?, ?, ?)`, 2, "one", "z", "w"); !errors.Is(err, ErrConstraint) {
		t.Fatalf("duplicate unique column error = %v", err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO t (id, code, a, b) VALUES (?, ?, ?, ?)`, 3, "three", "x", "y"); !errors.Is(err, ErrConstraint) {
		t.Fatalf("duplicate table unique error = %v", err)
	}

	// Rewriting the type must not lose either unique index.
	if err := db.AlterColumnType(ctx, "t", "code", "TEXT"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO t (id, code, a, b) VALUES (?, ?, ?, ?)`, 4, "one", "u", "v"); !errors.Is(err, ErrConstraint) {
		t.Fatalf("unique column lost after rewrite: %v", err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO t (id, code, a, b) VALUES (?, ?, ?, ?)`, 5, "five", "x", "y"); !errors.Is(err, ErrConstraint) {
		t.Fatalf("table unique lost after rewrite: %v", err)
	}

	// Renaming the unique column carries its index to the new name.
	if err := db.RenameColumn(ctx, "t", "code", "label"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO t (id, label, a, b) VALUES (?, ?, ?, ?)`, 6, "one", "q", "r"); !errors.Is(err, ErrConstraint) {
		t.Fatalf("unique index lost after rename: %v", err)
	}

	// Dropping a unique column removes its index.
	if err := db.DropColumn(ctx, "t", "label"); err != nil {
		t.Fatal(err)
	}
	indexes, err = db.indexesFor("t")
	if err != nil {
		t.Fatal(err)
	}
	for _, index := range indexes {
		if containsColumn(index.Columns, "label") {
			t.Fatalf("stale unique index after drop: %+v", index)
		}
	}
	if output := querySQL(t, path, `PRAGMA integrity_check`); output != "ok" {
		t.Fatalf("integrity = %q", output)
	}
}
