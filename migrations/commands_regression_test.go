package migrations

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v3/apps"
	"github.com/rroblf01/foundry/v3/internal/cli"
)

func TestMakeMigrationsRunPythonIncludesDependencies(t *testing.T) {
	dir := t.TempDir()
	suffix := time.Now().UnixNano()
	label := fmt.Sprintf("regrunpython%d", suffix)
	if err := apps.Register(apps.Config{Name: "example.com/" + label, Label: label, Path: dir}); err != nil {
		t.Fatal(err)
	}
	Register(label, "0001_initial", nil)
	var out bytes.Buffer
	if err := runMakeMigrations(context.Background(), &cli.Env{Out: &out}, []string{"--run-python", label}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "migrations", "0002_runpython.go"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), fmt.Sprintf(`Dependency{App: %q, Name: "0001_initial"}`, label)) {
		t.Fatalf("run-python migration missing dependency:\n%s", data)
	}
}

func TestOptimizeRunPythonSkipsSafely(t *testing.T) {
	dir := t.TempDir()
	suffix := time.Now().UnixNano()
	label := fmt.Sprintf("regoptrunpython%d", suffix)
	if err := apps.Register(apps.Config{Name: "example.com/" + label, Label: label, Path: dir}); err != nil {
		t.Fatal(err)
	}
	Register(label, "0001_data", []Operation{RunPython{Forward: Noop, Backward: Noop}})
	stub, err := GenerateRunPythonStub(label, "0001_data")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := WriteFile(dir, "0001_data.go", stub); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := runOptimizeMigration(context.Background(), &cli.Env{Out: &out}, []string{label, "0001_data"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "No automatic optimization") {
		t.Fatalf("optimize output = %q", out.String())
	}
}
