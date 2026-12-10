package sqlite

import (
	"context"
	"errors"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestCreateRebuildAndDropIndex(t *testing.T) {
	path := filepath.Join(t.TempDir(), "index.db")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err := db.Exec(ctx, `CREATE TABLE items (id INTEGER, a INTEGER, b TEXT, c TEXT)`); err != nil {
		t.Fatal(err)
	}
	var builder strings.Builder
	builder.WriteString(`INSERT INTO items (id, a, b, c) VALUES `)
	args := make([]any, 0, 80)
	for i := 1; i <= 20; i++ {
		if i > 1 {
			builder.WriteString(", ")
		}
		builder.WriteString("(?, ?, ?, ?)")
		long := "short"
		if i%5 == 0 {
			long = strings.Repeat("x", 3000)
		}
		args = append(args, int64(i), int64(i%4), "text-"+strconv.Itoa(i), long)
	}
	if _, err := db.Exec(ctx, builder.String(), args...); err != nil {
		t.Fatal(err)
	}
	if err := db.CreateIndex(ctx, "items", "items_a_idx", []string{"a"}, false); err != nil {
		t.Fatalf("create index a: %v", err)
	}
	if err := db.CreateIndex(ctx, "items", "items_b_uniq", []string{"b"}, true); err != nil {
		t.Fatalf("create unique index b: %v", err)
	}
	if err := db.CreateIndex(ctx, "items", "items_c_idx", []string{"c"}, false); err != nil {
		t.Fatalf("create long index: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	output := strings.Split(querySQL(t, path, `PRAGMA integrity_check; SELECT group_concat(name, '|') FROM sqlite_master WHERE type='index' AND tbl_name='items'`), "\n")
	if len(output) < 2 || output[0] != "ok" {
		t.Fatalf("integrity after create = %v", output)
	}
	for _, name := range []string{"items_a_idx", "items_b_uniq", "items_c_idx"} {
		if !strings.Contains(output[1], name) {
			t.Errorf("index %s missing from %v", name, output[1])
		}
	}

	// Writes rebuild the table and every index.
	db, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO items (id, a, b, c) VALUES (?, ?, ?, ?)`, 21, 2, "new", "short"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `UPDATE items SET b = ? WHERE id = ?`, "changed", 1); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `DELETE FROM items WHERE id = ?`, 2); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if output := querySQL(t, path, `PRAGMA integrity_check`); output != "ok" {
		t.Fatalf("integrity after writes = %q", output)
	}

	// Drop the long-text index and verify the pages are gone and consistent.
	db, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.DropIndex(ctx, "items_c_idx"); err != nil {
		t.Fatalf("drop index: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	output = strings.Split(querySQL(t, path, `PRAGMA integrity_check; SELECT count(*) FROM sqlite_master WHERE type='index' AND name='items_c_idx'`), "\n")
	if len(output) < 2 || output[0] != "ok" || output[1] != "0" {
		t.Fatalf("after drop = %v", output)
	}
}

func TestUniqueIndexRejectsDuplicates(t *testing.T) {
	path := filepath.Join(t.TempDir(), "unique_index.db")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	if _, err := db.Exec(ctx, `CREATE TABLE dup (v TEXT)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO dup (v) VALUES (?), (?)`, "x", "x"); err != nil {
		t.Fatal(err)
	}
	if err := db.CreateIndex(ctx, "dup", "dup_v_uniq", []string{"v"}, true); !errors.Is(err, ErrConstraint) {
		t.Fatalf("unique index error = %v", err)
	}
}
