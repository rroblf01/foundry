package sqlite

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

func TestExternalConnectionChangesVisible(t *testing.T) {
	path := filepath.Join(t.TempDir(), "external_changes.db")
	first, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	ctx := context.Background()
	if _, err := first.Exec(ctx, `CREATE TABLE base_items (id INTEGER PRIMARY KEY, name TEXT)`); err != nil {
		t.Fatal(err)
	}
	if _, err := first.Exec(ctx, `INSERT INTO base_items (id, name) VALUES (?, ?)`, 1, "base"); err != nil {
		t.Fatal(err)
	}

	second, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := second.Exec(ctx, `CREATE TABLE external_items (id INTEGER PRIMARY KEY, name TEXT)`); err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 20; i++ {
		if _, err := second.Exec(ctx, `INSERT INTO external_items (id, name) VALUES (?, ?)`, i, fmt.Sprintf("item-%d", i)); err != nil {
			t.Fatal(err)
		}
	}
	if err := second.Close(); err != nil {
		t.Fatal(err)
	}

	count, err := func() (int64, error) {
		rows, err := first.Query(ctx, `SELECT count(*) FROM external_items`)
		if err != nil {
			return 0, err
		}
		defer rows.Close()
		if !rows.Next() {
			return 0, errors.New("no count row")
		}
		var n int64
		if err := rows.Scan(&n); err != nil {
			return 0, err
		}
		return n, nil
	}()
	if err != nil || count != 20 {
		t.Fatalf("count = %d, err = %v", count, err)
	}
	if _, err := first.Exec(ctx, `INSERT INTO external_items (id, name) VALUES (?, ?)`, 21, "from-first"); err != nil {
		t.Fatalf("first handle write after external DDL: %v", err)
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	if got := querySQL(t, path, `SELECT count(*) FROM external_items`); got != "21" {
		t.Fatalf("external count = %s", got)
	}
	if got := querySQL(t, path, `PRAGMA integrity_check`); got != "ok" {
		t.Fatalf("integrity = %s", got)
	}
}

func TestUniqueTableIsValidInSQLite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "unique_valid.db")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err := db.Exec(ctx, `CREATE TABLE items (id INTEGER PRIMARY KEY, code TEXT UNIQUE NOT NULL, body TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	for start := 0; start < 600; start += 40 {
		var query strings.Builder
		query.WriteString(`INSERT INTO items (code, body) VALUES `)
		args := make([]any, 0, 80)
		for i := 0; i < 40; i++ {
			n := start + i
			if i > 0 {
				query.WriteString(",")
			}
			query.WriteString("(?, ?)")
			args = append(args, fmt.Sprintf("code-%04d", n), strings.Repeat("x", 200))
		}
		if _, err := db.Exec(ctx, query.String(), args...); err != nil {
			t.Fatalf("batch %d: %v", start, err)
		}
	}
	if _, err := db.Exec(ctx, `INSERT INTO items (code, body) VALUES (?, ?)`, "code-0400", "duplicate"); !errors.Is(err, ErrConstraint) {
		t.Fatalf("duplicate error = %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if got := querySQL(t, path, `PRAGMA integrity_check`); got != "ok" {
		t.Fatalf("integrity = %s", got)
	}
	if got := querySQL(t, path, `SELECT count(*) FROM items;`); got != "600" {
		t.Fatalf("table count = %s", got)
	}
	if got := querySQL(t, path, `SELECT count(*) FROM items INDEXED BY items_code_uniq;`); got != "600" {
		t.Fatalf("unique index count = %s", got)
	}
	if got := querySQL(t, path, `SELECT count(*) FROM sqlite_master WHERE name LIKE 'sqlite_autoindex%';`); got != "0" {
		t.Fatalf("unexpected autoindexes = %s", got)
	}
}

func TestMultiPageIndexIntegrity(t *testing.T) {
	path := filepath.Join(t.TempDir(), "multi_index.db")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err := db.Exec(ctx, `CREATE TABLE entries (id INTEGER PRIMARY KEY, payload TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `CREATE INDEX entries_payload_idx ON entries (payload)`); err != nil {
		t.Fatal(err)
	}
	for start := 0; start < 520; start += 40 {
		var query strings.Builder
		query.WriteString(`INSERT INTO entries (payload) VALUES `)
		args := make([]any, 0, 40)
		for i := 0; i < 40; i++ {
			n := start + i
			if i > 0 {
				query.WriteString(",")
			}
			query.WriteString("(?)")
			args = append(args, fmt.Sprintf("payload-%04d-%s", n, strings.Repeat("y", 80)))
		}
		if _, err := db.Exec(ctx, query.String(), args...); err != nil {
			t.Fatalf("batch %d: %v", start, err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if got := querySQL(t, path, `PRAGMA integrity_check`); got != "ok" {
		t.Fatalf("integrity = %s", got)
	}
	if got := querySQL(t, path, `SELECT count(*) FROM entries INDEXED BY entries_payload_idx;`); got != "520" {
		t.Fatalf("index count = %s", got)
	}
}

func TestLikeMatchEscape(t *testing.T) {
	tests := []struct {
		text, pattern string
		escape        rune
		want          bool
	}{
		{"Hello World", "%world%", 0, true},
		{"Hello World", "hello_", 0, false},
		{"abc", "a_c", 0, true},
		{"a%c", `a\%c`, '\\', true},
		{"abc", `a\%c`, '\\', false},
		{"a_c", `a\_c`, '\\', true},
		{"axc", `a\_c`, '\\', false},
		{"100%", "%\\%%", '\\', true},
		{"abc", "abc%", 0, true},
		{"abc", "abcd%", 0, false},
		{"", "%", 0, true},
		{"", "_", 0, false},
		{"multiple %% percent", "%\\%\\%%", '\\', true},
	}
	for _, test := range tests {
		if got := likeMatchEscape(test.text, test.pattern, test.escape); got != test.want {
			t.Errorf("likeMatchEscape(%q, %q, %q) = %v, want %v", test.text, test.pattern, test.escape, got, test.want)
		}
	}
}

func TestNonIntegerAndCompositePrimaryKeysAreValidInSQLite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "primary_keys.db")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	for _, statement := range []string{
		`CREATE TABLE text_pk (id TEXT PRIMARY KEY, body TEXT NOT NULL)`,
		`CREATE TABLE composite_pk (tenant TEXT NOT NULL, code TEXT NOT NULL, body TEXT NOT NULL, PRIMARY KEY (tenant, code))`,
	} {
		if _, err := db.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(ctx, `INSERT INTO text_pk (id, body) VALUES (?, ?)`, "one", "body"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO text_pk (id, body) VALUES (?, ?)`, "one", "duplicate"); !errors.Is(err, ErrConstraint) {
		t.Fatalf("duplicate text primary key error = %v", err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO composite_pk (tenant, code, body) VALUES (?, ?, ?), (?, ?, ?)`,
		"acme", "a", "first", "acme", "b", "second"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO composite_pk (tenant, code, body) VALUES (?, ?, ?)`, "acme", "a", "duplicate"); !errors.Is(err, ErrConstraint) {
		t.Fatalf("duplicate composite primary key error = %v", err)
	}
	if _, err := db.Exec(ctx, `UPDATE composite_pk SET body = ? WHERE tenant = ? AND code = ?`, "updated", "acme", "a"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `DELETE FROM composite_pk WHERE tenant = ? AND code = ?`, "acme", "b"); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if got := querySQL(t, path, `PRAGMA integrity_check`); got != "ok" {
		t.Fatalf("integrity = %s", got)
	}
	if got := querySQL(t, path, `SELECT count(*) FROM text_pk;`); got != "1" {
		t.Fatalf("text_pk count = %s", got)
	}
	if got := querySQL(t, path, `SELECT count(*) FROM composite_pk INDEXED BY composite_pk_tenant_code_uniq;`); got != "1" {
		t.Fatalf("composite_pk count = %s", got)
	}
	if got := querySQL(t, path, `SELECT count(*) FROM sqlite_master WHERE name LIKE 'sqlite_autoindex%';`); got != "0" {
		t.Fatalf("unexpected autoindexes = %s", got)
	}
}

func TestExternalCompositePrimaryKeyRepair(t *testing.T) {
	path := filepath.Join(t.TempDir(), "external_pk.db")
	runSQL(t, path,
		`CREATE TABLE external_pk (tenant TEXT NOT NULL, code TEXT NOT NULL, body TEXT NOT NULL, PRIMARY KEY (tenant, code))`,
		`INSERT INTO external_pk VALUES ('acme', 'a', 'first')`,
	)
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err := db.Exec(ctx, `INSERT INTO external_pk (tenant, code, body) VALUES (?, ?, ?)`, "acme", "b", "second"); err != nil {
		t.Fatalf("repair insert: %v", err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO external_pk (tenant, code, body) VALUES (?, ?, ?)`, "acme", "a", "duplicate"); !errors.Is(err, ErrConstraint) {
		t.Fatalf("duplicate key after repair error = %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if got := querySQL(t, path, `PRAGMA integrity_check`); got != "ok" {
		t.Fatalf("integrity = %s", got)
	}
	if got := querySQL(t, path, `SELECT count(*) FROM external_pk;`); got != "2" {
		t.Fatalf("row count = %s", got)
	}
}
