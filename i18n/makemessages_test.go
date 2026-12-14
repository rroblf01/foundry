package i18n

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3/conf"
	"github.com/rroblf01/foundry/v3/internal/cli"
)

func writeMakeSource(t *testing.T, root string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(root, "templates"), 0o755); err != nil {
		t.Fatal(err)
	}
	template := `{% trans "Hello" %}
{% trans "Open" context "button" %}
{% blocktrans count n=items %}One item{% plural %}Many items{% endblocktrans %}
{% blocktrans %}Hello {{ name }}{% endblocktrans %}
`
	if err := os.WriteFile(filepath.Join(root, "templates", "page.html"), []byte(template), 0o600); err != nil {
		t.Fatal(err)
	}
	source := `package sample

import "context"

func messages(ctx context.Context) {
	_ = i18n.Gettext(ctx, "Go message")
	_ = i18n.GettextContext(ctx, "menu", "Close")
	_ = i18n.NGettext(ctx, "One go", "Many go", 1)
}
`
	if err := os.WriteFile(filepath.Join(root, "messages.go"), []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "ignored"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "ignored", "skip.html"), []byte(`{% trans "Ignored" %}`), 0o600); err != nil {
		t.Fatal(err)
	}
}

func writeExistingPO(t *testing.T, root string) {
	t.Helper()
	dir := filepath.Join(root, "es", "LC_MESSAGES")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	po := `# keep this comment
msgid "Hello"
msgstr "Hola"

msgid "Old"
msgstr "Viejo"

#, fuzzy
msgid "Fuzzy old"
msgstr "Antigua"
`
	if err := os.WriteFile(filepath.Join(dir, "messages.po"), []byte(po), 0o600); err != nil {
		t.Fatal(err)
	}
}

func runMake(t *testing.T, localeRoot, sourceRoot string, args ...string) string {
	t.Helper()
	command, ok := cli.Lookup("makemessages")
	if !ok {
		t.Fatal("makemessages is not registered")
	}
	var out bytes.Buffer
	env := &cli.Env{
		Settings: &conf.Settings{LocalePaths: []string{localeRoot}},
		Out:      &out,
		Err:      &out,
	}
	args = append([]string{"--path=" + sourceRoot}, args...)
	if err := command.Run(context.Background(), env, args); err != nil {
		t.Fatalf("makemessages: %v\n%s", err, out.String())
	}
	return out.String()
}

func TestMakeMessagesExtractsAndMerges(t *testing.T) {
	localeRoot := filepath.Join(t.TempDir(), "locale")
	sourceRoot := t.TempDir()
	writeMakeSource(t, sourceRoot)
	writeExistingPO(t, localeRoot)

	output := runMake(t, localeRoot, sourceRoot, "--locale=es", "--ignore=ignored", "--verbosity=2")
	if !strings.Contains(output, "processing locale es") {
		t.Fatalf("output = %q", output)
	}
	path := filepath.Join(localeRoot, "es", "LC_MESSAGES", "messages.po")
	catalog, err := LoadPOFile("es", path)
	if err != nil {
		t.Fatal(err)
	}
	if got := catalog.Gettext("Hello"); got != "Hola" {
		t.Errorf("existing translation = %q", got)
	}
	if got := catalog.Gettext("Old"); got != "Old" {
		t.Errorf("stale translation stayed active: %q", got)
	}
	if old, ok := catalog.Obsolete["Old"]; !ok || old.Strings[0] != "Viejo" {
		t.Errorf("stale translation was not preserved as obsolete: %+v", old)
	}
	if fuzzy, ok := catalog.Obsolete["Fuzzy old"]; !ok || !fuzzy.Fuzzy {
		t.Errorf("fuzzy obsolete entry was lost: %+v", fuzzy)
	}
	if comments := catalog.Messages["Hello"].Comments; len(comments) == 0 || !strings.Contains(comments[0], "keep this comment") {
		t.Errorf("comments were lost: %v", comments)
	}
	if got := catalog.GettextContext("button", "Open"); got != "Open" {
		t.Errorf("context entry = %q", got)
	}
	if got := catalog.Gettext("Go message"); got != "Go message" {
		t.Errorf("Go entry = %q", got)
	}
	if got := catalog.GettextContext("menu", "Close"); got != "Close" {
		t.Errorf("Go context entry = %q", got)
	}
	plural := catalog.Messages["One item"]
	if plural.Plural != "Many items" || len(plural.Strings) != 2 {
		t.Fatalf("plural entry = %+v", plural)
	}
	if got := catalog.Gettext("Hello %(name)s"); got != "Hello %(name)s" {
		t.Errorf("blocktrans interpolation = %q", got)
	}
	if got := catalog.Gettext("Ignored"); got != "Ignored" {
		t.Error("ignored directory was extracted")
	}
	all, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(all), `msgid "Hello %(name)s"`) {
		t.Fatalf("PO file lacks interpolation entry:\n%s", all)
	}
	if !strings.Contains(string(all), "#~ msgid \"Old\"") || !strings.Contains(string(all), "#~ #, fuzzy") {
		t.Fatalf("obsolete/fuzzy entries were not written:\n%s", all)
	}
}

func TestMakeMessagesDiscoversLocalesAndCompiles(t *testing.T) {
	localeRoot := filepath.Join(t.TempDir(), "locale")
	sourceRoot := t.TempDir()
	writeMakeSource(t, sourceRoot)
	writeExistingPO(t, localeRoot)

	runMake(t, localeRoot, sourceRoot, "--verbosity=0")
	path := filepath.Join(localeRoot, "es", "LC_MESSAGES", "messages.po")
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
	runCompile(t, localeRoot, "--verbosity=0")
	catalog, err := LoadMOFile("es", filepath.Join(localeRoot, "es", "LC_MESSAGES", "messages.mo"))
	if err != nil {
		t.Fatal(err)
	}
	if got := catalog.Gettext("Hello"); got != "Hola" {
		t.Fatalf("compiled = %q", got)
	}
}

func TestMakeMessagesRequiresLocale(t *testing.T) {
	command, _ := cli.Lookup("makemessages")
	env := &cli.Env{
		Settings: &conf.Settings{LocalePaths: []string{t.TempDir()}},
		Out:      &bytes.Buffer{}, Err: &bytes.Buffer{},
	}
	err := command.Run(context.Background(), env, []string{"--path=" + t.TempDir(), "--verbosity=0"})
	if err == nil || !strings.Contains(err.Error(), "no locales found") {
		t.Fatalf("error = %v", err)
	}
}
