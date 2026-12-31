//go:build !production

package foundry

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/rroblf01/foundry/v3/conf"
	"github.com/rroblf01/foundry/v3/internal/cli"
)

func TestStartAppProjectCommand(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/site\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	var out bytes.Buffer
	env := &cli.Env{Settings: &conf.Settings{}, Out: &out, Err: &out}
	if code := cli.Main(context.Background(), env, []string{"startapp", "shop"}); code != 0 {
		t.Fatalf("startapp: %s", out.String())
	}
	if _, err := os.Stat(filepath.Join(dir, "shop", "models.go")); err != nil {
		t.Fatal(err)
	}
}
