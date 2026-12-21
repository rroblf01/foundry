package migrations

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3/apps"
	"github.com/rroblf01/foundry/v3/db/sqlite"
	"github.com/rroblf01/foundry/v3/internal/cli"
	"github.com/rroblf01/foundry/v3/orm"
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
	Register("squashapp", "0002_two", []Operation{AddIndex{
		Model: "M", Index: IndexDef{Name: "two", Fields: []string{"id"}},
	}})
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
	if strings.Count(string(data), "AddIndex") != 2 {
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

func TestMakeMigrationsCheck(t *testing.T) {
	dir := t.TempDir()
	app := "example.com/checkapp"
	if err := apps.Register(apps.Config{Name: app, Label: "checkapp", Path: dir}); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	env := &cli.Env{Out: &out}
	if err := runMakeMigrations(context.Background(), env, []string{"--check", "checkapp"}); err != nil {
		t.Fatalf("no-change check: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "migrations")); !os.IsNotExist(err) {
		t.Fatalf("migrations directory should not be created on a clean check: %v", err)
	}
	if err := runMakeMigrations(context.Background(), env, []string{"--check", "--empty", "checkapp"}); err == nil ||
		!strings.Contains(err.Error(), "pending") {
		t.Fatalf("pending check error = %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "migrations")); !os.IsNotExist(err) {
		t.Fatalf("--check must not write migrations: %v", err)
	}
}

func TestMigrateAndShowPlan(t *testing.T) {
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "plan.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	restore := orm.SetDatabase(connection)
	defer restore()

	app := "planapp"
	first := &Migration{App: app, Name: "0001_initial", Operations: []Operation{RunPython{Forward: func(context.Context) error { return nil }}}}
	second := &Migration{App: app, Name: "0002_second", Operations: []Operation{RunPython{Forward: func(context.Context) error { return nil }}}}
	Register(app, "0001_initial", first.Operations)
	Register(app, "0002_second", second.Operations)
	var out bytes.Buffer
	env := &cli.Env{Out: &out}
	if err := runMigrate(context.Background(), env, []string{"--plan"}); err != nil {
		t.Fatal(err)
	}
	var lines []string
	for _, line := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		if strings.HasPrefix(line, app+".") {
			lines = append(lines, line)
		}
	}
	if len(lines) != 2 || !strings.HasSuffix(lines[0], "0001_initial") || !strings.HasSuffix(lines[1], "0002_second") {
		t.Fatalf("plan output = %q", out.String())
	}

	if _, err := Apply(context.Background(), connection, []*Migration{first, second}); err != nil {
		t.Fatal(err)
	}

	out.Reset()
	if err := runShowMigrations(context.Background(), env, []string{"--plan", app}); err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, line := range strings.Split(out.String(), "\n") {
		if strings.HasPrefix(line, "[X] "+app+".") {
			count++
		}
	}
	if count != 2 {
		t.Fatalf("show plan output = %q", out.String())
	}
}

func TestMigrateRollbackCommand(t *testing.T) {
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "rollback.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	restore := orm.SetDatabase(connection)
	defer restore()
	app := "rollbackcli"
	migration := &Migration{
		App: app, Name: "0001_initial",
		Operations: []Operation{RunPython{Forward: Noop, Backward: Noop}},
	}
	Register(app, migration.Name, migration.Operations)
	if _, err := Apply(context.Background(), connection, []*Migration{migration}); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	env := &cli.Env{Out: &out}
	if err := runMigrate(context.Background(), env, []string{"--rollback", "1"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "Unapplied "+app+".0001_initial") {
		t.Fatalf("output = %q", out.String())
	}
	if applied, err := Applied(context.Background(), connection); err != nil || applied[app+".0001_initial"] {
		t.Fatalf("applied = %v, %v", applied, err)
	}
	if err := runMigrate(context.Background(), env, []string{"--rollback", "0"}); err == nil {
		t.Fatal("invalid rollback count accepted")
	}
}

func TestShowMigrationsGraphWithoutDatabase(t *testing.T) {
	Register("graphapp", "0001_a", nil)
	Register("graphapp", "0002_b", nil, Dependency{App: "graphapp", Name: "0001_a"})
	var out bytes.Buffer
	env := &cli.Env{Out: &out}
	if err := runShowMigrations(context.Background(), env, []string{"--graph", "graphapp"}); err != nil {
		t.Fatal(err)
	}
	text := out.String()
	if !strings.Contains(text, "0002_b <- graphapp.0001_a") {
		t.Fatalf("graph output:\n%s", text)
	}
	if !strings.Contains(text, "Leaves: graphapp.0002_b") {
		t.Fatalf("graph output:\n%s", text)
	}
}

func TestMakeMigrationsDependsOnExistingLeaves(t *testing.T) {
	dir := t.TempDir()
	app := "example.com/depapp"
	if err := apps.Register(apps.Config{Name: app, Label: "depapp", Path: dir}); err != nil {
		t.Fatal(err)
	}
	Register("depapp", "0001_initial", nil)
	var out bytes.Buffer
	env := &cli.Env{Out: &out}
	if err := runMakeMigrations(context.Background(), env, []string{"--empty", "depapp"}); err != nil {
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
	if !strings.Contains(string(data), `Dependency{App: "depapp", Name: "0001_initial"}`) {
		t.Fatalf("generated migration has no dependency on prior leaf:\n%s", data)
	}
}
