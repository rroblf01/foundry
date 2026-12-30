package templates

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v3/timezone"
)

type testPerson struct {
	Name  string
	Admin bool
}

func (p testPerson) Greeting() string { return "Hi " + p.Name }

func mustRender(t *testing.T, source string, data D) string {
	t.Helper()
	engine := New()
	var builder strings.Builder
	if err := engine.RenderString(&builder, "test.html", source, data); err != nil {
		t.Fatalf("render: %v", err)
	}
	return builder.String()
}

func TestVariablesAndEscaping(t *testing.T) {
	person := testPerson{Name: "Alice", Admin: true}
	data := D{
		"name":  "World",
		"html":  `<b>"x"</b>`,
		"user":  person,
		"items": []string{"a", "b"},
		"m":     map[string]any{"key": "value"},
		"none":  nil,
	}
	cases := []struct {
		source string
		want   string
	}{
		{`Hello {{ name }}!`, "Hello World!"},
		{`{{ html }}`, "&lt;b&gt;&#34;x&#34;&lt;/b&gt;"},
		{`{{ html|safe }}`, `<b>"x"</b>`},
		{`{{ user.Name }}`, "Alice"},
		{`{{ user.Admin }}`, "True"},
		{`{{ user.Greeting }}`, "Hi Alice"},
		{`{{ items.1 }}`, "b"},
		{`{{ m.key }}`, "value"},
		{`{{ none }}`, ""},
		{`{{ missing }}`, ""},
	}
	for _, tt := range cases {
		if got := mustRender(t, tt.source, data); got != tt.want {
			t.Errorf("%s = %q, want %q", tt.source, got, tt.want)
		}
	}
}

func TestFilters(t *testing.T) {
	data := D{
		"items": []string{"a", "b"},
		"name":  "ALICE",
		"date":  time.Date(2026, 12, 10, 8, 44, 0, 0, time.UTC),
	}
	cases := []struct {
		source string
		want   string
	}{
		{`{{ "hello"|upper }}`, "HELLO"},
		{`{{ name|lower }}`, "alice"},
		{`{{ "hello world"|title }}`, "Hello World"},
		{`{{ "hello"|capfirst }}`, "Hello"},
		{`{{ items|length }}`, "2"},
		{`{{ missing|default:"fallback" }}`, "fallback"},
		{`{{ none|default_if_none:"nil" }}`, "nil"},
		{`{{ items|join:", " }}`, "a, b"},
		{`{{ items|first }}`, "a"},
		{`{{ items|last }}`, "b"},
		{`{{ "abcdef"|truncatechars:5 }}`, "abcd…"},
		{`{{ "a b c d"|truncatewords:2 }}`, "a b …"},
		{`{{ 2|add:3 }}`, "5"},
		{`{{ true|yesno:"yes,no,maybe" }}`, "yes"},
		{`{{ false|yesno:"yes,no,maybe" }}`, "no"},
		{`{{ none|yesno:"yes,no,maybe" }}`, "maybe"},
		{"{{ \"a\nb\"|linebreaksbr }}", "a<br>b"},
		{`{{ 3.14159|floatformat:2 }}`, "3.14"},
		{`{{ "a b"|urlencode }}`, "a%20b"},
		{`{{ "abcabc"|cut:"b" }}`, "acac"},
		{`{{ "one two"|wordcount }}`, "2"},
		{`{{ 2|pluralize }}`, "s"},
		{`{{ 1|pluralize }}`, ""},
		{`{{ date|date:"Y-m-d" }}`, "2026-12-10"},
		{`{{ date|time:"H:i" }}`, "08:44"},
		{`{{ "<x>"|escape }}`, "&lt;x&gt;"},
	}
	for _, tt := range cases {
		if got := mustRender(t, tt.source, data); got != tt.want {
			t.Errorf("%s = %q, want %q", tt.source, got, tt.want)
		}
	}
}

func TestIfTag(t *testing.T) {
	source := `{% if age >= 18 and active %}adult{% elif age > 0 %}minor{% else %}unknown{% endif %}`
	cases := []struct {
		data D
		want string
	}{
		{D{"age": 20, "active": true}, "adult"},
		{D{"age": 10, "active": true}, "minor"},
		{D{"age": 0, "active": false}, "unknown"},
	}
	for _, tt := range cases {
		if got := mustRender(t, source, tt.data); got != tt.want {
			t.Errorf("data %v = %q, want %q", tt.data, got, tt.want)
		}
	}

	if got := mustRender(t, `{% if name in names %}yes{% else %}no{% endif %}`,
		D{"name": "b", "names": []string{"a", "b"}}); got != "yes" {
		t.Errorf("in = %q", got)
	}
	if got := mustRender(t, `{% if x is none %}none{% endif %}`, D{"x": nil}); got != "none" {
		t.Errorf("is none = %q", got)
	}
	if got := mustRender(t, `{% if not active %}off{% endif %}`, D{"active": false}); got != "off" {
		t.Errorf("not = %q", got)
	}
	if got := mustRender(t, `{% if "ell" in "hello" %}yes{% endif %}`, D{}); got != "yes" {
		t.Errorf("string in = %q", got)
	}
}

