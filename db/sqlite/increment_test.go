package sqlite

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

func TestIncrementalWritePathIntegrity(t *testing.T) {
	path := filepath.Join(t.TempDir(), "incremental.db")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err := db.Exec(ctx, `CREATE TABLE items (id INTEGER PRIMARY KEY, title TEXT NOT NULL, slug TEXT UNIQUE NOT NULL, body TEXT NOT NULL, published INTEGER NOT NULL DEFAULT 0)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `CREATE INDEX items_pub_idx ON items (published)`); err != nil {
		t.Fatal(err)
	}
	const initialRows = 1200
	for i := 1; i <= initialRows; i++ {
		if _, err := db.Exec(ctx,
			`INSERT INTO items (title, slug, body, published) VALUES (?, ?, ?, ?)`,
			fmt.Sprintf("Title %d", i), fmt.Sprintf("slug-%d", i), strings.Repeat("body ", 40), i%2); err != nil {
			t.Fatalf("insert %d: %v", i, err)
		}
	}
	if res, err := db.Exec(ctx, `INSERT INTO items (title, slug, body, published) VALUES (?, ?, ?, ?)`, "Duplicate", "slug-1", "body", 1); !errors.Is(err, ErrConstraint) {
		t.Fatalf("duplicate slug error = %v, res = %+v", err, res)
	}
	// Unindexed column update should only touch the table leaf.
	if _, err := db.Exec(ctx, `UPDATE items SET title = ? WHERE id = ?`, "Title 500 updated", 500); err != nil {
		t.Fatal(err)
	}
	// Indexed column updates exercise index delete + insert.
	if _, err := db.Exec(ctx, `UPDATE items SET slug = ?, published = ? WHERE id = ?`, "slug-500-moved", 0, 500); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `UPDATE items SET slug = ? WHERE id = ?`, "slug-2", 3); !errors.Is(err, ErrConstraint) {
		t.Fatalf("duplicate slug update error = %v", err)
	}
	// Point updates and deletes for absent primary keys are no-ops.
	if result, err := db.Exec(ctx, `UPDATE items SET title = ? WHERE id = ?`, "missing", 999999); err != nil || result.RowsAffected != 0 {
		t.Fatalf("missing update: result=%+v err=%v", result, err)
	}
	if result, err := db.Exec(ctx, `DELETE FROM items WHERE id = ?`, 999999); err != nil || result.RowsAffected != 0 {
		t.Fatalf("missing delete: result=%+v err=%v", result, err)
	}
	for _, id := range []int64{1, 600, initialRows} {
		if result, err := db.Exec(ctx, `DELETE FROM items WHERE id = ?`, id); err != nil || result.RowsAffected != 1 {
			t.Fatalf("delete %d: result=%+v err=%v", id, result, err)
		}
	}
	if _, err := db.Exec(ctx, `INSERT INTO items (title, slug, body, published) VALUES (?, ?, ?, ?)`, "After delete", "slug-after-delete", "body", 1); err != nil {
		t.Fatal(err)
	}
	var total int64
	rows, err := db.Query(ctx, `SELECT count(*) FROM items`)
	if err != nil {
		t.Fatal(err)
	}
	if !rows.Next() {
		t.Fatal("no count row")
	}
	if err := rows.Scan(&total); err != nil {
		rows.Close()
		t.Fatal(err)
	}
	rows.Close()
	if total != initialRows-2 {
		t.Fatalf("count = %d, want %d", total, initialRows-2)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if got := querySQL(t, path, `PRAGMA integrity_check`); got != "ok" {
		t.Fatalf("integrity = %s", got)
	}
	if got := querySQL(t, path, `SELECT count(*) FROM items;`); got != fmt.Sprint(initialRows-2) {
		t.Fatalf("sqlite count = %s", got)
	}
	if got := querySQL(t, path, `SELECT count(*) FROM items INDEXED BY items_slug_uniq;`); got != fmt.Sprint(initialRows-2) {
		t.Fatalf("unique index count = %s", got)
	}
	if got := querySQL(t, path, `SELECT title FROM items WHERE slug = 'slug-500-moved';`); got != "Title 500 updated" {
		t.Fatalf("updated row = %q", got)
	}
}

func TestIncrementalFallbackWithOverflowCells(t *testing.T) {
	path := filepath.Join(t.TempDir(), "incremental_overflow.db")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err := db.Exec(ctx, `CREATE TABLE docs (id INTEGER PRIMARY KEY, slug TEXT UNIQUE NOT NULL, body TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO docs (slug, body) VALUES (?, ?)`, "one", "small"); err != nil {
		t.Fatal(err)
	}
	large := strings.Repeat("x", 6000)
	if _, err := db.Exec(ctx, `UPDATE docs SET body = ? WHERE id = ?`, large, 1); err != nil {
		t.Fatalf("update large: %v", err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO docs (slug, body) VALUES (?, ?)`, "two", large); err != nil {
		t.Fatalf("insert large: %v", err)
	}
	if _, err := db.Exec(ctx, `UPDATE docs SET slug = ? WHERE id = ?`, "two-moved", 2); err != nil {
		t.Fatalf("update large indexed: %v", err)
	}
	if _, err := db.Exec(ctx, `DELETE FROM docs WHERE id = ?`, 1); err != nil {
		t.Fatalf("delete large: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if got := querySQL(t, path, `PRAGMA integrity_check`); got != "ok" {
		t.Fatalf("integrity = %s", got)
	}
	if got := querySQL(t, path, `SELECT count(*) FROM docs;`); got != "1" {
		t.Fatalf("count = %s", got)
	}
	if got := querySQL(t, path, `SELECT length(body) FROM docs WHERE slug = 'two-moved';`); got != "6000" {
		t.Fatalf("length = %s", got)
	}
}

func TestIncrementalDeepTreesSmallPages(t *testing.T) {
	path := filepath.Join(t.TempDir(), "incremental_deep.db")
	if err := createEmptyDatabaseSize(path, 512, 0); err != nil {
		t.Fatal(err)
	}
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err := db.Exec(ctx, `CREATE TABLE deep (id INTEGER PRIMARY KEY, code TEXT UNIQUE NOT NULL, body TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	const rows = 400
	for i := 1; i <= rows; i++ {
		if _, err := db.Exec(ctx, `INSERT INTO deep (code, body) VALUES (?, ?)`, fmt.Sprintf("code-%04d", i), strings.Repeat("x", 110)); err != nil {
			t.Fatalf("insert %d: %v", i, err)
		}
	}
	for _, id := range []int64{1, 50, 200, 399} {
		if _, err := db.Exec(ctx, `UPDATE deep SET code = ?, body = ? WHERE id = ?`, fmt.Sprintf("moved-%04d", id), strings.Repeat("y", 120), id); err != nil {
			t.Fatalf("update %d: %v", id, err)
		}
	}
	for _, id := range []int64{2, 100, 250, 400} {
		if _, err := db.Exec(ctx, `DELETE FROM deep WHERE id = ?`, id); err != nil {
			t.Fatalf("delete %d: %v", id, err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if got := querySQL(t, path, `PRAGMA integrity_check`); got != "ok" {
		t.Fatalf("integrity = %s", got)
	}
	if got := querySQL(t, path, `SELECT count(*) FROM deep;`); got != "396" {
		t.Fatalf("count = %s", got)
	}
	if got := querySQL(t, path, `SELECT count(*) FROM deep INDEXED BY deep_code_uniq;`); got != "396" {
		t.Fatalf("index count = %s", got)
	}
	if got := querySQL(t, path, `SELECT body FROM deep WHERE code = 'moved-0200';`); got != strings.Repeat("y", 120) {
		t.Fatalf("updated body mismatch: %q", got)
	}
}

func TestIncrementalMultiRowInsert(t *testing.T) {
	path := filepath.Join(t.TempDir(), "multi_insert.db")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err := db.Exec(ctx, `CREATE TABLE entries (id INTEGER PRIMARY KEY, slug TEXT UNIQUE NOT NULL, title TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO entries (slug, title) VALUES (?, ?), (?, ?), (?, ?)`,
		"a", "A", "b", "B", "c", "C"); err != nil {
		t.Fatal(err)
	}
	// Duplicate unique slug inside one statement must fail atomically before
	// any row is inserted.
	if _, err := db.Exec(ctx, `INSERT INTO entries (slug, title) VALUES (?, ?), (?, ?)`,
		"d", "D", "a", "duplicate"); !errors.Is(err, ErrConstraint) {
		t.Fatalf("batch duplicate error = %v", err)
	}
	var count int64
	rows, err := db.Query(ctx, `SELECT count(*) FROM entries`)
	if err != nil {
		t.Fatal(err)
	}
	if !rows.Next() {
		t.Fatal("no count row")
	}
	if err := rows.Scan(&count); err != nil {
		t.Fatal(err)
	}
	rows.Close()
	if count != 3 {
		t.Fatalf("count after rejected batch = %d", count)
	}
	if _, err := db.Exec(ctx, `INSERT INTO entries (slug, title) VALUES (?, ?), (?, ?)`,
		"d", "D", "e", "E"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO entries (id, slug, title) VALUES (?, ?, ?), (?, ?, ?)`,
		10, "ten", "Ten", 11, "eleven", "Eleven"); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if got := querySQL(t, path, `PRAGMA integrity_check`); got != "ok" {
		t.Fatalf("integrity = %s", got)
	}
	if got := querySQL(t, path, `SELECT count(*) FROM entries;`); got != "7" {
		t.Fatalf("final count = %s", got)
	}
	if got := querySQL(t, path, `SELECT count(*) FROM entries INDEXED BY entries_slug_uniq;`); got != "7" {
		t.Fatalf("index count = %s", got)
	}
}
