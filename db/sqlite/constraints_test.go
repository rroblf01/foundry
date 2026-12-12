package sqlite

import (
	"context"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestExternalSchemaConstraintsPreserved(t *testing.T) {
	path := filepath.Join(t.TempDir(), "external.db")
	runSQL(t, path, `CREATE TABLE external (
		id INTEGER PRIMARY KEY,
		code TEXT NOT NULL UNIQUE,
		score INTEGER DEFAULT 0 CHECK (score >= 0),
		parent_id INTEGER,
		CONSTRAINT uq_pair UNIQUE (code, score),
		FOREIGN KEY (parent_id) REFERENCES external (id) ON DELETE CASCADE
	)`)
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AlterColumnType(context.Background(), "external", "code", "VARCHAR(80)"); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	schema := querySQL(t, path, `SELECT sql FROM sqlite_master WHERE type = 'table' AND name = 'external'`)
	for _, want := range []string{"NOT NULL", "UNIQUE", "DEFAULT 0", "CHECK (score >= 0)", "CONSTRAINT uq_pair UNIQUE (code, score)", "FOREIGN KEY", "ON DELETE CASCADE", "VARCHAR(80)"} {
		if !strings.Contains(strings.ToUpper(schema), strings.ToUpper(want)) {
			t.Errorf("schema missing %q:\n%s", want, schema)
		}
	}
	if output := querySQL(t, path, `PRAGMA integrity_check`); output != "ok" {
		t.Fatalf("integrity = %q", output)
	}
	runSQL(t, path, `INSERT INTO external (id, code, score) VALUES (1, 'a', 5)`)
	if output, err := runSQLExpectError(t, path, `INSERT INTO external (id, code, score) VALUES (2, 'a', 5)`); err == nil {
		t.Fatalf("duplicate code accepted: %s", output)
	}
	if output, err := runSQLExpectError(t, path, `INSERT INTO external (id, code, score) VALUES (3, 'b', -1)`); err == nil {
		t.Fatalf("negative score accepted: %s", output)
	}
	if output, err := runSQLExpectError(t, path, `INSERT INTO external (id, code, score, parent_id) VALUES (4, 'c', 1, 99)`); err == nil {
		t.Fatalf("missing parent accepted: %s", output)
	}
}

func runSQLExpectError(t *testing.T, path string, statement string) (string, error) {
	t.Helper()
	cmd := exec.Command(sqliteCLI(t), path)
	cmd.Stdin = strings.NewReader("PRAGMA foreign_keys=ON;\n" + statement + ";\n")
	output, err := cmd.CombinedOutput()
	return string(output), err
}

func TestExternalGeneratedAndCollatePreserved(t *testing.T) {
	path := filepath.Join(t.TempDir(), "generated.db")
	runSQL(t, path, `CREATE TABLE generated_items (
		id INTEGER PRIMARY KEY,
		name TEXT COLLATE NOCASE,
		slug TEXT GENERATED ALWAYS AS (lower(name)) STORED
	)`)
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AlterColumnType(context.Background(), "generated_items", "name", "VARCHAR(120)"); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	schema := querySQL(t, path, `SELECT sql FROM sqlite_master WHERE type = 'table' AND name = 'generated_items'`)
	for _, want := range []string{"COLLATE NOCASE", "GENERATED ALWAYS AS (lower(name)) STORED", "VARCHAR(120)"} {
		if !strings.Contains(strings.ToUpper(schema), strings.ToUpper(want)) {
			t.Errorf("schema missing %q:\n%s", want, schema)
		}
	}
	runSQL(t, path, `INSERT INTO generated_items (id, name) VALUES (1, 'Hello')`)
	if output := querySQL(t, path, `SELECT slug FROM generated_items WHERE id = 1`); output != "hello" {
		t.Fatalf("generated value = %q", output)
	}
	if output := querySQL(t, path, `PRAGMA integrity_check`); output != "ok" {
		t.Fatalf("integrity = %q", output)
	}
}
