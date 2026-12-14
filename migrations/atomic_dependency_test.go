package migrations

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3/db/sqlite"
)

func sqliteMigrationDB(t *testing.T) *sqlite.DB {
	t.Helper()
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "migrations.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { connection.Close() })
	return connection
}

func TestMigrationDependencyOrder(t *testing.T) {
	connection := sqliteMigrationDB(t)
	var order []string
	parent := &Migration{App: "dep", Name: "0001_parent", Operations: []Operation{RunPython{Forward: func(context.Context) error {
		order = append(order, "parent")
		return nil
	}}}}
	child := &Migration{
		App: "dep", Name: "0002_child",
		Dependencies: []Dependency{{App: "dep", Name: "0001_parent"}},
		Operations: []Operation{RunPython{Forward: func(context.Context) error {
			order = append(order, "child")
			return nil
		}}},
	}
	if _, err := Apply(context.Background(), connection, []*Migration{child, parent}); err != nil {
		t.Fatal(err)
	}
	if strings.Join(order, ",") != "parent,child" {
		t.Fatalf("order = %v", order)
	}
}

func TestMigrationMissingDependency(t *testing.T) {
	connection := sqliteMigrationDB(t)
	migration := &Migration{
		App: "dep", Name: "0001_missing",
		Dependencies: []Dependency{{App: "dep", Name: "0000_missing"}},
		Operations:   []Operation{RunSQL{SQL: `CREATE TABLE missing_dep (id INTEGER)`}},
	}
	if _, err := Apply(context.Background(), connection, []*Migration{migration}); err == nil {
		t.Fatal("missing dependency accepted")
	}
	if _, ok := connection.Table("missing_dep"); ok {
		t.Fatal("migration ran despite missing dependency")
	}
}

func TestMigrationDependencyCycle(t *testing.T) {
	connection := sqliteMigrationDB(t)
	first := &Migration{
		App: "dep", Name: "0001_a",
		Dependencies: []Dependency{{App: "dep", Name: "0002_b"}},
		Operations:   []Operation{RunPython{Forward: func(context.Context) error { return nil }}},
	}
	second := &Migration{
		App: "dep", Name: "0002_b",
		Dependencies: []Dependency{{App: "dep", Name: "0001_a"}},
		Operations:   []Operation{RunPython{Forward: func(context.Context) error { return nil }}},
	}
	if _, err := Apply(context.Background(), connection, []*Migration{first, second}); err == nil {
		t.Fatal("dependency cycle accepted")
	}
}

func TestMigrationAtomicControl(t *testing.T) {
	atomicConnection := sqliteMigrationDB(t)
	atomicMigration := &Migration{
		App: "atomic", Name: "0001_fail",
		Operations: []Operation{
			RunSQL{SQL: `CREATE TABLE atomic_table (id INTEGER)`},
			RunSQL{SQL: `CREATE TABLE broken (`},
		},
	}
	if _, err := Apply(context.Background(), atomicConnection, []*Migration{atomicMigration}); err == nil {
		t.Fatal("broken atomic migration succeeded")
	}
	if _, ok := atomicConnection.Table("atomic_table"); ok {
		t.Fatal("atomic migration was not rolled back")
	}

	nonAtomicConnection := sqliteMigrationDB(t)
	nonAtomic := false
	nonAtomicMigration := &Migration{
		App: "atomic", Name: "0002_fail", Atomic: &nonAtomic,
		Operations: []Operation{
			RunSQL{SQL: `CREATE TABLE non_atomic_table (id INTEGER)`},
			RunSQL{SQL: `CREATE TABLE broken (`},
		},
	}
	if _, err := Apply(context.Background(), nonAtomicConnection, []*Migration{nonAtomicMigration}); err == nil {
		t.Fatal("broken non-atomic migration succeeded")
	}
	if _, ok := nonAtomicConnection.Table("non_atomic_table"); !ok {
		t.Fatal("non-atomic migration was rolled back")
	}
}

func TestMigrationConflictDetection(t *testing.T) {
	connection := sqliteMigrationDB(t)
	root := &Migration{App: "conflict", Name: "0001_root", Operations: []Operation{RunPython{Forward: func(context.Context) error { return nil }}}}
	branchA := &Migration{
		App: "conflict", Name: "0002_a",
		Dependencies: []Dependency{{App: "conflict", Name: "0001_root"}},
		Operations:   []Operation{RunPython{Forward: func(context.Context) error { return nil }}},
	}
	branchB := &Migration{
		App: "conflict", Name: "0003_b",
		Dependencies: []Dependency{{App: "conflict", Name: "0001_root"}},
		Operations:   []Operation{RunPython{Forward: func(context.Context) error { return nil }}},
	}
	if _, err := Apply(context.Background(), connection, []*Migration{root, branchA, branchB}); err == nil ||
		!strings.Contains(err.Error(), "conflicting leaf migrations") {
		t.Fatalf("conflict error = %v", err)
	}

	merge := &Migration{
		App: "conflict", Name: "0004_merge",
		Dependencies: []Dependency{
			{App: "conflict", Name: "0002_a"},
			{App: "conflict", Name: "0003_b"},
		},
		Operations: []Operation{RunPython{Forward: func(context.Context) error { return nil }}},
	}
	if _, err := Apply(context.Background(), connection, []*Migration{root, branchA, branchB, merge}); err != nil {
		t.Fatalf("merge: %v", err)
	}
}

func TestSquashedMigrationPartiallyApplied(t *testing.T) {
	connection := sqliteMigrationDB(t)
	appliedMigration := &Migration{
		App: "squash", Name: "0001_a",
		Operations: []Operation{RunPython{Forward: func(context.Context) error { return nil }}},
	}
	if _, err := Apply(context.Background(), connection, []*Migration{appliedMigration}); err != nil {
		t.Fatal(err)
	}
	ran := false
	squashed := &Migration{
		App: "squash", Name: "0003_squashed", Replaces: []string{"squash.0001_a", "squash.0002_b"},
		Operations: []Operation{RunPython{Forward: func(context.Context) error {
			ran = true
			return nil
		}}},
	}
	if _, err := Apply(context.Background(), connection, []*Migration{squashed}); err == nil ||
		!strings.Contains(err.Error(), "partially applied") {
		t.Fatalf("partial squash error = %v", err)
	}
	if ran {
		t.Fatal("partially applied squashed operations ran")
	}
}
