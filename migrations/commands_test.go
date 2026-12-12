package migrations

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/apps"
	"github.com/rroblf01/foundry/db/sqlite"
	"github.com/rroblf01/foundry/internal/cli"
)

func TestMakeMigrationsEmpty(t *testing.T) {
	dir := t.TempDir()
	app := "example.com/emptyapp"
	if err := apps.Register(apps.Config{Name: app, Label: "emptyapp", Path: dir}); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	env := &cli.Env{Out: &out}
	if err := runMakeMigrations(context.Background(), env, []string{"--empty", "emptyapp"}); err != nil {
		t.Fatal(err)
	}
	files, err := os.ReadDir(filepath.Join(dir, "migrations"))
	if err != nil || len(files) != 1 {
		t.Fatalf("files = %v, %v", files, err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "migrations", files[0].Name()))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `migrations.Register("emptyapp"`) || !strings.Contains(string(data), "[]migrations.Operation{") {
		t.Fatalf("generated:\n%s", data)
	}
	if !strings.Contains(out.String(), "Created ") {
		t.Errorf("output = %q", out.String())
	}
}

func TestMakeMigrationsMerge(t *testing.T) {
	dir := t.TempDir()
	app := "example.com/mergeapp"
	if err := apps.Register(apps.Config{Name: app, Label: "mergeapp", Path: dir}); err != nil {
		t.Fatal(err)
	}
	Register("mergeapp", "0001_a", nil)
	Register("mergeapp", "0002_b", nil)
	if leaves := LeafMigrations("mergeapp"); len(leaves) != 2 {
		t.Fatalf("leaves = %v", leaves)
	}
	var out bytes.Buffer
	env := &cli.Env{Out: &out}
	if err := runMakeMigrations(context.Background(), env, []string{"--merge", "mergeapp"}); err != nil {
		t.Fatal(err)
	}
	files, err := os.ReadDir(filepath.Join(dir, "migrations"))
	if err != nil || len(files) != 1 {
		t.Fatalf("files = %v, %v", files, err)
	}
	data, _ := os.ReadFile(filepath.Join(dir, "migrations", files[0].Name()))
	for _, want := range []string{"Dependency{App: \"mergeapp\", Name: \"0001_a\"}",
		"Dependency{App: \"mergeapp\", Name: \"0002_b\"}"} {
		if !strings.Contains(string(data), want) {
			t.Errorf("merge migration missing %q:\n%s", want, data)
		}
	}
}

func TestMakeMigrationsSquashAndFlags(t *testing.T) {
	dir := t.TempDir()
	app := "example.com/squashapp"
	if err := apps.Register(apps.Config{Name: app, Label: "squashapp", Path: dir}); err != nil {
		t.Fatal(err)
	}
	Register("squashapp", "0001_one", []Operation{AddIndex{
		Model: "M", Index: IndexDef{Name: "one", Fields: []string{"id"}},
	}})
	Register("squashapp", "0002_two", []Operation{RemoveIndex{Model: "M", Name: "one"}})
	var out bytes.Buffer
	env := &cli.Env{Out: &out}
	if err := runMakeMigrations(context.Background(), env, []string{"--squash", "squashapp"}); err != nil {
		t.Fatal(err)
	}
	files, err := os.ReadDir(filepath.Join(dir, "migrations"))
	if err != nil || len(files) != 1 {
		t.Fatalf("files = %v, %v", files, err)
	}
	data, _ := os.ReadFile(filepath.Join(dir, "migrations", files[0].Name()))
	if !strings.Contains(string(data), "AddIndex") || !strings.Contains(string(data), "RemoveIndex") {
		t.Fatalf("squashed migration:\n%s", data)
	}
	if _, err := parseMakeMigrations([]string{"--empty", "--merge"}); err == nil {
		t.Error("mutually exclusive flags accepted")
	}
}

func TestSquashReplacesAndApply(t *testing.T) {
	app := "example.com/replaceapp"
	Register(app, "0001_one", nil)
	RegisterReplacing(app, "0002_squashed", []string{app + ".0001_one"}, nil)
	foundOld, foundSquashed := false, false
	for _, migration := range ForApp(app) {
		if migration.Name == "0001_one" {
			foundOld = true
		}
		if migration.Name == "0002_squashed" {
			foundSquashed = true
		}
	}
	if foundOld || !foundSquashed {
		t.Fatalf("All() did not hide replaced migration: old=%v squashed=%v", foundOld, foundSquashed)
	}

	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "replace.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { connection.Close() })
	ctx := context.Background()
	if err := ensureRecorder(ctx, connection); err != nil {
		t.Fatal(err)
	}
	if err := record(ctx, connection, app, "0001_one"); err != nil {
		t.Fatal(err)
	}
	if _, err := Apply(ctx, connection, ForApp(app)); err != nil {
		t.Fatalf("apply squashed: %v", err)
	}
	applied, err := Applied(ctx, connection)
	if err != nil || !applied[app+".0002_squashed"] {
		t.Fatalf("squashed migration not recorded: %v, %v", applied, err)
	}
}

func TestMakeMigrationsRunPython(t *testing.T) {
	dir := t.TempDir()
	app := "example.com/runpythonapp"
	if err := apps.Register(apps.Config{Name: app, Label: "runpythonapp", Path: dir}); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	env := &cli.Env{Out: &out}
	if err := runMakeMigrations(context.Background(), env, []string{"--run-python", "runpythonapp"}); err != nil {
		t.Fatal(err)
	}
	files, err := os.ReadDir(filepath.Join(dir, "migrations"))
	if err != nil || len(files) != 1 {
		t.Fatalf("files = %v, %v", files, err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "migrations", files[0].Name()))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"migrations.RunPython{", "Forward: func(ctx context.Context) error", "TODO: implement"} {
		if !strings.Contains(string(data), want) {
			t.Errorf("generated RunPython missing %q:\n%s", want, data)
		}
	}
}
