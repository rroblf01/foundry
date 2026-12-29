package auth

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3/templates"
	"github.com/rroblf01/foundry/v3/web"
)

func TestUserContextProcessor(t *testing.T) {
	const source = `{% if user.is_authenticated %}{{ user }} {{ user.get_full_name }}{% else %}anonymous{% endif %}`
	for want, user := range map[string]*User{
		"anonymous":   nil,
		"ana Ana Gil": {Username: "ana", FirstName: "Ana", LastName: "Gil"},
	} {
		if user != nil {
			user.ID = 1
		}
		state, request := web.EnsureState(httptest.NewRequest(http.MethodGet, "/", nil))
		state.Set(userContextKey{}, user)
		engine := templates.New()
		var out strings.Builder
		data := templates.D{}
		for key, value := range ContextProcessor(request) {
			data[key] = value
		}
		if err := engine.RenderString(&out, "user.html", source, data); err != nil {
			t.Fatal(err)
		}
		if out.String() != want {
			t.Errorf("got %q, want %q", out.String(), want)
		}
	}
	if got := ContextProcessor(httptest.NewRequest(http.MethodGet, "/", nil)); got != nil {
		t.Errorf("without middleware = %v", got)
	}
}
