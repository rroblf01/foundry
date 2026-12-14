package i18n

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/rroblf01/foundry/v3/conf"
	"github.com/rroblf01/foundry/v3/internal/cli"
)

const commandPO = `msgid "Hello"
msgstr "Hola"
`

func writeCatalog(t *testing.T, root, locale string) string {
	t.Helper()
	dir := filepath.Join(root, locale, "LC_MESSAGES")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "messages.po")
	if err := os.WriteFile(path, []byte(commandPO), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func runCompile(t *testing.T, root string, args ...string) string {
	t.Helper()
	command, ok := cli.Lookup("compilemessages")
	if !ok {
		t.Fatal("compilemessages is not registered")
	}
	var out bytes.Buffer
	env := &cli.Env{
		Settings: &conf.Settings{LocalePaths: []string{root}},
		Out:      &out,
		Err:      &out,
	}
	if err := command.Run(context.Background(), env, args); err != nil {
		t.Fatalf("compilemessages: %v", err)
	}
	return out.String()
}

func TestCompileMessages(t *testing.T) {
	root := t.TempDir()
	esPO := writeCatalog(t, root, "es")
	frPO := writeCatalog(t, root, "fr")

	output := runCompile(t, root, "--locale=es", "--verbosity=2")
	if output == "" {
		t.Error("no verbose output")
	}
	esMO := filepath.Join(filepath.Dir(esPO), "messages.mo")
	if _, err := os.Stat(esMO); err != nil {
		t.Fatalf("Spanish MO missing: %v", err)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(frPO), "messages.mo")); !os.IsNotExist(err) {
		t.Error("French catalog was compiled despite --locale=es")
	}
	catalog, err := LoadMOFile("es", esMO)
	if err != nil {
		t.Fatal(err)
	}
	if got := catalog.Gettext("Hello"); got != "Hola" {
		t.Fatalf("compiled translation = %q", got)
	}

	runCompile(t, root, "--exclude=fr", "--verbosity=0")
	if _, err := os.Stat(filepath.Join(filepath.Dir(frPO), "messages.mo")); !os.IsNotExist(err) {
		t.Error("excluded catalog was compiled")
	}
	runCompile(t, root, "--verbosity=0")
	if _, err := os.Stat(filepath.Join(filepath.Dir(frPO), "messages.mo")); err != nil {
		t.Errorf("French MO missing: %v", err)
	}
}

func TestCompileMessagesNoFiles(t *testing.T) {
	output := runCompile(t, t.TempDir(), "--verbosity=1")
	if output != "No .po files found.\n" {
		t.Fatalf("output = %q", output)
	}
	if err := func() error {
		command, _ := cli.Lookup("compilemessages")
		return command.Run(context.Background(), &cli.Env{
			Settings: &conf.Settings{LocalePaths: []string{t.TempDir()}},
			Out:      &bytes.Buffer{}, Err: &bytes.Buffer{},
		}, []string{"--bad-option"})
	}(); err == nil {
		t.Fatal("unknown option was accepted")
	}
}
