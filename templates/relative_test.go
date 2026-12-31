package templates

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRelativeTemplateNames(t *testing.T) {
	dir := t.TempDir()
	for name, source := range map[string]string{
		"blog/base.html":       `[{% block body %}{% endblock %}]`,
		"blog/posts/item.html": `{% extends "../base.html" %}{% block body %}{% include "./row.html" %}{% endblock %}`,
		"blog/posts/row.html":  `row`,
		"escape.html":          `{% include "../x.html" %}`,
		"self.html":            `{% extends "./self.html" %}`,
	} {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	engine := New(dir)
	var out strings.Builder
	if err := engine.Render(&out, "blog/posts/item.html", nil); err != nil || out.String() != "[row]" {
		t.Fatalf("relative = %q %v", out.String(), err)
	}
	for _, name := range []string{"escape.html", "self.html"} {
		if _, err := engine.Load(name); err == nil {
			t.Errorf("%s loaded", name)
		}
	}
}

func TestDebugTag(t *testing.T) {
	for _, debug := range []bool{false, true} {
		engine := New()
		engine.Debug = debug
		var out strings.Builder
		if err := engine.RenderString(&out, "d.html", "{% debug %}", D{"name": "<b>"}); err != nil {
			t.Fatal(err)
		}
		if got := out.String(); debug != strings.Contains(got, "name = &lt;b&gt;") {
			t.Errorf("debug=%v: %q", debug, got)
		}
	}
}
