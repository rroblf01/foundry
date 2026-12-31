package flatpages

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3/templates"
	"github.com/rroblf01/foundry/v3/views"
)

func TestFallbackMiddleware(t *testing.T) {
	lookup := func(_ context.Context, path string) (*FlatPage, error) {
		if path == "/about/" || path == "/taken/" {
			return &FlatPage{URL: path, Title: "About", TemplateName: "fallback.html", Content: "About us"}, nil
		}
		return nil, nil
	}
	engine := templates.New()
	if _, err := engine.Parse("fallback.html", `{{ flatpage.Content }}`); err != nil {
		t.Fatal(err)
	}
	views.Engine = engine
	t.Cleanup(func() { views.Engine = nil })
	handler := FallbackMiddleware(lookup)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/taken/" {
			_, _ = io.WriteString(w, "from the app")
			return
		}
		http.Error(w, "app 404", http.StatusNotFound)
	}))
	get := func(method, path string) *httptest.ResponseRecorder {
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, httptest.NewRequest(method, path, nil))
		return recorder
	}
	if got := get(http.MethodGet, "/taken/"); got.Code != http.StatusOK || got.Body.String() != "from the app" {
		t.Fatalf("existing route = %d %q", got.Code, got.Body)
	}
	if got := get(http.MethodGet, "/nothing/"); got.Code != http.StatusNotFound || !strings.Contains(got.Body.String(), "app 404") {
		t.Fatalf("unknown path = %d %q", got.Code, got.Body)
	}
	if got := get(http.MethodPost, "/about/"); got.Code != http.StatusNotFound {
		t.Fatalf("POST = %d", got.Code)
	}
	if got := get(http.MethodGet, "/about/"); got.Code != http.StatusOK || got.Body.String() != "About us" {
		t.Fatalf("flat page = %d %q", got.Code, got.Body)
	}
}
