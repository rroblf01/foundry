package cli

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3/conf"
)

func TestCollectStaticCommand(t *testing.T) {
	source := t.TempDir()
	if err := os.WriteFile(filepath.Join(source, "app.css"), []byte("body{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(t.TempDir(), "static")
	settings := &conf.Settings{StaticRoot: root, StaticFilesDirs: []string{source}}
	var out, errOut bytes.Buffer
	env := &Env{Settings: settings, Out: &out, Err: &errOut}

	if code := Main(context.Background(), env, []string{"collectstatic"}); code != 0 {
		t.Fatalf("exit = %d: %s", code, errOut.String())
	}
	if data, err := os.ReadFile(filepath.Join(root, "app.css")); err != nil || string(data) != "body{}" {
		t.Fatalf("collected = %q, %v", data, err)
	}
	if !strings.Contains(out.String(), "1 static file(s) copied") {
		t.Errorf("output = %q", out.String())
	}

	out.Reset()
	if code := Main(context.Background(), env, []string{"collectstatic", "--hashed"}); code != 0 {
		t.Fatalf("hashed exit = %d: %s", code, errOut.String())
	}
	if _, err := os.Stat(filepath.Join(root, "staticfiles.json")); err != nil {
		t.Fatalf("manifest missing: %v", err)
	}
	if !strings.Contains(out.String(), "manifest entr") {
		t.Errorf("hashed output = %q", out.String())
	}

	// Dry run reports but does not create the requested file.
	if err := os.Remove(filepath.Join(root, "app.css")); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if code := Main(context.Background(), env, []string{"collectstatic", "--dry-run"}); code != 0 {
		t.Fatalf("dry run exit = %d", code)
	}
	if _, err := os.Stat(filepath.Join(root, "app.css")); !os.IsNotExist(err) {
		t.Error("dry run created a file")
	}

	// Clear removes stale files.
	if err := os.WriteFile(filepath.Join(root, "stale.txt"), []byte("stale"), 0o644); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if code := Main(context.Background(), env, []string{"collectstatic", "--clear", "--verbosity=2"}); code != 0 {
		t.Fatalf("clear exit = %d: %s", code, errOut.String())
	}
	if _, err := os.Stat(filepath.Join(root, "stale.txt")); !os.IsNotExist(err) {
		t.Error("--clear did not remove stale files")
	}
	if !strings.Contains(out.String(), "Copying app.css") || !strings.Contains(out.String(), "Cleared static root") {
		t.Errorf("verbose output = %q", out.String())
	}

	if code := Main(context.Background(), env, []string{"collectstatic", "--bogus"}); code != 1 {
		t.Fatalf("unknown flag exit = %d", code)
	}
}
