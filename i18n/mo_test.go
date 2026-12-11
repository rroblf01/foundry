package i18n

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func sampleCatalog() *Catalog {
	catalog := NewCatalog("es")
	catalog.Messages["Hello"] = Translation{ID: "Hello", Strings: []string{"Hola"}}
	catalog.Messages["One item"] = Translation{
		ID: "One item", Plural: "Many items",
		Strings: []string{"Un elemento", "Muchos elementos"},
	}
	catalog.Messages["button\x04Open"] = Translation{
		Context: "button", ID: "Open", Strings: []string{"Abrir"},
	}
	return catalog
}

func TestMORoundTrip(t *testing.T) {
	catalog := sampleCatalog()
	var buffer bytes.Buffer
	if err := catalog.WriteMO(&buffer); err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadMO("es", bytes.NewReader(buffer.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	if got := loaded.Gettext("Hello"); got != "Hola" {
		t.Errorf("Hello = %q", got)
	}
	if got := loaded.NGettext("One item", "Many items", 2); got != "Muchos elementos" {
		t.Errorf("plural = %q", got)
	}
	if got := loaded.GettextContext("button", "Open"); got != "Abrir" {
		t.Errorf("context = %q", got)
	}

	path := filepath.Join(t.TempDir(), "messages.mo")
	if err := catalog.WriteMOFile(path); err != nil {
		t.Fatal(err)
	}
	fileCatalog, err := LoadMOFile("es", path)
	if err != nil {
		t.Fatal(err)
	}
	if got := fileCatalog.Gettext("Hello"); got != "Hola" {
		t.Errorf("file Hello = %q", got)
	}
}

func TestMOInteroperabilityWithGettext(t *testing.T) {
	if _, err := exec.LookPath("msgfmt"); err != nil {
		t.Skip("msgfmt is not available")
	}
	dir := t.TempDir()
	poPath := filepath.Join(dir, "messages.po")
	po := `msgid ""
msgstr "Content-Type: text/plain; charset=UTF-8\n"

msgid "Hello"
msgstr "Hola"

msgid "One item"
msgid_plural "Many items"
msgstr[0] "Un elemento"
msgstr[1] "Muchos elementos"

msgctxt "button"
msgid "Open"
msgstr "Abrir"
`
	if err := os.WriteFile(poPath, []byte(po), 0o600); err != nil {
		t.Fatal(err)
	}
	moPath := filepath.Join(dir, "messages.mo")
	if output, err := exec.Command("msgfmt", "-o", moPath, poPath).CombinedOutput(); err != nil {
		t.Fatalf("msgfmt: %v\n%s", err, output)
	}
	catalog, err := LoadMOFile("es", moPath)
	if err != nil {
		t.Fatal(err)
	}
	if catalog.Gettext("Hello") != "Hola" || catalog.NGettext("One item", "Many items", 2) != "Muchos elementos" {
		t.Fatalf("msgfmt catalog = %+v", catalog.Messages)
	}

	ourPath := filepath.Join(dir, "ours.mo")
	if err := sampleCatalog().WriteMOFile(ourPath); err != nil {
		t.Fatal(err)
	}
	if _, err := exec.LookPath("msgunfmt"); err == nil {
		output, err := exec.Command("msgunfmt", ourPath).CombinedOutput()
		if err != nil {
			t.Fatalf("msgunfmt: %v\n%s", err, output)
		}
		text := string(output)
		for _, want := range []string{"Hola", "Muchos elementos", "Abrir"} {
			if !strings.Contains(text, want) {
				t.Errorf("msgunfmt output is missing %q:\n%s", want, text)
			}
		}
	}
}
