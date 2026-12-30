package testclient

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/rroblf01/foundry/v3/templates"
)

type recorded struct{ messages []string }

func (r *recorded) Helper() {}
func (r *recorded) Errorf(format string, args ...any) {
	r.messages = append(r.messages, fmt.Sprintf(format, args...))
}

func TestJSONAndHTMLComparisons(t *testing.T) {
	AssertJSONEqual(t, `{"a":1,"b":[1,2]}`, "{ \"b\": [1, 2], \"a\": 1 }")
	AssertHTMLEqual(t, `<INPUT  type=text class="b a" value='&lt;x>' required />  <p>one
	 two</p><!-- gone -->`, `<input required value="&lt;x&gt;" class="a b" type="text"><p>one two</p>`)
	for _, pair := range [][2]string{
		{`<p>a b</p>`, `<p>ab</p>`},
		{`<a href="/x">y</a>`, `<a href="/z">y</a>`},
		{`<textarea>a  b</textarea>`, `<textarea>a b</textarea>`},
	} {
		failure := &recorded{}
		AssertHTMLEqual(failure, pair[0], pair[1])
		if len(failure.messages) != 1 {
			t.Errorf("%q and %q compared equal", pair[0], pair[1])
		}
	}
	for _, pair := range [][2]string{{`{"a":1}`, `{"a":1.5}`}, {`[1,2]`, `[2,1]`}, {`{} {}`, `{}`}} {
		failure := &recorded{}
		AssertJSONEqual(failure, pair[0], pair[1])
		if len(failure.messages) != 1 {
			t.Errorf("%q and %q compared equal", pair[0], pair[1])
		}
	}
}

func TestTemplatesUsed(t *testing.T) {
	engine := &templates.Engine{}
	for name, source := range map[string]string{
		"base.html": `<body>{% block content %}{% endblock %}</body>`,
		"page.html": `{% extends "base.html" %}{% block content %}{% include "part.html" %}{% endblock %}`,
		"part.html": `<p class="x">hi</p>`,
	} {
		if _, err := engine.Parse(name, source); err != nil {
			t.Fatal(err)
		}
	}
	client := New(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := engine.RenderRequest(w, "page.html", nil, r); err != nil {
			t.Error(err)
		}
	}))
	response, err := client.Get("/")
	if err != nil {
		t.Fatal(err)
	}
	response.AssertTemplateUsed(t, "base.html")
	response.AssertTemplateUsed(t, "part.html")
	response.AssertTemplateNotUsed(t, "other.html")
	response.AssertInHTML(t, `<p class='x'>hi</p>`)
}
