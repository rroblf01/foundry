package web

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestDecorators(t *testing.T) {
	view := func(http.ResponseWriter, *Request) {}
	handler := NeverCache(VaryOnCookie(RequirePOST(view)))
	get := httptest.NewRecorder()
	handler(get, &Request{Request: httptest.NewRequest(http.MethodGet, "/", nil)})
	if get.Code != http.StatusMethodNotAllowed || get.Header().Get("Allow") != "POST" {
		t.Fatalf("GET = %d %q", get.Code, get.Header().Get("Allow"))
	}
	post := httptest.NewRecorder()
	handler(post, &Request{Request: httptest.NewRequest(http.MethodPost, "/", nil)})
	if post.Code != http.StatusOK || post.Header().Get("Vary") != "Cookie" ||
		post.Header().Get("Cache-Control") != "max-age=0, no-cache, no-store, must-revalidate, private" {
		t.Fatalf("POST = %d %v", post.Code, post.Header())
	}
}
