package sqlite

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

func TestForeignKeyDeleteActions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "foreign.db")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	for _, statement := range []string{
		`CREATE TABLE parents (id INTEGER PRIMARY KEY, name TEXT)`,
		`CREATE TABLE children (id INTEGER PRIMARY KEY, parent_id INTEGER REFERENCES parents (id) ON DELETE CASCADE, name TEXT)`,
		`CREATE TABLE null_children (id INTEGER PRIMARY KEY, parent_id INTEGER REFERENCES parents (id) ON DELETE SET NULL, name TEXT)`,
		`CREATE TABLE restricted (id INTEGER PRIMARY KEY, parent_id INTEGER REFERENCES parents (id) ON DELETE RESTRICT, name TEXT)`,
		`CREATE TABLE default_children (id INTEGER PRIMARY KEY, parent_id INTEGER DEFAULT 2 REFERENCES parents (id) ON DELETE SET DEFAULT, name TEXT)`,
	} {
		if _, err := db.Exec(ctx, statement); err != nil {
			t.Fatalf("schema: %v", err)
		}
	}
	if _, err := db.Exec(ctx, `INSERT INTO parents (id, name) VALUES (?, ?), (?, ?)`, 1, "one", 2, "two"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO children (id, parent_id, name) VALUES (?, ?, ?), (?, ?, ?)`,
		10, 1, "a", 11, 2, "b"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO null_children (id, parent_id, name) VALUES (?, ?, ?)`, 20, 1, "n"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO restricted (id, parent_id, name) VALUES (?, ?, ?)`, 30, 2, "r"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO default_children (id, parent_id, name) VALUES (?, ?, ?)`, 40, 1, "d"); err != nil {
		t.Fatal(err)
	}
	if err := db.CreateIndex(ctx, "children", "children_parent_idx", []string{"parent_id"}, false); err != nil {
		t.Fatalf("index: %v", err)
	}

	if _, err := db.Exec(ctx, `DELETE FROM parents WHERE id = ?`, 1); err != nil {
		t.Fatalf("cascade delete: %v", err)
	}
	if count, err := tableCount(db, "children"); err != nil || count != 1 {
		t.Fatalf("children after cascade = %d, %v", count, err)
	}
	rows, err := db.loadRawRows("null_children")
	if err != nil || len(rows) != 1 || rows[0].values[1] != nil {
		t.Fatalf("set null = %+v, %v", rows, err)
	}
	defaultRows, err := db.loadRawRows("default_children")
	if err != nil || len(defaultRows) != 1 || fmt.Sprint(defaultRows[0].values[1]) != "2" {
		t.Fatalf("set default = %+v, %v", defaultRows, err)
	}

	// RESTRICT aborts and rolls back the whole statement.
	if _, err := db.Exec(ctx, `DELETE FROM parents WHERE id = ?`, 2); !errors.Is(err, ErrConstraint) {
		t.Fatalf("restrict error = %v", err)
	}
	if count, err := tableCount(db, "parents"); err != nil || count != 1 {
		t.Fatalf("parents after restrict = %d, %v", count, err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	output := strings.Split(querySQL(t, path,
		`PRAGMA integrity_check; SELECT count(*) FROM pragma_foreign_key_check; SELECT sql FROM sqlite_master WHERE name='children'`), "\n")
	if len(output) < 3 || output[0] != "ok" {
		t.Fatalf("integrity output = %v", output)
	}
	if output[1] != "0" {
		t.Errorf("foreign_key_check reported violations: %v", output)
	}
	if !strings.Contains(strings.ToUpper(output[2]), "REFERENCES") {
		t.Errorf("schema lost REFERENCES: %q", output[2])
	}
}

func tableCount(db *DB, table string) (int, error) {
	rows, err := db.loadRawRows(table)
	return len(rows), err
}

func TestForeignKeyInsertAndUpdateValidation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "fk_validation.db")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	if _, err := db.Exec(ctx, `CREATE TABLE parents (id INTEGER PRIMARY KEY, name TEXT)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `CREATE TABLE kids (id INTEGER PRIMARY KEY, parent_id INTEGER NOT NULL REFERENCES parents (id) ON DELETE CASCADE)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO parents (id, name) VALUES (?, ?), (?, ?)`, 1, "one", 2, "two"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO kids (id, parent_id) VALUES (?, ?)`, 10, 1); err != nil {
		t.Fatalf("valid insert: %v", err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO kids (id, parent_id) VALUES (?, ?)`, 11, 99); !errors.Is(err, ErrConstraint) {
		t.Fatalf("missing parent insert error = %v", err)
	}
	if _, err := db.Exec(ctx, `UPDATE kids SET parent_id = ? WHERE id = ?`, 99, 10); !errors.Is(err, ErrConstraint) {
		t.Fatalf("missing parent update error = %v", err)
	}
	rows, err := db.loadRawRows("kids")
	if err != nil || len(rows) != 1 || rows[0].values[1] != int64(1) {
		t.Fatalf("row changed after failed update: %+v, %v", rows, err)
	}
	if _, err := db.Exec(ctx, `UPDATE kids SET parent_id = ? WHERE id = ?`, 2, 10); err != nil {
		t.Fatalf("valid update: %v", err)
	}
	rows, err = db.loadRawRows("kids")
	if err != nil || rows[0].values[1] != int64(2) {
		t.Fatalf("valid update not applied: %+v, %v", rows, err)
	}
}

func TestSelfReferentialCascade(t *testing.T) {
	path := filepath.Join(t.TempDir(), "self_foreign.db")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	if _, err := db.Exec(ctx, `CREATE TABLE nodes (id INTEGER PRIMARY KEY, parent_id INTEGER REFERENCES nodes (id) ON DELETE CASCADE)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO nodes (id, parent_id) VALUES (?, ?), (?, ?), (?, ?)`,
		1, nil, 2, 1, 3, 2); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `DELETE FROM nodes WHERE id = ?`, 1); err != nil {
		t.Fatalf("self cascade: %v", err)
	}
	if count, err := tableCount(db, "nodes"); err != nil || count != 0 {
		t.Fatalf("nodes after self cascade = %d, %v", count, err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if output := querySQL(t, path, `PRAGMA integrity_check`); output != "ok" {
		t.Fatalf("integrity = %q", output)
	}
}

func TestAlterColumnReference(t *testing.T) {
	path := filepath.Join(t.TempDir(), "alter_ref.db")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	if _, err := db.Exec(ctx, `CREATE TABLE parents (id INTEGER PRIMARY KEY)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `CREATE TABLE kids (id INTEGER PRIMARY KEY, parent_id INTEGER REFERENCES parents (id) ON DELETE CASCADE)`); err != nil {
		t.Fatal(err)
	}
	if err := db.alterColumnReference("kids", "parent_id", "", "", ""); err != nil {
		t.Fatal(err)
	}
	columns, err := db.Columns("kids")
	if err != nil {
		t.Fatal(err)
	}
	position := findColumn(columns, "parent_id")
	if position < 0 || columns[position].References != nil {
		t.Fatalf("reference not removed: %+v", columns[position])
	}
	if err := db.alterColumnReference("kids", "parent_id", "parents", "id", "SET NULL"); err != nil {
		t.Fatal(err)
	}
	columns, _ = db.Columns("kids")
	position = findColumn(columns, "parent_id")
	if columns[position].References == nil || columns[position].References.OnDelete != "SET NULL" {
		t.Fatalf("reference not re-added: %+v", columns[position])
	}
}

