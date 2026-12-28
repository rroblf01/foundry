package staticfiles

import (
	"compress/gzip"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3/apps"
	"github.com/rroblf01/foundry/v3/conf"
)

func writeFile(t *testing.T, root, name, content string) string {
	t.Helper()
	full := filepath.Join(root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return full
}

func readFile(t *testing.T, root, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(name)))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestFinders(t *testing.T) {
	project := t.TempDir()
	app := t.TempDir()
	writeFile(t, project, "css/site.css", "project")
	writeFile(t, app, "static/js/app.js", "app")
	writeFile(t, app, "static/css/site.css", "app")

	files := FileSystemFinder{Dirs: []string{project}}
	if source, ok := files.Find("css/site.css"); !ok || !strings.HasSuffix(source, "site.css") {
		t.Fatalf("Find = %q, %v", source, ok)
	}
	if _, ok := files.Find("../escape"); ok {
		t.Error("traversal accepted")
	}
	list, err := files.List()
	if err != nil || len(list) != 1 || list[0] != "css/site.css" {
		t.Fatalf("List = %v, %v", list, err)
	}

	appFinder := AppDirectoriesFinder{Apps: []apps.Config{{Name: "example.com/app", Path: app}}}
	if source, ok := appFinder.Find("js/app.js"); !ok || !strings.HasSuffix(source, "app.js") {
		t.Fatalf("app Find = %q, %v", source, ok)
	}
	list, err = appFinder.List()
	if err != nil || len(list) != 2 {
		t.Fatalf("app List = %v, %v", list, err)
	}
}

func TestCollectCopiesAndFirstFinderWins(t *testing.T) {
	project := t.TempDir()
	app := t.TempDir()
	writeFile(t, project, "css/site.css", "project")
	writeFile(t, app, "static/css/site.css", "app")
	writeFile(t, app, "static/js/app.js", "app-js")
	root := filepath.Join(t.TempDir(), "collected")
	settings := &conf.Settings{StaticRoot: root}
	finders := []Finder{
		FileSystemFinder{Dirs: []string{project}},
		AppDirectoriesFinder{Apps: []apps.Config{{Name: "example.com/app", Path: app}}},
	}
	result, err := Collect(context.Background(), settings, Options{Finders: finders})
	if err != nil {
		t.Fatal(err)
	}
	if result.Copied != 2 || result.Skipped != 1 {
		t.Fatalf("result = %+v", result)
	}
	if got := readFile(t, root, "css/site.css"); got != "project" {
		t.Fatalf("collision winner = %q", got)
	}
	if got := readFile(t, root, "js/app.js"); got != "app-js" {
		t.Fatalf("app file = %q", got)
	}
	if len(result.Messages) == 0 || !strings.Contains(result.Messages[0], "another file") {
		t.Fatalf("messages = %v", result.Messages)
	}

	// A second run overwrites the same destinations without duplicating.
	second, err := Collect(context.Background(), settings, Options{Finders: finders})
	if err != nil || second.Copied != 2 {
		t.Fatalf("second collect = %+v, %v", second, err)
	}
}

func TestCollectClearDryRunIgnore(t *testing.T) {
	source := t.TempDir()
	writeFile(t, source, "app.css", "css")
	writeFile(t, source, "app.css.map", "map")
	root := t.TempDir()
	writeFile(t, root, "stale.txt", "stale")
	settings := &conf.Settings{StaticRoot: root}
	finders := []Finder{FileSystemFinder{Dirs: []string{source}}}

	dry, err := Collect(context.Background(), settings, Options{DryRun: true, Clear: true, Finders: finders})
	if err != nil || dry.Copied != 2 {
		t.Fatalf("dry run = %+v, %v", dry, err)
	}
	if got := readFile(t, root, "stale.txt"); got != "stale" {
		t.Fatal("dry run modified the root")
	}

	result, err := Collect(context.Background(), settings, Options{Clear: true, Ignore: []string{"*.map"}, Finders: finders})
	if err != nil {
		t.Fatal(err)
	}
	if result.Copied != 1 || !result.Removed {
		t.Fatalf("clear result = %+v", result)
	}
	if _, err := os.Stat(filepath.Join(root, "stale.txt")); !os.IsNotExist(err) {
		t.Error("clear did not remove stale files")
	}
	if _, err := os.Stat(filepath.Join(root, "app.css.map")); !os.IsNotExist(err) {
		t.Error("ignore did not skip the map file")
	}
	if got := readFile(t, root, "app.css"); got != "css" {
		t.Fatalf("copied = %q", got)
	}
}

func TestCollectErrors(t *testing.T) {
	if _, err := Collect(context.Background(), nil, Options{}); err == nil {
		t.Error("nil settings accepted")
	}
	if _, err := Collect(context.Background(), &conf.Settings{}, Options{}); err == nil {
		t.Error("empty StaticRoot accepted")
	}
	for _, name := range []string{"", ".", "..", "../a", "/../a", "a/../../b"} {
		if _, err := cleanRelative(name); err == nil {
			t.Errorf("cleanRelative(%q) accepted", name)
		}
	}
}

func TestFindAndListDefaults(t *testing.T) {
	project := t.TempDir()
	writeFile(t, project, "one.txt", "1")
	writeFile(t, project, "two.txt", "2")
	settings := &conf.Settings{StaticFilesDirs: []string{project}}
	source, ok := Find(settings, "one.txt")
	if !ok || !strings.HasSuffix(source, "one.txt") {
		t.Fatalf("Find = %q, %v", source, ok)
	}
	list, err := List(settings)
	if err != nil || len(list) < 2 {
		t.Fatalf("List = %v, %v", list, err)
	}
}

func TestCollectPrecompressAndHashedVariants(t *testing.T) {
	source := t.TempDir()
	root := t.TempDir()
	writeFile(t, source, "css/app.css", strings.Repeat("body { color: red; } ", 80))
	writeFile(t, source, "img/logo.png", "not-really-an-image")
	settings := &conf.Settings{StaticRoot: root}
	result, err := Collect(context.Background(), settings, Options{
		Finders:     []Finder{FileSystemFinder{Dirs: []string{source}}},
		Hashed:      true,
		Precompress: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Precompressed != 2 {
		t.Fatalf("precompressed = %d, result=%+v", result.Precompressed, result)
	}
	gz, err := os.Open(filepath.Join(root, "css", "app.css.gz"))
	if err != nil {
		t.Fatalf("asset .gz missing: %v", err)
	}
	reader, err := gzip.NewReader(gz)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := io.ReadAll(reader)
	_ = reader.Close()
	_ = gz.Close()
	if err != nil || string(decoded) != strings.Repeat("body { color: red; } ", 80) {
		t.Fatalf("decoded .gz len=%d err=%v", len(decoded), err)
	}
	hashed := result.Manifest["css/app.css"]
	if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(hashed+".gz"))); err != nil {
		t.Fatalf("hashed .gz missing: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "img", "logo.png.gz")); !os.IsNotExist(err) {
		t.Fatalf("incompressible image was precompressed: %v", err)
	}
}
