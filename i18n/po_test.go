package i18n

import (
	"bytes"
	"strings"
	"testing"
)

const richPO = `# catalog comment
msgid ""
msgstr ""
"Content-Type: text/plain; charset=UTF-8\n"
"Language: es\n"

# translator comment
#. extracted comment
#: templates/page.html:1
#, fuzzy, c-format
msgid "Fuzzy"
msgstr "Borrosa"

# normal comment
msgid "Hello"
msgstr "Hola"

#~ # obsolete comment
#~ msgid "Gone"
#~ msgstr "Ido"
`

func TestPORoundTripMetadata(t *testing.T) {
	catalog, err := LoadPO("es", strings.NewReader(richPO))
	if err != nil {
		t.Fatal(err)
	}
	fuzzy := catalog.Messages["Fuzzy"]
	if !fuzzy.Fuzzy || len(fuzzy.Flags) != 1 || fuzzy.Flags[0] != "c-format" {
		t.Fatalf("fuzzy = %+v", fuzzy)
	}
	if len(fuzzy.Comments) != 3 {
		t.Fatalf("comments = %v", fuzzy.Comments)
	}
	if got := catalog.Gettext("Fuzzy"); got != "Fuzzy" {
		t.Errorf("fuzzy translation was used: %q", got)
	}
	if got := catalog.Gettext("Hello"); got != "Hola" {
		t.Errorf("Hello = %q", got)
	}
	gone, ok := catalog.Obsolete["Gone"]
	if !ok || len(gone.Strings) == 0 || gone.Strings[0] != "Ido" {
		t.Fatalf("obsolete = %+v", gone)
	}
	if !strings.Contains(catalog.Header, "Language: es") || len(catalog.HeaderComments) != 1 {
		t.Fatalf("header = %q comments=%v", catalog.Header, catalog.HeaderComments)
	}

	var buffer bytes.Buffer
	if err := catalog.WritePO(&buffer); err != nil {
		t.Fatal(err)
	}
	text := buffer.String()
	for _, want := range []string{"# catalog comment", "# translator comment", "#, fuzzy, c-format", "#~ msgid \"Gone\"", "#~ msgstr \"Ido\"", "msgid \"Hello\""} {
		if !strings.Contains(text, want) {
			t.Errorf("written PO is missing %q:\n%s", want, text)
		}
	}
	reloaded, err := LoadPO("es", strings.NewReader(text))
	if err != nil {
		t.Fatal(err)
	}
	if !reloaded.Messages["Fuzzy"].Fuzzy || reloaded.Messages["Hello"].Strings[0] != "Hola" {
		t.Fatalf("reloaded = %+v", reloaded.Messages)
	}
	if reloaded.Obsolete["Gone"].Strings[0] != "Ido" {
		t.Fatalf("reloaded obsolete = %+v", reloaded.Obsolete)
	}
	if reloaded.Header != catalog.Header {
		t.Fatalf("header round trip = %q vs %q", reloaded.Header, catalog.Header)
	}
}