func TestForeignKeyUpdateActions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "foreign_update.db")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	for _, statement := range []string{
		`CREATE TABLE parents (id TEXT PRIMARY KEY, name TEXT) WITHOUT ROWID`,
		`CREATE TABLE cascade_children (id INTEGER PRIMARY KEY, parent_id TEXT REFERENCES parents (id) ON UPDATE CASCADE)`,
		`CREATE TABLE null_children (id INTEGER PRIMARY KEY, parent_id TEXT REFERENCES parents (id) ON UPDATE SET NULL)`,
		`CREATE TABLE default_children (id INTEGER PRIMARY KEY, parent_id TEXT DEFAULT 'p2' REFERENCES parents (id) ON UPDATE SET DEFAULT)`,
		`CREATE TABLE restrict_children (id INTEGER PRIMARY KEY, parent_id TEXT REFERENCES parents (id) ON UPDATE RESTRICT)`,
	} {
		if _, err := db.Exec(ctx, statement); err != nil {
			t.Fatalf("schema: %v", err)
		}
	}
	if _, err := db.Exec(ctx, `INSERT INTO parents (id, name) VALUES ('p1', 'one'), ('p2', 'two')`); err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{
		`INSERT INTO cascade_children (id, parent_id) VALUES (1, 'p1')`,
		`INSERT INTO null_children (id, parent_id) VALUES (1, 'p1')`,
		`INSERT INTO default_children (id, parent_id) VALUES (1, 'p1')`,
		`INSERT INTO restrict_children (id, parent_id) VALUES (1, 'p2')`,
	} {
		if _, err := db.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(ctx, `UPDATE parents SET id = 'p1x' WHERE id = 'p1'`); err != nil {
		t.Fatalf("cascade update: %v", err)
	}
	cascade, err := db.loadRawRows("cascade_children")
	if err != nil || len(cascade) != 1 || fmt.Sprint(cascade[0].values[1]) != "p1x" {
		t.Fatalf("cascade = %+v, %v", cascade, err)
	}
	nullRows, err := db.loadRawRows("null_children")
	if err != nil || len(nullRows) != 1 || nullRows[0].values[1] != nil {
		t.Fatalf("set null = %+v, %v", nullRows, err)
	}
	defaultRows, err := db.loadRawRows("default_children")
	if err != nil || len(defaultRows) != 1 || fmt.Sprint(defaultRows[0].values[1]) != "p2" {
		t.Fatalf("set default = %+v, %v", defaultRows, err)
	}
	if _, err := db.Exec(ctx, `UPDATE parents SET id = 'p2x' WHERE id = 'p2'`); !errors.Is(err, ErrConstraint) {
		t.Fatalf("restrict update error = %v", err)
	}
	if rows, err := db.loadRawRows("parents"); err != nil || len(rows) != 2 || fmt.Sprint(rows[1].values[0]) != "p2" {
		t.Fatalf("parents after restrict = %+v, %v", rows, err)
	}
	if err := db.AlterColumnType(ctx, "cascade_children", "parent_id", "TEXT"); err != nil {
		t.Fatalf("alter: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	output := querySQL(t, path, `PRAGMA integrity_check; SELECT count(*) FROM pragma_foreign_key_check; SELECT sql FROM sqlite_master WHERE name='cascade_children'`)
	if !strings.Contains(output, "ok\n") || !strings.Contains(output, "\n0\n") || !strings.Contains(strings.ToUpper(output), "ON UPDATE CASCADE") {
		t.Fatalf("oracle = %q", output)
	}
}

func TestForeignKeyUpdateSelfReferenceActions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "self_update.db")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	for _, statement := range []string{
		`CREATE TABLE nodes_cascade (id TEXT PRIMARY KEY, parent_id TEXT REFERENCES nodes_cascade (id) ON UPDATE CASCADE) WITHOUT ROWID`,
		`CREATE TABLE nodes_null (id TEXT PRIMARY KEY, parent_id TEXT REFERENCES nodes_null (id) ON UPDATE SET NULL) WITHOUT ROWID`,
		`CREATE TABLE nodes_default (id TEXT PRIMARY KEY, parent_id TEXT DEFAULT 'root' REFERENCES nodes_default (id) ON UPDATE SET DEFAULT) WITHOUT ROWID`,
		`CREATE TABLE nodes_restrict (id TEXT PRIMARY KEY, parent_id TEXT REFERENCES nodes_restrict (id) ON UPDATE RESTRICT) WITHOUT ROWID`,
	} {
		if _, err := db.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(ctx, `INSERT INTO nodes_cascade (id, parent_id) VALUES ('a', NULL), ('b', 'a')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `UPDATE nodes_cascade SET id = 'a2' WHERE id = 'a'`); err != nil {
		t.Fatalf("cascade: %v", err)
	}
	cascade, err := db.loadRawRows("nodes_cascade")
	if err != nil {
		t.Fatal(err)
	}
	if len(cascade) != 2 || fmt.Sprint(cascade[0].values[0]) != "a2" || fmt.Sprint(cascade[1].values[1]) != "a2" {
		t.Fatalf("cascade rows = %+v", cascade)
	}

	if _, err := db.Exec(ctx, `INSERT INTO nodes_null (id, parent_id) VALUES ('a', NULL), ('b', 'a')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `UPDATE nodes_null SET id = 'a2' WHERE id = 'a'`); err != nil {
		t.Fatalf("set null: %v", err)
	}
	nullRows, err := db.loadRawRows("nodes_null")
	if err != nil || len(nullRows) != 2 || nullRows[1].values[1] != nil {
		t.Fatalf("set null rows = %+v, %v", nullRows, err)
	}

	if _, err := db.Exec(ctx, `INSERT INTO nodes_default (id, parent_id) VALUES ('root', NULL), ('a', NULL), ('b', 'a')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `UPDATE nodes_default SET id = 'a2' WHERE id = 'a'`); err != nil {
		t.Fatalf("set default: %v", err)
	}
	defaultRows, err := db.loadRawRows("nodes_default")
	defaultParent := ""
	if err == nil {
		for _, row := range defaultRows {
			if fmt.Sprint(row.values[0]) == "b" {
				defaultParent = fmt.Sprint(row.values[1])
			}
		}
	}
	if err != nil || len(defaultRows) != 3 || defaultParent != "root" {
		t.Fatalf("set default rows = %+v, %v", defaultRows, err)
	}

	if _, err := db.Exec(ctx, `INSERT INTO nodes_restrict (id, parent_id) VALUES ('a', NULL), ('b', 'a')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `UPDATE nodes_restrict SET id = 'a2' WHERE id = 'a'`); !errors.Is(err, ErrConstraint) {
		t.Fatalf("restrict error = %v", err)
	}
	if rows, err := db.loadRawRows("nodes_restrict"); err != nil || len(rows) != 2 || fmt.Sprint(rows[0].values[0]) != "a" {
		t.Fatalf("restrict rows = %+v, %v", rows, err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if output := querySQL(t, path, `PRAGMA integrity_check; SELECT count(*) FROM pragma_foreign_key_check`); !strings.Contains(output, "ok\n") || !strings.HasSuffix(strings.TrimSpace(output), "0") {
		t.Fatalf("oracle = %q", output)
	}
}
