package templates

import (
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDjangoTagParity(t *testing.T) {
	engine := New()
	engine.URLResolver = func(_ string, args ...any) (string, error) {
		return fmt.Sprint(args[0].(map[string]any)["n"]), nil
	}
	data := D{
		"l":       []string{"<a>", "b"},
		"request": httptest.NewRequest("GET", "/?q=go&page=1", nil),
		"page":    2,
	}
	for source, want := range map[string]string{
		`{{ l|safeseq|join:"," }}`:           "<a>,b",
		`{{ l|escapeseq|join:"," }}`:         "&lt;a&gt;,b",
		`{{ l|join:"," }}`:                   "&lt;a&gt;,b",
		`{{ "<i>x</i>"|safe|linebreaksbr }}`: "<i>x</i>",
		`{% for x in "1234"|make_list %}{% cycle "a" "b" "c" %}{% if forloop.counter == 2 %}{% resetcycle %}{% endif %}{% endfor %}`: "abab",
		`{% for x in "123"|make_list %}{% if forloop.counter == 2 %}!{% endif %}.{% endfor %}`:                                       ".!..",
		`{% for x in "12"|make_list %}{% url "u" n=forloop.counter %}{% endfor %}`:                                                   "12",
		`{% querystring page=page %}`:    "?page=2&amp;q=go",
		`{% querystring q=None %}`:       "?page=1",
		`{% get_static_prefix %}app.css`: "/static/app.css",
	} {
		var out strings.Builder
		if err := engine.RenderString(&out, "tags.html", source, data); err != nil {
			t.Errorf("%s: %v", source, err)
		} else if out.String() != want {
			t.Errorf("%s = %q, want %q", source, out.String(), want)
		}
	}
}
