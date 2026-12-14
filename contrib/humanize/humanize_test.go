package humanize

import (
	"strings"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v3/templates"
)

func TestHumanizeFilters(t *testing.T) {
	engine := templates.New()
	Register(engine)
	render := func(source string, data templates.D) string {
		t.Helper()
		var out strings.Builder
		if err := engine.RenderString(&out, "test.html", source, data); err != nil {
			t.Fatal(err)
		}
		return out.String()
	}
	cases := map[string]string{
		`{{ 1234567|intcomma }}`:  "1,234,567",
		`{{ 1000000|intword }}`:   "1.0 million",
		`{{ 42|ordinal }}`:        "42nd",
		`{{ 3|apnumber }}`:        "three",
		`{{ 12|apnumber }}`:       "12",
		`{{ 2|ordinal }}`:         "2nd",
		`{{ 11|ordinal }}`:        "11th",
		`{{ 123|ordinal }}`:       "123rd",
		`{{ stamp|naturaltime }}`: "2 hours",
		`{{ today|naturalday }}`:  "today",
	}
	for source, want := range cases {
		data := templates.D{
			"stamp": time.Now().Add(-2 * time.Hour),
			"today": time.Now(),
		}
		if got := render(source, data); got != want {
			t.Errorf("%s = %q, want %q", source, got, want)
		}
	}
}
