package i18n

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/rroblf01/foundry/v3/conf"
)

func writeAutoloadCatalogs(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	esDir := filepath.Join(root, "es", "LC_MESSAGES")
	frDir := filepath.Join(root, "fr", "LC_MESSAGES")
	for _, dir := range []string{esDir, frDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := sampleCatalog().WriteMOFile(filepath.Join(esDir, "messages.mo")); err != nil {
		t.Fatal(err)
	}
	// The PO with a different translation must be ignored in favour of the MO.
	if err := os.WriteFile(filepath.Join(esDir, "messages.po"), []byte(`msgid "Hello"
msgstr "Incorrecto"
`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(frDir, "messages.po"), []byte(`msgid "Hello"
msgstr "Bonjour"
`), 0o600); err != nil {
		t.Fatal(err)
	}
	return root
}

func TestLoadCatalogs(t *testing.T) {
	root := writeAutoloadCatalogs(t)
	bundle, err := LoadCatalogs([]string{root}, "en")
	if err != nil {
		t.Fatal(err)
	}
	if got := bundle.Translate("es", "Hello"); got != "Hola" {
		t.Errorf("es = %q", got)
	}
	if got := bundle.Translate("fr", "Hello"); got != "Bonjour" {
		t.Errorf("fr = %q", got)
	}
	if got := bundle.NTranslate("es", "One item", "Many items", 2); got != "Muchos elementos" {
		t.Errorf("plural = %q", got)
	}
}

func TestEnsureLoadedFromSettings(t *testing.T) {
	root := writeAutoloadCatalogs(t)
	i18nReset := func() {
		Reset()
		conf.Reset()
	}
	i18nReset()
	defer i18nReset()
	if err := conf.Configure(conf.Settings{
		SecretKey:     "0123456789abcdef0123456789abcdef",
		Debug:         true,
		LanguageCode:  "en",
		LocalePaths:   []string{root},
		Databases:     map[string]conf.Database{"default": {Engine: conf.EngineSQLite, Name: filepath.Join(t.TempDir(), "i18n.db")}},
		InstalledApps: nil,
	}); err != nil {
		t.Fatalf("configure: %v", err)
	}
	ctx := WithLocale(context.Background(), "es")
	if got := Gettext(ctx, "Hello"); got != "Hola" {
		t.Fatalf("lazy Gettext = %q", got)
	}
	if got := NGettext(ctx, "One item", "Many items", 2); got != "Muchos elementos" {
		t.Fatalf("lazy plural = %q", got)
	}
}
