package middleware

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v3/cache"
	"github.com/rroblf01/foundry/v3/csrf"
)

func TestPageCacheSkipsResponsesWithACSRFToken(t *testing.T) {
	page := CacheMiddleware{Timeout: time.Minute, Backend: cache.NewLocMemCache("csrf-test")}.Process(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, csrf.Token(r))
		}))
	handler := csrf.Protect(page)
	first, second := httptest.NewRecorder(), httptest.NewRecorder()
	handler.ServeHTTP(first, httptest.NewRequest("GET", "/form", nil))
	handler.ServeHTTP(second, httptest.NewRequest("GET", "/form", nil))
	if first.Body.String() == second.Body.String() {
		t.Fatal("one visitor received another visitor's token")
	}
	if second.Header().Get("Vary") != "Cookie" {
		t.Fatalf("Vary = %q", second.Header().Get("Vary"))
	}
}
