package sqlite

import (
	"context"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestCompositeForeignKey(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "fk.db")
	database, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	run := func(statement string) error {
		_, err := database.Exec(ctx, statement)
		return err
	}
	must := func(statement string) {
		t.Helper()
		if err := run(statement); err != nil {
			t.Fatalf("%s: %v", statement, err)
		}
	}
	rejected := func(statement string) {
		t.Helper()
		if err := run(statement); err == nil {
			t.Fatalf("%s: accepted", statement)
		}
	}
	count := func(statement string) int {
		t.Helper()
		rows, err := database.Query(ctx, statement)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var n int
		if !rows.Next() {
			t.Fatal("no rows")
		}
		if err := rows.Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	must(`CREATE TABLE parent (tenant integer NOT NULL, num integer NOT NULL, UNIQUE (tenant, num))`)
	must(`CREATE TABLE child (id integer PRIMARY KEY, t integer, n integer, ` +
		`CONSTRAINT child_parent FOREIGN KEY (t, n) REFERENCES parent (tenant, num) ON DELETE CASCADE ON UPDATE CASCADE)`)
	must(`CREATE TABLE strict_child (id integer PRIMARY KEY, t integer, n integer, ` +
		`FOREIGN KEY (t, n) REFERENCES parent (tenant, num))`)
	must(`INSERT INTO parent (tenant, num) VALUES (1, 1), (1, 2), (2, 1)`)
	must(`INSERT INTO child (id, t, n) VALUES (1, 1, 1), (2, 1, 2), (3, 2, 1), (4, 9, NULL)`)
	rejected(`INSERT INTO child (id, t, n) VALUES (5, 2, 2)`)
	rejected(`UPDATE child SET n = 7 WHERE id = 1`)
	must(`INSERT INTO strict_child (id, t, n) VALUES (1, 2, 1)`)
	rejected(`DELETE FROM parent WHERE tenant = 2`)
	rejected(`UPDATE parent SET num = 9 WHERE tenant = 2`)
	must(`DELETE FROM parent WHERE tenant = 1 AND num = 1`)
	if got := count(`SELECT COUNT(*) FROM child`); got != 3 {
		t.Fatalf("children after cascade = %d", got)
	}
	must(`UPDATE parent SET num = 5 WHERE tenant = 1`)
	if got := count(`SELECT COUNT(*) FROM child WHERE t = 1 AND n = 5`); got != 1 {
		t.Fatalf("cascaded update = %d", got)
	}
	// Renames keep the key working.
	tx, err := database.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	sqliteTx := tx.(*Tx)
	if err := sqliteTx.RenameColumn(ctx, "parent", "num", "number"); err != nil {
		t.Fatal(err)
	}
	if err := sqliteTx.RenameColumn(ctx, "child", "n", "number"); err != nil {
		t.Fatal(err)
	}
	if err := sqliteTx.RenameTable(ctx, "parent", "orders"); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	rejected(`INSERT INTO child (id, t, number) VALUES (6, 3, 3)`)
	must(`INSERT INTO child (id, t, number) VALUES (6, 2, 1)`)
	// Adding a key validates existing rows.
	must(`CREATE TABLE late (t integer, n integer)`)
	must(`INSERT INTO late VALUES (8, 8)`)
	tx, err = database.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	add := func() error {
		return tx.(*Tx).AddForeignKey(ctx, "late", "late_fk", []string{"t", "n"}, "orders", []string{"tenant", "number"}, "CASCADE")
	}
	if err := add(); err == nil {
		t.Fatal("dangling rows accepted")
	}
	if _, err := tx.Exec(ctx, `DELETE FROM late`); err != nil {
		t.Fatal(err)
	}
	if err := add(); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	rejected(`INSERT INTO late VALUES (8, 8)`)
	// Index rename and table rename keep index SQL readable by SQLite.
	must(`CREATE INDEX late_part ON late (t) WHERE n > 0`)
	tx, err = database.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := tx.(*Tx).RenameIndex(ctx, "late_part", "late_positive"); err != nil {
		t.Fatal(err)
	}
	if err := tx.(*Tx).RenameTable(ctx, "late", "later"); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if cli, err := exec.LookPath("sqlite3"); err == nil {
		out, err := exec.Command(cli, path, "PRAGMA integrity_check; PRAGMA foreign_key_list(later); SELECT sql FROM sqlite_master WHERE name = 'late_positive';;").CombinedOutput()
		if err != nil || !strings.HasPrefix(string(out), "ok") || !strings.Contains(string(out), "orders") || !strings.Contains(string(out), "WHERE n > 0") {
			t.Fatalf("sqlite3: %v %s", err, out)
		}
	}
}
