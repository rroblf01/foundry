package templates

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func renderString(t *testing.T, engine *Engine, source string, data D, req *http.Request) string {
	t.Helper()
	if _, err := engine.Parse("test.html", source); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	if err := engine.RenderRequest(&out, "test.html", data, req); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

func TestStaticTag(t *testing.T) {
	engine := New()
	engine.StaticURL = "/assets/"
	template, err := engine.Parse("static.html", `{% static "css/app.css" %}`)
	if err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	if err := template.Render(&out, nil); err != nil {
		t.Fatal(err)
	}
	if out.String() != "/assets/css/app.css" {
		t.Fatalf("static = %q", out.String())
	}

	engine.StaticURL = ""
	template, err = engine.Parse("static-default.html", `{% static "/img/logo.png" %}`)
	if err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := template.Render(&out, nil); err != nil {
		t.Fatal(err)
	}
	if out.String() != "/static/img/logo.png" {
		t.Fatalf("default static = %q", out.String())
	}
}

func TestCustomTagAndFilter(t *testing.T) {
	engine := New()
	engine.RegisterTag("hello", func(args []any, data D) (any, error) {
		return fmt.Sprintf("hello %v from %v", args[0], data["name"]), nil
	})
	engine.RegisterTag("html", func(args []any, data D) (any, error) {
		return "<b>raw</b>", nil
	})
	engine.RegisterTag("marked", func(args []any, data D) (any, error) {
		return SafeString("<b>marked</b>"), nil
	})
	engine.RegisterFilter("surround", func(value any, args []any) (any, error) {
		return "[" + fmt.Sprint(value) + "]", nil
	})
	engine.RegisterFilter("appendArg", func(value any, args []any) (any, error) {
		return fmt.Sprint(value, args[0]), nil
	})
	got := renderString(t, engine, `{% hello "world" %}|{{ name|surround:"["|appendArg:"|" }}|{% html %}|{% marked %}`,
		D{"name": "Ada"}, nil)
	want := "hello world from Ada|[Ada]||&lt;b&gt;raw&lt;/b&gt;|<b>marked</b>"
	if got != want {
		t.Fatalf("custom output = %q, want %q", got, want)
	}
}

func TestRegisterAfterParseDoesNotAffectCompiledTemplate(t *testing.T) {
	engine := New()
	if _, err := engine.Parse("late.html", `{% later %}`); err == nil {
		t.Fatal("unknown tag parsed before registration")
	}
	engine.RegisterTag("later", func(args []any, data D) (any, error) { return "ok", nil })
	got := renderString(t, engine, `{% later %}`, nil, nil)
	if got != "ok" {
		t.Fatalf("registered tag = %q", got)
	}
}

func TestContextProcessors(t *testing.T) {
	engine := New()
	engine.ContextProcessors = []ContextProcessor{
		func(r *http.Request) D {
			return D{"user": r.Header.Get("X-User"), "request": "processor"}
		},
	}
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("X-User", "ada")
	got := renderString(t, engine, `{{ user }}|{{ request }}|{{ title }}`,
		D{"title": "Dashboard", "request": "view"}, req)
	if got != "ada|view|Dashboard" {
		t.Fatalf("processed context = %q", got)
	}
}

func TestLoadLibrary(t *testing.T) {
	engine := New()
	engine.RegisterLibrary("strings", Library{
		Tags: map[string]TagFunc{
			"hello": func(args []any, data D) (any, error) {
				return "hello " + fmt.Sprint(args[0]), nil
			},
		},
		Filters: map[string]FilterFunc{
			"shout": func(value any, args []any) (any, error) {
				return strings.ToUpper(fmt.Sprint(value)) + "!", nil
			},
		},
	})
	got := renderString(t, engine, `{% load strings %}{% hello "world" %} {{ name|shout }}`, D{"name": "ada"}, nil)
	if got != "hello world ADA!" {
		t.Fatalf("loaded library = %q", got)
	}
	got = renderString(t, engine, `{% load hello shout from strings %}{% hello "x" %} {{ name|shout }}`, D{"name": "ada"}, nil)
	if got != "hello x ADA!" {
		t.Fatalf("selective load = %q", got)
	}
	if _, err := engine.Parse("unknown.html", `{% load missing %}`); err == nil {
		t.Fatal("unknown library accepted")
	}
	if _, err := engine.Parse("empty.html", `{% load %}`); err == nil {
		t.Fatal("empty load accepted")
	}
	if _, err := engine.Parse("missing-filter.html", `{% load name from strings %}`); err == nil {
		t.Fatal("missing library member accepted")
	}
	if _, err := engine.Parse("not-loaded.html", `{% hello "x" %}`); err == nil {
		t.Fatal("tag available without load")
	}
}
