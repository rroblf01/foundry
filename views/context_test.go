package views

import (
	"net/http/httptest"
	"testing"

	"github.com/rroblf01/foundry/v3/templates"
	"github.com/rroblf01/foundry/v3/web"
)

type contextPost struct{ Title string }

func TestDetailViewNamesContextAfterTheModel(t *testing.T) {
	previous := Engine
	defer func() { Engine = previous }()
	Engine = templates.New()
	if _, err := Engine.Parse("d.html", "{{ contextpost.Title }}|{{ object.Title }}|{{ more }}"); err != nil {
		t.Fatal(err)
	}
	handler := DetailView("d.html",
		func(*web.Request) (*contextPost, error) { return &contextPost{Title: "hi"}, nil },
		func(*web.Request) templates.D { return templates.D{"more": "x"} })
	recorder := httptest.NewRecorder()
	handler(recorder, &web.Request{Request: httptest.NewRequest("GET", "/", nil)})
	if recorder.Body.String() != "hi|hi|x" {
		t.Fatalf("body = %q", recorder.Body.String())
	}
}
