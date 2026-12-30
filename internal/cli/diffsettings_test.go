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

func TestDiffSettingsAndFindStatic(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "site.css"), []byte("a{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	settings := &conf.Settings{
		Debug: true, SecretKey: "very-secret-value", StaticFilesDirs: []string{root},
		Databases: map[string]conf.Database{"default": {Engine: "sqlite", Name: "app.db", Password: "hunter2"}},
	}
	var out, errOut bytes.Buffer
	env := &Env{Settings: settings, Out: &out, Err: &errOut}
	if code := Main(context.Background(), env, []string{"diffsettings"}); code != 0 {
		t.Fatalf("diffsettings: %s", errOut.String())
	}
	text := out.String()
	if !strings.Contains(text, "Debug = true") || strings.Contains(text, "very-secret-value") || strings.Contains(text, "hunter2") {
		t.Fatalf("output:\n%s", text)
	}
	out.Reset()
	if code := Main(context.Background(), env, []string{"findstatic", "site.css"}); code != 0 || !strings.Contains(out.String(), filepath.Join(root, "site.css")) {
		t.Fatalf("findstatic: %d %s %s", code, out.String(), errOut.String())
	}
	if code := Main(context.Background(), env, []string{"findstatic", "nope.css"}); code == 0 {
		t.Fatal("missing file reported as found")
	}
}
