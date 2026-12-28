package web

import (
	"bytes"
	"fmt"
	"github.com/rroblf01/foundry/v3/errs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3/templates"
)

func serve(handler http.Handler, method, target string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, target, nil)
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	return recorder
}

func TestRoutesAndConverters(t *testing.T) {
	router := Patterns(
		Path("", func(w http.ResponseWriter, r *Request) { w.Write([]byte("index")) }, "index"),
		Path("posts/<int:id>/", func(w http.ResponseWriter, r *Request) {
			w.Write([]byte("post:" + r.Param("id")))
		}, "post-detail"),
		Path("tags/<slug:tag>/", func(w http.ResponseWriter, r *Request) {
			w.Write([]byte("tag:" + r.Param("tag")))
		}, "tag"),
		Path("users/<uuid:uid>/", func(w http.ResponseWriter, r *Request) {
			w.Write([]byte("user:" + r.Param("uid")))
		}, "user"),
		Path("files/<path:rest>", func(w http.ResponseWriter, r *Request) {
			w.Write([]byte("file:" + r.Param("rest")))
		}, "file"),
		Path("hello/<name>", func(w http.ResponseWriter, r *Request) {
			w.Write([]byte("hello:" + r.Param("name")))
		}, "hello"),
	)

	cases := []struct {
		path string
		want string
	}{
		{"/", "index"},
		{"/posts/42/", "post:42"},
		{"/tags/go-lang/", "tag:go-lang"},
		{"/users/550e8400-e29b-41d4-a716-446655440000/", "user:550e8400-e29b-41d4-a716-446655440000"},
		{"/files/a/b/c.txt", "file:a/b/c.txt"},
		{"/hello/World", "hello:World"},
	}
	for _, tt := range cases {
		recorder := serve(router, http.MethodGet, tt.path)
		if recorder.Code != http.StatusOK || recorder.Body.String() != tt.want {
			t.Errorf("%s = %d %q, want %q", tt.path, recorder.Code, recorder.Body.String(), tt.want)
		}
	}

	notFound := []string{"/posts/abc/", "/posts/42", "/tags/with%20space/", "/users/nope/", "/nope"}
	for _, path := range notFound {
		if recorder := serve(router, http.MethodGet, path); recorder.Code != http.StatusNotFound {
			t.Errorf("%s status = %d, want 404", path, recorder.Code)
		}
	}
}

func TestMethodsArePassedToViews(t *testing.T) {
	router := Patterns(Path("echo", func(w http.ResponseWriter, r *Request) {
		w.Write([]byte(r.Method))
	}))
	if recorder := serve(router, http.MethodPost, "/echo"); recorder.Body.String() != "POST" {
		t.Errorf("method = %q", recorder.Body.String())
	}
}

func TestReverse(t *testing.T) {
	router := Patterns(
		Path("posts/<int:id>/", func(http.ResponseWriter, *Request) {}, "post-detail"),
		Path("tags/<slug:tag>/", func(http.ResponseWriter, *Request) {}, "tag"),
		Path("files/<path:rest>", func(http.ResponseWriter, *Request) {}, "file"),
	)
	cases := []struct {
		name string
		args []any
		want string
	}{
		{"post-detail", []any{42}, "/posts/42/"},
		{"post-detail", []any{int64(7)}, "/posts/7/"},
		{"tag", []any{"go-lang"}, "/tags/go-lang/"},
		{"file", []any{"a/b.txt"}, "/files/a/b.txt"},
	}
	for _, tt := range cases {
		got, err := router.Reverse(tt.name, tt.args...)
		if err != nil || got != tt.want {
			t.Errorf("Reverse(%s, %v) = %q, %v", tt.name, tt.args, got, err)
		}
	}
	if _, err := router.Reverse("missing"); err == nil {
		t.Error("Reverse accepted an unknown name")
	}
	if _, err := router.Reverse("post-detail"); err == nil {
		t.Error("Reverse accepted too few arguments")
	}
	if _, err := router.Reverse("post-detail", 1, 2); err == nil {
		t.Error("Reverse accepted too many arguments")
	}
	if _, err := router.Reverse("post-detail", "abc"); err == nil {
		t.Error("Reverse accepted a non-integer id")
	}
}

func TestInclude(t *testing.T) {
	sub := Patterns(Path("list/", func(w http.ResponseWriter, r *Request) {
		w.Write([]byte("blog list"))
	}, "blog:list"))
	root := Patterns(Include("blog/", sub))

	recorder := serve(root, http.MethodGet, "/blog/list/")
	if recorder.Code != http.StatusOK || recorder.Body.String() != "blog list" {
		t.Fatalf("include = %d %q", recorder.Code, recorder.Body.String())
	}
	got, err := root.Reverse("blog:list")
	if err != nil || got != "/blog/list/" {
		t.Fatalf("reverse = %q, %v", got, err)
	}
}

