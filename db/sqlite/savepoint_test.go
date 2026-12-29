package sqlite

import (
	"context"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestSavepoints(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "sp.db")
	database, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := database.Exec(ctx, `CREATE TABLE items (id INTEGER PRIMARY KEY, name TEXT NOT NULL UNIQUE)`); err != nil {
		t.Fatal(err)
	}
	tx, err := database.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	run := func(statement string, args ...any) {
		t.Helper()
		if _, err := tx.Exec(ctx, statement, args...); err != nil {
			t.Fatalf("%s: %v", statement, err)
		}
	}
	count := func() int {
		t.Helper()
		rows, err := tx.Query(ctx, `SELECT name FROM items`)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		total := 0
		for rows.Next() {
			total++
		}
		return total
	}
	insert := `INSERT INTO items (name) VALUES (?)`
	run(insert, "kept")
	run("SAVEPOINT outer_sp")
	run(insert, "outer")
	run("SAVEPOINT inner_sp")
	// Enough data to allocate new pages and split the tree.
	for i := range 40 {
		run(insert, strings.Repeat("x", 500)+string(rune('A'+i)))
	}
	run("CREATE TABLE temp_table (id INTEGER PRIMARY KEY)")
	run("RELEASE SAVEPOINT inner_sp")
	run("ROLLBACK TO SAVEPOINT outer_sp")
	if got := count(); got != 1 {
		t.Fatalf("after rollback: %d rows", got)
	}
	if _, ok := database.Table("temp_table"); ok {
		t.Fatal("rolled back table still listed")
	}
	// The savepoint survives the rollback.
	run(insert, "again")
	run("RELEASE outer_sp")
	if _, err := tx.Exec(ctx, "ROLLBACK TO outer_sp"); err == nil {
		t.Fatal("released savepoint still usable")
	}
	// A failing statement leaves no partial rows behind.
	if _, err := tx.Exec(ctx, `INSERT INTO items (name) VALUES ('partial'), ('kept')`); err == nil {
		t.Fatal("duplicate accepted")
	}
	if got := count(); got != 2 {
		t.Fatalf("after failed statement: %d rows", got)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := database.Close(); err != nil {
		t.Fatal(err)
	}
	if binary, err := exec.LookPath("sqlite3"); err == nil {
		output, err := exec.Command(binary, path, "PRAGMA integrity_check").CombinedOutput()
		if err != nil || strings.TrimSpace(string(output)) != "ok" {
			t.Fatalf("integrity_check = %s, %v", output, err)
		}
	}
	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	rows, err := reopened.Query(ctx, `SELECT name FROM items`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	total := 0
	for rows.Next() {
		total++
	}
	if total != 2 {
		t.Fatalf("after reopen: %d rows", total)
	}
}
