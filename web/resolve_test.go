package web

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestResolveURLNameAndInvalidInclude(t *testing.T) {
	var seen string
	handler := func(w http.ResponseWriter, r *Request) { seen = r.URLName + " " + r.Param("id") }
	router := Patterns(Include("blog/", Path("<int:id>/", handler, "post")).Namespace("blog"))
	router.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/blog/7/", nil))
	if seen != "blog:post 7" {
		t.Fatalf("seen = %q", seen)
	}
	route, params, ok := router.Resolve("/blog/9/")
	if !ok || route.Name != "blog:post" || params["id"] != "9" {
		t.Fatalf("Resolve = %v %v %v", route, params, ok)
	}
	if _, _, ok := router.Resolve("/blog/x/"); ok {
		t.Fatal("resolved an invalid path")
	}
	defer func() {
		if recover() == nil {
			t.Error("Include silently dropped an invalid pattern")
		}
	}()
	Include("x/", Path("<nope:id>/", handler))
}
