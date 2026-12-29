package templates

import (
	"strings"
	"testing"
)

type djangoPage struct {
	Title string
	ID    int
}

func (djangoPage) HasNext() bool { return true }

func TestDjangoSyntax(t *testing.T) {
	engine := New()
	engine.URLResolver = func(name string, args ...any) (string, error) { return "/" + name + "/?a&b", nil }
	data := D{
		"items": []int{1, 2, 3},
		"page":  &djangoPage{Title: "T", ID: 7},
		"value": djangoPage{Title: "V", ID: 8},
		"dict":  map[string]int{"b": 2, "a": 1},
		"word":  "hi",
		"n":     -5,
	}
	for source, want := range map[string]string{
		`{% load static i18n %}ok`:                                     "ok",
		`{% for x in items reversed %}{{ x }}{% endfor %}`:             "321",
		`{% for k, v in dict.items %}{{ k }}={{ v }};{% endfor %}`:     "a=1;b=2;",
		`{% for k in dict %}{{ k }}{% endfor %}`:                       "ab",
		`{% for c in word %}[{{ c }}]{% endfor %}`:                     "[h][i]",
		`{{ page.title }}{{ page.id }}{{ page.has_next }}`:             "T7True",
		`{{ value.title }}{{ value.id }}`:                              "V8",
		`{% if items|length > 2 %}many{% endif %}`:                     "many",
		`{% if items|length > 2 and word|upper == "HI" %}y{% endif %}`: "y",
		`{{ 10|add:-2 }}`:                                "8",
		`{% if n < -1 %}neg{% endif %}`:                  "neg",
		`{{ 5 - 2 }}{{ 5 -2 }}`:                          "33",
		`{{ _("hello") }}`:                               "hello",
		`{% url "home" as link %}<{{ link }}>`:           "</home/?a&amp;b>",
		`{% firstof missing word as first %}{{ first }}`: "hi",
		`{% with word as w %}{{ w }}{% endwith %}`:       "hi",
		`{% for x in items %}{% ifchanged word %}a{% else %}b{% endifchanged %}{% endfor %}`: "abb",
		`{% for x in items %}{% widthratio x 1 2 as w %}{{ w }},{% endfor %}`:                "2,4,6,",
	} {
		var out strings.Builder
		if err := engine.RenderString(&out, "django.html", source, data); err != nil {
			t.Errorf("%s: %v", source, err)
			continue
		}
		if out.String() != want {
			t.Errorf("%s = %q, want %q", source, out.String(), want)
		}
	}
}