func TestRouterErrors(t *testing.T) {
	if _, err := NewRouter(Path("x/<int:>", func(http.ResponseWriter, *Request) {})); err == nil {
		t.Error("accepted an empty converter name")
	}
	if _, err := NewRouter(Path("x/<bogus:id>", func(http.ResponseWriter, *Request) {})); err == nil {
		t.Error("accepted an unknown converter")
	}
	if _, err := NewRouter(Path("x", nil)); err == nil {
		t.Error("accepted a route without a handler")
	}
	_, err := NewRouter(
		Path("a", func(http.ResponseWriter, *Request) {}, "same"),
		Path("b", func(http.ResponseWriter, *Request) {}, "same"),
	)
	if err == nil {
		t.Error("accepted duplicate route names")
	}
}

func TestPanicRecovery(t *testing.T) {
	router := Patterns(Path("boom", func(http.ResponseWriter, *Request) { panic("kaboom") }))
	router.Debug = true
	recorder := serve(router, http.MethodGet, "/boom")
	if recorder.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d", recorder.Code)
	}
	body := recorder.Body.String()
	if !strings.Contains(body, "kaboom") || !strings.Contains(body, "Panic") {
		t.Errorf("debug page = %q", body)
	}

	router.Debug = false
	recorder = serve(router, http.MethodGet, "/boom")
	if recorder.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d", recorder.Code)
	}
	if strings.Contains(recorder.Body.String(), "kaboom") {
		t.Errorf("production page leaked the panic: %q", recorder.Body.String())
	}
}

func TestTemplateURLResolver(t *testing.T) {
	router := Patterns(
		Path("posts/<int:id>/", func(http.ResponseWriter, *Request) {}, "post-detail"),
	)
	engine := templates.New()
	if _, err := engine.Parse("link.html", `{% url "post-detail" post.ID %}`); err != nil {
		t.Fatal(err)
	}
	router.SetURLResolver(engine)
	var builder bytes.Buffer
	if err := engine.Render(&builder, "link.html", templates.D{
		"post": map[string]any{"ID": 7},
	}); err != nil {
		t.Fatal(err)
	}
	if builder.String() != "/posts/7/" {
		t.Errorf("url tag = %q", builder.String())
	}
}

func TestStaticServer(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "css"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "css", "site.css"), []byte("body{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	router := Patterns(Path("", func(http.ResponseWriter, *Request) {}))
	router.Static = &StaticServer{Prefix: "/static/", Root: dir}

	recorder := serve(router, http.MethodGet, "/static/css/site.css")
	if recorder.Code != http.StatusOK || recorder.Body.String() != "body{}" {
		t.Fatalf("static = %d %q", recorder.Code, recorder.Body.String())
	}
	if contentType := recorder.Header().Get("Content-Type"); !strings.Contains(contentType, "text/css") {
		t.Errorf("content type = %q", contentType)
	}
	if recorder := serve(router, http.MethodGet, "/static/missing.css"); recorder.Code != http.StatusNotFound {
		t.Errorf("missing static status = %d", recorder.Code)
	}
	if recorder := serve(router, http.MethodGet, "/static/"); recorder.Code != http.StatusNotFound {
		t.Errorf("directory listing status = %d", recorder.Code)
	}
	for _, target := range []string{
		"/static/../secret.txt",
		"/static/%2e%2e/secret.txt",
		"/static/css/../../secret.txt",
		"/static/..%2fsecret.txt",
	} {
		if recorder := serve(router, http.MethodGet, target); recorder.Code != http.StatusNotFound {
			t.Errorf("traversal %q status = %d, want 404", target, recorder.Code)
		}
	}
	if recorder := serve(router, http.MethodPost, "/static/css/site.css"); recorder.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST static status = %d", recorder.Code)
	}
}

func TestChainOrder(t *testing.T) {
	var order []string
	middleware := func(name string) Middleware {
		return func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				order = append(order, "before:"+name)
				next.ServeHTTP(w, r)
				order = append(order, "after:"+name)
			})
		}
	}
	router := Patterns(Path("", func(http.ResponseWriter, *Request) {
		order = append(order, "handler")
	}))
	serve(Chain(router, middleware("one"), middleware("two")), http.MethodGet, "/")
	want := "before:one,before:two,handler,after:two,after:one"
	if strings.Join(order, ",") != want {
		t.Errorf("order = %v", order)
	}
}

func TestAdaptHTTPHandler(t *testing.T) {
	handler := Adapt(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	recorder := httptest.NewRecorder()
	handler(recorder, &Request{Request: httptest.NewRequest(http.MethodGet, "/", nil), Params: map[string]string{}})
	if recorder.Code != http.StatusNoContent {
		t.Fatalf("status = %d", recorder.Code)
	}
}

func TestServerErrorMapsOverloadTo503(t *testing.T) {
	recorder := httptest.NewRecorder()
	ServerError(recorder, &Request{Request: httptest.NewRequest(http.MethodGet, "/", nil)}, fmt.Errorf("pool: %w", errs.ErrOverloaded))
	if recorder.Code != http.StatusServiceUnavailable || recorder.Header().Get("Retry-After") == "" {
		t.Fatalf("overload response = %d headers=%v", recorder.Code, recorder.Header())
	}
}