func TestForTag(t *testing.T) {
	source := `{% for x in items %}{{ forloop.counter }}{{ x }}{% if not forloop.last %},{% endif %}{% endfor %}`
	if got := mustRender(t, source, D{"items": []string{"a", "b", "c"}}); got != "1a,2b,3c" {
		t.Errorf("for = %q", got)
	}
	empty := `{% for x in items %}{{ x }}{% empty %}none{% endfor %}`
	if got := mustRender(t, empty, D{"items": []string{}}); got != "none" {
		t.Errorf("empty = %q", got)
	}
	nested := `{% for x in items %}{% for y in items %}{{ forloop.parentloop.counter }}{{ forloop.counter }} {% endfor %}{% endfor %}`
	if got := mustRender(t, nested, D{"items": []string{"a", "b"}}); got != "11 12 21 22 " {
		t.Errorf("nested = %q", got)
	}
	pairs := [][2]any{{"a", 1}, {"b", 2}}
	if got := mustRender(t, `{% for k, v in pairs %}{{ k }}={{ v }};{% endfor %}`, D{"pairs": pairs}); got != "a=1;b=2;" {
		t.Errorf("destructure = %q", got)
	}
}

func TestWithSpacelessRawAndComment(t *testing.T) {
	if got := mustRender(t, `{% with total=items|length doubled=4 %}{{ total }}-{{ doubled }}{% endwith %}`,
		D{"items": []string{"a", "b"}}); got != "2-4" {
		t.Errorf("with = %q", got)
	}
	if got := mustRender(t, "<div>\n  <p>x</p>\n</div>{% spaceless %}<div>\n  <p>y</p>\n</div>{% endspaceless %}", D{}); got != "<div>\n  <p>x</p>\n</div><div><p>y</p></div>" {
		t.Errorf("spaceless = %q", got)
	}
	if got := mustRender(t, `{% raw %}{{ x }}{% endraw %}-{% comment %}hidden{% endcomment %}{# c #}ok`, D{"x": 1}); got != "{{ x }}-ok" {
		t.Errorf("raw = %q", got)
	}
}

func TestAutoescape(t *testing.T) {
	source := `{% autoescape off %}{{ html }}{% endautoescape %}|{{ html }}`
	if got := mustRender(t, source, D{"html": "<x>"}); got != "<x>|&lt;x&gt;" {
		t.Errorf("autoescape = %q", got)
	}
}

func TestURLAndCSRF(t *testing.T) {
	engine := New()
	engine.URLResolver = func(name string, args ...any) (string, error) {
		return fmt.Sprintf("/%s/%v", name, args[0]), nil
	}
	engine.CSRFToken = func() string { return `tok"en` }
	var builder strings.Builder
	if err := engine.RenderString(&builder, "test.html",
		`{% url "post-detail" post.ID %}{% csrf_token %}`, D{"post": map[string]any{"ID": 7}}); err != nil {
		t.Fatal(err)
	}
	want := `/post-detail/7<input type="hidden" name="csrfmiddlewaretoken" value="tok&#34;en">`
	if builder.String() != want {
		t.Errorf("got %q, want %q", builder.String(), want)
	}
}

func TestInheritance(t *testing.T) {
	dir := t.TempDir()
	write := func(name, content string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("base.html", `HEAD[{% block title %}base{% endblock %}]BODY[{% block content %}base content{% endblock %}]`)
	write("child.html", `{% extends "base.html" %}{% block title %}child{% endblock %}{% block content %}{{ block.super }} + child{% endblock %}`)
	write("grand.html", `{% extends "child.html" %}{% block content %}grand({{ block.super }}){% endblock %}`)

	engine := &Engine{Dirs: []string{dir}}
	var builder strings.Builder
	if err := engine.Render(&builder, "grand.html", D{}); err != nil {
		t.Fatalf("render: %v", err)
	}
	want := "HEAD[child]BODY[grand(base content + child)]"
	if builder.String() != want {
		t.Errorf("got %q, want %q", builder.String(), want)
	}

	builder.Reset()
	if err := engine.Render(&builder, "base.html", D{}); err != nil {
		t.Fatal(err)
	}
	if builder.String() != "HEAD[base]BODY[base content]" {
		t.Errorf("base = %q", builder.String())
	}
}

func TestInclude(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "partial.html"), []byte(`Hello {{ name }}/{{ role }}`), 0o644); err != nil {
		t.Fatal(err)
	}
	engine := &Engine{Dirs: []string{dir}}
	var builder strings.Builder
	source := `{% include "partial.html" with name=user.Name only %}`
	if err := engine.RenderString(&builder, "main", source, D{"user": testPerson{Name: "Alice"}, "name": "outer", "role": "admin"}); err != nil {
		t.Fatal(err)
	}
	if builder.String() != "Hello Alice/" {
		t.Errorf("include only = %q", builder.String())
	}

	builder.Reset()
	if err := engine.RenderString(&builder, "main", `{% include "partial.html" %}`, D{"name": "Bob", "role": "user"}); err != nil {
		t.Fatal(err)
	}
	if builder.String() != "Hello Bob/user" {
		t.Errorf("include = %q", builder.String())
	}
}

