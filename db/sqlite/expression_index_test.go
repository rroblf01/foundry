package sqlite

import (
	"context"
	"errors"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3/errs"
)

func TestExpressionIndex(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "expr.db")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	run := func(statement string, args ...any) error {
		_, err := db.Exec(ctx, statement, args...)
		return err
	}
	must := func(statement string, args ...any) {
		t.Helper()
		if err := run(statement, args...); err != nil {
			t.Fatalf("%s: %v", statement, err)
		}
	}
	duplicate := func(statement string, args ...any) {
		t.Helper()
		if err := run(statement, args...); !errors.Is(err, errs.ErrIntegrity) && !errors.Is(err, ErrConstraint) {
			t.Fatalf("%s: err = %v, want a constraint failure", statement, err)
		}
	}
	must(`CREATE TABLE people (id INTEGER PRIMARY KEY, name TEXT, team TEXT, points INTEGER)`)
	must(`INSERT INTO people (name, team, points) VALUES ('Ada', 'a', 1), ('Bob', 'a', 2)`)
	must(`CREATE UNIQUE INDEX people_name ON people (lower(name))`)
	must(`CREATE INDEX "people_mix" ON people (team, (points * 2 + length(name)) DESC, coalesce(team, 'x,)'))`)
	must(`CREATE UNIQUE INDEX people_partial ON people (upper(team)) WHERE points > 100`)
	duplicate(`INSERT INTO people (name) VALUES ('ADA')`)
	duplicate(`UPDATE people SET name = 'ada' WHERE name = 'Bob'`)
	must(`UPDATE people SET name = 'ADA' WHERE name = 'Ada'`)
	must(`INSERT INTO people (name, team, points) VALUES ('Cid', 'b', 200), (NULL, 'B', 3), (NULL, 'b', 4)`)
	duplicate(`INSERT INTO people (name, team, points) VALUES ('Dee', 'B', 300)`)
	for i := range 300 {
		name := "person-" + strings.Repeat("x", i%40) + string(rune('a'+i%26)) + strings.Repeat("y", i/26)
		must(`INSERT INTO people (name, team, points) VALUES ($1, 'c', $2)`, name, i%90)
	}
	must(`DELETE FROM people WHERE name = 'ADA'`)
	must(`INSERT INTO people (name) VALUES ('ada')`)
	// Rows that already collide prevent the index.
	if err := run(`CREATE UNIQUE INDEX people_team ON people (lower(team))`); err == nil {
		t.Fatal("unique expression index over duplicates was created")
	}
	for _, bad := range []string{
		`CREATE INDEX bad ON people (random())`,
		`CREATE INDEX bad ON people (lower(missing))`,
		`CREATE INDEX bad ON people (1 + 1)`,
		`CREATE INDEX bad ON people ((SELECT 1))`,
		`CREATE INDEX bad ON people (missing)`,
	} {
		if err := run(bad); err == nil {
			t.Errorf("%s: accepted", bad)
		}
	}
	// Renaming a column follows it into the expressions.
	tx, err := db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := tx.(*Tx).RenameColumn(ctx, "people", "name", "title"); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	duplicate(`INSERT INTO people (title) VALUES ('BOB')`)
	if err := db.Vacuum(ctx); err != nil {
		t.Fatal(err)
	}
	duplicate(`INSERT INTO people (title) VALUES ('BOB')`)
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if db, err = Open(path); err != nil {
		t.Fatal(err)
	}
	duplicate(`INSERT INTO people (title) VALUES ('cid')`)

	oracle := func() {
		t.Helper()
		if _, err := exec.LookPath("sqlite3"); err != nil {
			t.Log("sqlite3 not installed")
			return
		}
		out, err := exec.Command("sqlite3", path, "PRAGMA integrity_check").CombinedOutput()
		if err != nil || strings.TrimSpace(string(out)) != "ok" {
			t.Fatalf("integrity_check: %v %s", err, out)
		}
	}
	oracle()
	// Dropping a column drops the indexes computed from it.
	tx, err = db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := tx.(*Tx).DropColumn(ctx, "people", "title"); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	indexes, err := db.indexesFor("people")
	if err != nil || len(indexes) != 1 || indexes[0].Name != "people_partial" {
		t.Fatalf("indexes = %+v, %v", indexes, err)
	}
	must(`DROP INDEX people_partial`)
	oracle()
}
