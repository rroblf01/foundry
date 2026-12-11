package templates

import (
	"strings"
	"testing"
)

func TestTransTagAndFilter(t *testing.T) {
	engine := New()
	engine.Translate = func(msgid string) string {
		switch msgid {
		case "Hello":
			return "Hola"
		case "World":
			return "Mundo"
		case "<b>Safe</b>":
			return "<b>Seguro</b>"
		}
		return msgid
	}
	var output strings.Builder
	if err := engine.RenderString(&output, "trans", `{% trans "Hello" %} {{ "World"|trans }} {{ "Missing"|translate }}`, nil); err != nil {
		t.Fatal(err)
	}
	if got := output.String(); got != "Hola Mundo Missing" {
		t.Fatalf("translated = %q", got)
	}

	output.Reset()
	if err := engine.RenderString(&output, "escape", `{% trans "<b>Safe</b>" %}`, nil); err != nil {
		t.Fatal(err)
	}
	if got := output.String(); got != "&lt;b&gt;Seguro&lt;/b&gt;" {
		t.Fatalf("autoescape = %q", got)
	}
}