func TestErrors(t *testing.T) {
	cases := []string{
		`{% if x %}missing endif`,
		`{% unknown %}`,
		`{% block %}x{% endblock %}`,
		`{{ x|nofilter }}`,
		`{{ unclosed`,
		`{% for x in items %}missing endfor`,
	}
	for _, source := range cases {
		engine := New()
		var builder strings.Builder
		if err := engine.RenderString(&builder, "bad.html", source, D{"x": 1}); err == nil {
			t.Errorf("%q rendered without error", source)
		}
	}
}

func TestTemplateNotFound(t *testing.T) {
	engine := New(t.TempDir())
	if _, err := engine.Load("missing.html"); err == nil {
		t.Fatal("Load accepted a missing template")
	}
	if _, err := engine.Load("../escape.html"); err == nil {
		t.Fatal("Load accepted a traversal path")
	}
}

func TestCaching(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "cached.html")
	if err := os.WriteFile(path, []byte("first"), 0o644); err != nil {
		t.Fatal(err)
	}
	engine := &Engine{Dirs: []string{dir}}
	var builder strings.Builder
	if err := engine.Render(&builder, "cached.html", D{}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("second"), 0o644); err != nil {
		t.Fatal(err)
	}
	builder.Reset()
	if err := engine.Render(&builder, "cached.html", D{}); err != nil {
		t.Fatal(err)
	}
	if builder.String() != "first" {
		t.Errorf("cache = %q", builder.String())
	}
}

func TestLocalizedDateFilters(t *testing.T) {
	value := time.Date(2026, 12, 10, 8, 44, 0, 0, time.UTC)
	data := D{"date": value}
	if out := mustRender(t, `{{ date|date }}|{{ date|date:"l, F jS" }}`, data); out != "Dec. 10, 2026|Thursday, December 10th" {
		t.Fatalf("date filters = %q", out)
	}
	madrid, err := time.LoadLocation("Europe/Madrid")
	if err != nil {
		t.Skip("tzdata unavailable")
	}
	restore := timezone.Activate(madrid)
	defer restore()
	if out := mustRender(t, `{{ date|localtime|date:"Y-m-d H:i" }}`, data); out != "2026-12-10 09:44" {
		t.Fatalf("localtime = %q", out)
	}
	if out := mustRender(t, `{{ "text"|localtime }}`, nil); out != "text" {
		t.Fatalf("non-time localtime = %q", out)
	}
}

func TestPooledRenderStateConcurrentTemplates(t *testing.T) {
	engine := New()
	if _, err := engine.Parse("base.html", `{% block body %}base{% endblock %}`); err != nil {
		t.Fatal(err)
	}
	tmpl, err := engine.Parse("page.html", `{% extends "base.html" %}{% block body %}{% for item in items %}{% cycle "odd" "even" %}:{{ item|upper }};{% endfor %}{% ifchanged %}{{ value }}{% endifchanged %}{% endblock %}`)
	if err != nil {
		t.Fatal(err)
	}
	const workers = 16
	var wg sync.WaitGroup
	for worker := 0; worker < workers; worker++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			for i := 0; i < 50; i++ {
				var out strings.Builder
				data := D{"items": []string{"a", "b", "c"}, "value": worker}
				if err := tmpl.Render(&out, data); err != nil {
					t.Errorf("render: %v", err)
					return
				}
				want := "odd:A;even:B;odd:C;" + fmt.Sprint(worker)
				if out.String() != want {
					t.Errorf("render = %q, want %q", out.String(), want)
					return
				}
			}
		}(worker)
	}
	wg.Wait()
}

type templateEmbedded struct {
	ID int64
}

func (e templateEmbedded) Label() string { return "label-" + fmt.Sprint(e.ID) }

type templateOuter struct {
	*templateEmbedded
	Title string
}

func TestCompiledTemplatePromotedFieldsAndNilEmbedded(t *testing.T) {
	engine := New()
	tmpl, err := engine.Parse("outer.html", `{{ item.ID }}|{{ item.Label }}|{{ item.Title }}`)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range []templateOuter{
		{templateEmbedded: &templateEmbedded{ID: 7}, Title: "hello"},
		{Title: "nil-embed"},
	} {
		var out strings.Builder
		if err := tmpl.Render(&out, D{"item": item}); err != nil {
			t.Fatal(err)
		}
		want := "||nil-embed"
		if item.templateEmbedded != nil {
			want = fmt.Sprintf("%d|label-%d|%s", item.ID, item.ID, item.Title)
		}
		if out.String() != want {
			t.Errorf("render = %q, want %q", out.String(), want)
		}
	}
}
