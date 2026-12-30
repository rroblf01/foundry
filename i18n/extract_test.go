package i18n

import (
	"os"
	"path/filepath"
	"testing"
)

func TestExtractDjangoTemplateMessages(t *testing.T) {
	path := filepath.Join(t.TempDir(), "page.html")
	source := "{% blocktranslate trimmed %}\n  100% {{ user.name }}\n{% endblocktranslate %}{{ _(\"Bye\") }} a_(\"no\") _(\"text\")"
	if err := os.WriteFile(path, []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
	messages := map[string]Translation{}
	if err := extractTemplateFile(path, messages); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"100%% %(user.name)s", "Bye"} {
		if _, ok := messages[id]; !ok {
			t.Errorf("missing %q in %v", id, messages)
		}
	}
	if len(messages) != 2 {
		t.Errorf("messages = %v", messages)
	}
}
