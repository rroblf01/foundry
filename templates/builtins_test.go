package templates

import (
	"strings"
	"testing"
	"time"
)

type regroupItem struct {
	Category string
	Name     string
}

func TestNewBuiltinTags(t *testing.T) {
	engine := New()
	render := func(source string, data D) string {
		t.Helper()
		var out strings.Builder
		if err := engine.RenderString(&out, "builtin.html", source, data); err != nil {
			t.Fatal(err)
		}
		return out.String()
	}
	if got := render(`{% now "Y" %}`, nil); got != time.Now().Format("2006") {
		t.Fatalf("now = %q", got)
	}
	if got := render(`{% firstof missing empty "fallback" %}`, D{"empty": ""}); got != "fallback" {
		t.Fatalf("firstof = %q", got)
	}
	if got := render(`{% firstof "<b>" %}`, nil); got != "&lt;b&gt;" {
		t.Fatalf("firstof escape = %q", got)
	}
	if got := render(`{% for item in items %}{% cycle "odd" "even" %};{% endfor %}`, D{"items": []int{1, 2, 3}}); got != "odd;even;odd;" {
		t.Fatalf("cycle = %q", got)
	}
	if got := render(`{% for item in items %}{% cycle "a" "b" as row %}{{ row }}{% endfor %}`, D{"items": []int{1, 2, 3}}); got != "aabbaa" {
		t.Fatalf("cycle as = %q", got)
	}
	if got := render(`{% widthratio 3 4 100 %}`, nil); got != "75" {
		t.Fatalf("widthratio = %q", got)
	}
	if got := render(`{% templatetag openblock %}`, nil); got != "{%" {
		t.Fatalf("templatetag = %q", got)
	}
	if got := render(`{% for item in items %}{% ifchanged item %}{{ item }}{% endifchanged %}{% endfor %}`, D{"items": []string{"a", "a", "b", "b", "a"}}); got != "aba" {
		t.Fatalf("ifchanged = %q", got)
	}
	if got := render(`{% filter upper %}hello {{ name }}{% endfilter %}`, D{"name": "ada"}); got != "HELLO ADA" {
		t.Fatalf("filter block = %q", got)
	}
	if got := render(`{% lorem 3 w %}`, nil); !strings.Contains(got, "lorem ipsum dolor") {
		t.Fatalf("lorem = %q", got)
	}
	items := []regroupItem{{Category: "fruit", Name: "apple"}, {Category: "fruit", Name: "pear"}, {Category: "veg", Name: "leek"}}
	got := render(`{% regroup items by Category as groups %}{% for group in groups %}{{ group.Grouper }}:{% for item in group.List %}{{ item.Name }},{% endfor %};{% endfor %}`, D{"items": items})
	if got != "fruit:apple,pear,;veg:leek,;" {
		t.Fatalf("regroup = %q", got)
	}
	if got := render(`{% cycle "a" "b" silent %}{% cycle "a" "b" silent %}x`, nil); got != "x" {
		t.Fatalf("cycle silent = %q", got)
	}
}

func TestNewBuiltinFilters(t *testing.T) {
	engine := New()
	render := func(source string, data D) string {
		t.Helper()
		var out strings.Builder
		if err := engine.RenderString(&out, "builtin.html", source, data); err != nil {
			t.Fatal(err)
		}
		return out.String()
	}
	cases := []struct {
		source string
		data   D
		want   string
	}{
		{`{{ "a'b"|addslashes }}`, nil, `a\&#39;b`},
		{`{{ "x"|center:"5" }}`, nil, "  x  "},
		{`{{ 6|divisibleby:3 }}|{{ 4|divisibleby:3 }}`, nil, "True|False"},
		{`{{ "<b>"|escapejs }}`, nil, `\u003cb\u003e`},
		{`{{ 2048|filesizeformat }}`, nil, "2.0 KB"},
		{`{{ 1234|get_digit:2 }}`, nil, "3"},
		{`{{ value|linebreaks }}`, D{"value": "a\nb"}, "<p>a<br>b</p>"},
		{`{{ value|linenumbers }}`, D{"value": "a\nb"}, "1. a\n2. b"},
		{`{{ "x"|ljust:"3" }}|{{ "x"|rjust:"3" }}`, nil, "x  |  x"},
		{`{{ "abc"|make_list|join:"," }}`, nil, "a,b,c"},
		{`{{ "8005551234"|phone2numeric }}`, nil, "8005551234"},
		{`{{ "Hello, World!"|slugify }}`, nil, "hello-world"},
		{`{{ "abc"|slice:"1:3" }}`, nil, "bc"},
		{`{{ "<b>hi</b>"|striptags }}`, nil, "hi"},
		{`{{ "abcdef"|truncatechars_html:3 }}`, nil, "ab…"},
		{`{{ "hello world again"|wordwrap:5 }}`, nil, "hello\nworld\nagain"},
		{`{{ "see https://example.com now"|urlize }}`, nil, `see <a href="https://example.com">https://example.com</a> now`},
		{`{{ 65|stringformat:"03d" }}`, nil, "065"},
	}
	for _, test := range cases {
		got := render(test.source, test.data)
		if !strings.Contains(test.want, "\n") && !strings.Contains(test.want, "<a") && got != test.want {
			t.Errorf("%s = %q, want %q", test.source, got, test.want)
			continue
		}
		if !strings.Contains(test.want, "\n") && strings.Contains(test.want, "<a") && got != test.want {
			t.Errorf("%s = %q, want %q", test.source, got, test.want)
		}
		if strings.Contains(test.want, "\n") && got != test.want {
			t.Errorf("%s = %q, want %q", test.source, got, test.want)
		}
	}
	items := []map[string]any{{"Name": "pear"}, {"Name": "apple"}, {"Name": "leek"}}
	if got := render(`{{ items|dictsort:"Name"|join:"," }}`, D{"items": items}); !strings.Contains(got, "apple") {
		t.Fatalf("dictsort = %q", got)
	}
	script := render(`{{ value|json_script:"data" }}`, D{"value": map[string]any{"x": "<tag>"}})
	if !strings.Contains(script, `<script id="data" type="application/json">`) || !strings.Contains(script, `\u003ctag\u003e`) {
		t.Fatalf("json_script = %q", script)
	}
	if got := render(`{{ stamp|timesince:now }}`, D{"stamp": time.Now().Add(-2 * time.Hour), "now": time.Now()}); !strings.Contains(got, "hour") {
		t.Fatalf("timesince = %q", got)
	}
}
