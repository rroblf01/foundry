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

func TestPartialUniqueIndex(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "partial.db")
	connection, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	run := func(statement string, args ...any) {
		t.Helper()
		if _, err := connection.Exec(ctx, statement, args...); err != nil {
			t.Fatalf("%s: %v", statement, err)
		}
	}
	rejected := func(statement string) {
		t.Helper()
		if _, err := connection.Exec(ctx, statement); !errors.Is(err, errs.ErrIntegrity) {
			t.Fatalf("%s = %v, want a unique violation", statement, err)
		}
	}
	run(`CREATE TABLE plans (id INTEGER PRIMARY KEY, owner INTEGER NOT NULL, state TEXT NOT NULL)`)
	run(`INSERT INTO plans (owner, state) VALUES (1, 'old')`)
	run(`INSERT INTO plans (owner, state) VALUES (1, 'old')`)
	run(`CREATE UNIQUE INDEX one_active ON plans (owner) WHERE (state = 'active') AND owner > 0`)
	run(`INSERT INTO plans (owner, state) VALUES (1, 'active')`)
	run(`INSERT INTO plans (owner, state) VALUES (1, 'old')`)
	rejected(`INSERT INTO plans (owner, state) VALUES (1, 'active')`)
	rejected(`UPDATE plans SET state = 'active' WHERE id = 1`)
	// Leaving the condition frees the key, entering it claims it.
	run(`UPDATE plans SET state = 'old' WHERE id = 3`)
	run(`UPDATE plans SET state = 'active' WHERE id = 1`)
	rejected(`INSERT INTO plans (owner, state) VALUES (1, 'active')`)
	run(`DELETE FROM plans WHERE id = 2`)
	run(`DELETE FROM plans WHERE id = 1`)
	run(`INSERT INTO plans (owner, state) VALUES (1, 'active')`)
	if err := connection.RenameColumn(ctx, "plans", "state", "status"); err != nil {
		t.Fatal(err)
	}
	rejected(`INSERT INTO plans (owner, status) VALUES (1, 'active')`)
	run(`INSERT INTO plans (owner, status) VALUES (1, 'old')`)
	if err := connection.Close(); err != nil {
		t.Fatal(err)
	}
	if binary, err := exec.LookPath("sqlite3"); err == nil {
		out, err := exec.Command(binary, path, "PRAGMA integrity_check").CombinedOutput()
		if err != nil || strings.TrimSpace(string(out)) != "ok" {
			t.Fatalf("integrity check: %s %v", out, err)
		}
	}
	connection, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	rejected(`INSERT INTO plans (owner, status) VALUES (1, 'active')`)
}
