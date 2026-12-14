package foundry_test

import (
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// modulePath is the import path of this module. Any import that neither starts
// with this prefix nor belongs to the standard library violates Foundry's
// zero-dependency rule.
const modulePath = "github.com/rroblf01/foundry/v3"

func TestNoExternalDependencies(t *testing.T) {
	root, err := filepath.Abs(".")
	if err != nil {
		t.Fatal(err)
	}

	var offenders []string
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			switch d.Name() {
			case ".git", "testdata", "vendor", "node_modules":
				if path != root {
					return fs.SkipDir
				}
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") {
			return nil
		}
		imports, parseErr := parseImports(path)
		if parseErr != nil {
			return parseErr
		}
		rel, relErr := filepath.Rel(root, path)
		if relErr != nil {
			rel = path
		}
		for _, imp := range imports {
			if strings.HasPrefix(imp, modulePath) || isStandardLibrary(imp) {
				continue
			}
			offenders = append(offenders, rel+": "+imp)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(offenders) > 0 {
		t.Fatalf("Foundry must not depend on external packages, found:\n\t%s",
			strings.Join(offenders, "\n\t"))
	}
}

func TestGoModHasNoRequires(t *testing.T) {
	data, err := os.ReadFile("go.mod")
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "require ") || line == "require (" {
			t.Fatalf("go.mod must not declare dependencies, found %q", line)
		}
		if strings.HasPrefix(line, "replace ") || line == "replace (" {
			t.Fatalf("go.mod must not contain replace directives, found %q", line)
		}
	}
}

// parseImports returns the import paths of a Go source file.
func parseImports(path string) ([]string, error) {
	file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
	if err != nil {
		return nil, err
	}
	imports := make([]string, 0, len(file.Imports))
	for _, imp := range file.Imports {
		imports = append(imports, strings.Trim(imp.Path.Value, `"`))
	}
	return imports, nil
}

// isStandardLibrary reports whether an import path belongs to the Go standard
// library. Standard library paths never contain a dot in their first element;
// every external module path does (github.com, golang.org, gopkg.in, ...).
func isStandardLibrary(path string) bool {
	first, _, _ := strings.Cut(path, "/")
	return !strings.Contains(first, ".")
}
