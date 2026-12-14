package staticfiles

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3/conf"
	"github.com/rroblf01/foundry/v3/templates"
)

func TestCollectHashedManifest(t *testing.T) {
	source := t.TempDir()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(source, "css"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(source, "css", "app.css"), []byte("body{color:red}"), 0o644); err != nil {
		t.Fatal(err)
	}
	settings := &conf.Settings{StaticRoot: root}
	result, err := Collect(context.Background(), settings, Options{
		Finders: []Finder{FileSystemFinder{Dirs: []string{source}}},
		Hashed:  true,
	})
	if err != nil {
		t.Fatal(err)
	}
	hashed := result.Manifest["css/app.css"]
	if hashed == "" || !strings.Contains(hashed, ".css") || hashed == "css/app.css" {
		t.Fatalf("manifest = %+v", result.Manifest)
	}
	if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(hashed))); err != nil {
		t.Fatalf("hashed file missing: %v", err)
	}
	manifest, err := LoadManifest(filepath.Join(root, "staticfiles.json"))
	if err != nil {
		t.Fatal(err)
	}
	if manifest.URL("css/app.css") != hashed || manifest.URL("missing.css") != "missing.css" {
		t.Fatalf("manifest = %+v", manifest)
	}
	engine := templates.New()
	engine.StaticURL = "/static/"
	engine.StaticManifest = manifest
	var out strings.Builder
	if err := engine.RenderString(&out, "static.html", `{% static "css/app.css" %}`, nil); err != nil {
		t.Fatal(err)
	}
	if out.String() != "/static/"+hashed {
		t.Fatalf("static tag = %q", out.String())
	}
}
