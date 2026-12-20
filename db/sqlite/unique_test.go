package sqlite

import (
	"context"
	"errors"
	"os/exec"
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

func TestExternalUniqueConstraintRepair(t *testing.T) {
	path := filepath.Join(t.TempDir(), "external_unique.db")
	command := exec.Command("sqlite3", path, `CREATE TABLE ext (
		id INTEGER PRIMARY KEY,
		code TEXT UNIQUE,
		a TEXT,
		b TEXT,
		UNIQUE (a, b)
	); INSERT INTO ext VALUES (1, 'one', 'x', 'y');`)
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("sqlite3: %v: %s", err, output)
	}
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	// A successful insert commits the repair of the external table.
	if _, err := db.Exec(ctx, `INSERT INTO ext (id, code, a, b) VALUES (?, ?, ?, ?)`, 4, "four", "p", "q"); err != nil {
		t.Fatalf("distinct row rejected: %v", err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO ext (id, code, a, b) VALUES (?, ?, ?, ?)`, 2, "one", "z", "w"); !errors.Is(err, ErrConstraint) {
		t.Fatalf("external unique column not repaired: %v", err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO ext (id, code, a, b) VALUES (?, ?, ?, ?)`, 3, "three", "x", "y"); !errors.Is(err, ErrConstraint) {
		t.Fatalf("external table unique not repaired: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if output := querySQL(t, path, `PRAGMA integrity_check`); output != "ok" {
		t.Fatalf("integrity = %q", output)
	}
}

func TestIntegerPrimaryKeyChangeRekeysRows(t *testing.T) {
	path := filepath.Join(t.TempDir(), "integer_pk.db")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err := db.Exec(ctx, `CREATE TABLE t (id INTEGER PRIMARY KEY, code INTEGER, label TEXT)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO t (id, code, label) VALUES (?, ?, ?), (?, ?, ?)`, 1, 5, "a", 2, 7, "b"); err != nil {
		t.Fatal(err)
	}
	if err := db.writeTransaction(func() error { return db.alterPrimaryKey("t", []string{"code"}) }); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO t (code, label) VALUES (?, ?)`, 9, "c"); err != nil {
		t.Fatal(err)
	}
	rows, err := db.loadRawRows("t")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 || rows[0].rowid != 5 || rows[1].rowid != 7 || rows[2].rowid != 9 {
		t.Fatalf("rowids after rekey = %+v", rows)
	}
	if rows[0].values[0] != int64(1) || rows[1].values[0] != int64(2) {
		t.Fatalf("old primary key values not materialized: %+v", rows)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if output := querySQL(t, path, `PRAGMA integrity_check`); output != "ok" {
		t.Fatalf("integrity = %q", output)
	}
}

func TestIntegerToTextPrimaryKeyMaterializesIDs(t *testing.T) {
	path := filepath.Join(t.TempDir(), "text_pk.db")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err := db.Exec(ctx, `CREATE TABLE t (id INTEGER PRIMARY KEY, code TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO t (id, code) VALUES (?, ?), (?, ?)`, 1, "a", 2, "b"); err != nil {
		t.Fatal(err)
	}
	if err := db.writeTransaction(func() error { return db.alterPrimaryKey("t", []string{"code"}) }); err != nil {
		t.Fatal(err)
	}
	rows, err := db.loadRawRows("t")
	if err != nil {
		t.Fatal(err)
	}
	if rows[0].values[0] != int64(1) || rows[1].values[0] != int64(2) {
		t.Fatalf("old integer primary key was lost: %+v", rows)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if output := querySQL(t, path, `PRAGMA integrity_check`); output != "ok" {
		t.Fatalf("integrity = %q", output)
	}
}
