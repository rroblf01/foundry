package templates

import (
	"strings"
	"testing"
	"time"
)

func TestDjangoFilterParity(t *testing.T) {
	engine := New()
	data := D{
		"l":     []int{1, 2, 3, 4},
		"d":     time.Date(2024, 3, 5, 14, 7, 0, 0, time.UTC),
		"name":  "<ana>",
		"n":     2,
		"one":   1,
		"nest":  []any{"A", []any{"B<"}},
		"links": "see www.example.com, or mail a@b.org. (http://x.io/a_(b))",
	}
	for source, want := range map[string]string{
		`{{ l|slice:"-2:"|join:"" }}`:        "34",
		`{{ l|slice:":-1"|join:"" }}`:        "123",
		`{{ l|slice:"1:3"|join:"" }}`:        "23",
		`{{ l|slice:"2"|join:"" }}`:          "12",
		`{{ "abc"|slice:"-1:" }}`:            "c",
		`{{ "Árbol_ñ, 2 -- más!"|slugify }}`: "arbol_n-2-mas",
		`{{ "abcdef"|truncatechars:4 }}`:     "abc…",
		`{{ 34.0|floatformat }}|{{ 34.26|floatformat }}|{{ 34.0|floatformat:-3 }}|{{ 34.2|floatformat:-3 }}|{{ 34|floatformat:2 }}`: "34|34.3|34|34.200|34.00",
		`{{ "a b/é?"|iriencode }}`:  "a%20b/%C3%A9?",
		`{{ nest|unordered_list }}`: "\t<li>A\n\t<ul>\n\t\t<li>B&lt;</li>\n\t</ul>\n\t</li>",
		`{{ links|urlize }}`:        `see <a href="http://www.example.com">www.example.com</a>, or mail <a href="mailto:a@b.org">a@b.org</a>. (<a href="http://x.io/a_(b)">http://x.io/a_(b)</a>)`,
		`{% blocktranslate %}Hi {{ name }}, 100% sure{% endblocktranslate %}`:                                  "Hi &lt;ana&gt;, 100% sure",
		`{% blocktrans with who=name|upper %}<b>{{ who }}</b>{% endblocktrans %}`:                              "<b>&lt;ANA&gt;</b>",
		`{% blocktranslate count c=n %}{{ c }} file{% plural %}{{ c }} files{% endblocktranslate %}`:           "2 files",
		`{% blocktranslate count c=one %}{{ c }} file{% plural %}{{ c }} files{% endblocktranslate %}`:         "1 file",
		"{% blocktranslate trimmed asvar t %}\n  a\n  b\n{% endblocktranslate %}[{{ t }}]":                     "[a b]",
		`{% for x in l %}{% blocktranslate %}{{ x }}{% endblocktranslate %}{{ forloop.counter }};{% endfor %}`: "11;22;33;44;",
	} {
		var out strings.Builder
		if err := engine.RenderString(&out, "parity.html", source, data); err != nil {
			t.Errorf("%s: %v", source, err)
			continue
		}
		if out.String() != want {
			t.Errorf("%s = %q, want %q", source, out.String(), want)
		}
	}
	var out strings.Builder
	if err := engine.RenderString(&out, "time.html", `{{ d }}|{{ d|date:"SHORT_DATE_FORMAT" }}`, data); err != nil {
		t.Fatal(err)
	}
	if got := out.String(); strings.Contains(got, "UTC") || !strings.HasSuffix(got, "|03/05/2024") {
		t.Errorf("time = %q", got)
	}
}
