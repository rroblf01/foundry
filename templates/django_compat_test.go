package templates

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v3/cache"
)

func TestDjangoCompatibility(t *testing.T) {
	engine := New()
	engine.URLResolver = func(string, ...any) (string, error) { return "", errors.New("no route") }
	engine.FragmentCache = cache.NewLocMemCache("compat")
	engine.RegisterTag("recent", func(args []any, _ D) (any, error) {
		limit := 3
		if n := len(args); n > 0 {
			if kwargs, ok := args[n-1].(Kwargs); ok {
				n, _ := number(kwargs["limit"])
				limit = int(n)
			}
		}
		return make([]int, limit), nil
	})
	data := D{"items": []int{1, 2, 3}, "a": []int{1}, "when": time.Time{}}
	for source, want := range map[string]string{
		`{% for i in items %}{% cache i 60 %}{{ forloop.counter }}{% endcache %}{% endfor %}`: "123",
		`{% for i in items %}{% cycle "a" "b" as c %}{{ c }}{% endfor %}`:                     "aabbaa",
		`{% cycle "a" "b" as c %}{% cycle c %}{% cycle c %}`:                                  "aba",
		`{% cycle "a" "b" as c silent %}{{ c }}{% cycle c %}{{ c }}`:                          "ab",
		`{{ 1234567.891|floatformat:"2g" }}`:                                                  "1,234,567.89",
		`{{ 34.23234|floatformat:"2u" }}`:                                                     "34.23",
		`{{ "7"|add:"2" }} {{ "a"|add:"b" }} {{ 4|add:3 }}`:                                   "9 ab 7",
		`{{ a|add:a|length }}`:                                                                "2",
		`{{ nothing|yesno:"y,n" }} {{ nothing|yesno:"y,n,m" }}`:                               "n m",
		`{{ 7.0|stringformat:"03d" }}`:                                                        "007",
		`{{ "a b/c&d"|urlencode }}|{{ "a/b"|urlencode:"" }}`:                                  "a%20b/c%26d|a%2Fb",
		`{{ "abc"|first }}{{ "abc"|last }}{{ "k"|random }}`:                                   "ack",
		`{{ a|pluralize }}|{{ items|pluralize }}`:                                             "|s",
		`[{{ when }}{{ when|date:"Y" }}{{ when|time:"H" }}]`:                                  "[]",
		`[{% url "missing" as u %}{{ u }}]`:                                                   "[]",
		`{% get_media_prefix %}`:                                                              "/media/",
		`{% recent limit=2 as xs %}{{ xs|length }}`:                                           "2",
		`{% recent as xs %}{{ xs|length }}`:                                                   "3",
		`{% partialdef row %}r{% endpartialdef %}[{% partial row %}]`:                         "[r]",
		`{% partialdef row inline %}r{% endpartialdef %}{% for i in items %}{% partial row %}{{ forloop.counter }}{% endfor %}`: "rr1r2r3",
	} {
		var out strings.Builder
		if err := engine.RenderString(&out, "compat", source, data); err != nil {
			t.Errorf("%s: %v", source, err)
		} else if out.String() != want {
			t.Errorf("%s = %q, want %q", source, out.String(), want)
		}
	}
}

func TestPartialsAcrossTemplates(t *testing.T) {
	dir := t.TempDir()
	for name, source := range map[string]string{
		"base.html": `{% partialdef title %}base{% endpartialdef %}{% block body %}{% endblock %}|{% partial title %}`,
		"page.html": `{% extends "base.html" %}{% partialdef title %}page{% endpartialdef %}{% partialdef row %}{{ x }}{% endpartialdef %}{% block body %}{% partial row %}{% endblock %}`,
		"host.html": `{% include "page.html#row" %}`,
		"loop.html": `{% partialdef a inline %}{% partial a %}{% endpartialdef %}`,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(source), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	engine := New(dir)
	for name, want := range map[string]string{"page.html": "1|page", "base.html": "|base", "page.html#row": "1", "host.html": "1"} {
		var out strings.Builder
		if err := engine.Render(&out, name, D{"x": 1}); err != nil || out.String() != want {
			t.Errorf("%s = %q, %v; want %q", name, out.String(), err, want)
		}
	}
	var out strings.Builder
	if err := engine.Render(&out, "loop.html", nil); err == nil {
		t.Error("recursive partial did not fail")
	}
}
