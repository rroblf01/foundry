package views

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3/errs"
	"github.com/rroblf01/foundry/v3/templates"
	"github.com/rroblf01/foundry/v3/web"
)

func testEngine(t *testing.T) *templates.Engine {
	t.Helper()
	engine := templates.New()
	Engine = engine
	t.Cleanup(func() { Engine = nil })
	return engine
}

func testRequest(method, target string) *web.Request {
	return &web.Request{Request: httptest.NewRequest(method, target, nil), Params: map[string]string{}}
}

func TestRender(t *testing.T) {
	engine := testEngine(t)
	engine.CSRFToken = func() string { return "token" }
	if _, err := engine.Parse("hello.html", `{{ request.Method }}|{{ title }}|{{ csrf_token }}`); err != nil {
		t.Fatal(err)
	}
	recorder := httptest.NewRecorder()
	Render(recorder, testRequest(http.MethodGet, "/"), "hello.html", templates.D{"title": "Hi"})
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d", recorder.Code)
	}
	if recorder.Body.String() != "GET|Hi|token" {
		t.Errorf("body = %q", recorder.Body.String())
	}
	if contentType := recorder.Header().Get("Content-Type"); !strings.Contains(contentType, "text/html") {
		t.Errorf("content type = %q", contentType)
	}
}

func TestRenderErrors(t *testing.T) {
	Engine = nil
	recorder := httptest.NewRecorder()
	Render(recorder, testRequest(http.MethodGet, "/"), "missing.html", nil)
	if recorder.Code != http.StatusInternalServerError {
		t.Errorf("nil engine status = %d", recorder.Code)
	}

	engine := testEngine(t)
	recorder = httptest.NewRecorder()
	Render(recorder, testRequest(http.MethodGet, "/"), "missing.html", nil)
	if recorder.Code != http.StatusInternalServerError {
		t.Errorf("missing template status = %d", recorder.Code)
	}

	if _, err := engine.Parse("broken.html", `{{ x|nofilter }}`); err != nil {
		t.Fatal(err)
	}
	recorder = httptest.NewRecorder()
	Render(recorder, testRequest(http.MethodGet, "/"), "broken.html", templates.D{"x": 1})
	if recorder.Code != http.StatusInternalServerError {
		t.Errorf("filter error status = %d", recorder.Code)
	}
}

func TestRedirect(t *testing.T) {
	recorder := httptest.NewRecorder()
	Redirect(recorder, testRequest(http.MethodGet, "/old/"), "/new/", false)
	if recorder.Code != http.StatusFound || recorder.Header().Get("Location") != "/new/" {
		t.Fatalf("redirect = %d %q", recorder.Code, recorder.Header().Get("Location"))
	}
	recorder = httptest.NewRecorder()
	Redirect(recorder, testRequest(http.MethodGet, "/old/"), "/new/", true)
	if recorder.Code != http.StatusMovedPermanently {
		t.Errorf("permanent status = %d", recorder.Code)
	}
}

func TestJsonResponse(t *testing.T) {
	recorder := httptest.NewRecorder()
	JsonResponse(recorder, map[string]any{"ok": true, "n": 2})
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d", recorder.Code)
	}
	if contentType := recorder.Header().Get("Content-Type"); !strings.Contains(contentType, "application/json") {
		t.Errorf("content type = %q", contentType)
	}
	var decoded map[string]any
	if err := json.Unmarshal(recorder.Body.Bytes(), &decoded); err != nil {
		t.Fatalf("json: %v", err)
	}
	if decoded["ok"] != true || decoded["n"] != float64(2) {
		t.Errorf("decoded = %v", decoded)
	}

	recorder = httptest.NewRecorder()
	JsonResponse(recorder, []int{1}, http.StatusCreated)
	if recorder.Code != http.StatusCreated {
		t.Errorf("status = %d", recorder.Code)
	}
}

func TestGetObjectOr404(t *testing.T) {
	recorder := httptest.NewRecorder()
	if !GetObjectOr404(recorder, testRequest(http.MethodGet, "/"), nil) {
		t.Error("nil error returned false")
	}

	recorder = httptest.NewRecorder()
	missing := fmt.Errorf("%w: User", errs.ErrDoesNotExist)
	if GetObjectOr404(recorder, testRequest(http.MethodGet, "/"), missing) {
		t.Error("missing object returned true")
	}
	if recorder.Code != http.StatusNotFound {
		t.Errorf("missing status = %d", recorder.Code)
	}

	recorder = httptest.NewRecorder()
	if GetObjectOr404(recorder, testRequest(http.MethodGet, "/"), errors.New("boom")) {
		t.Error("server error returned true")
	}
	if recorder.Code != http.StatusInternalServerError {
		t.Errorf("server status = %d", recorder.Code)
	}
}

func TestTemplateView(t *testing.T) {
	engine := testEngine(t)
	if _, err := engine.Parse("page.html", `Hi {{ name }}`); err != nil {
		t.Fatal(err)
	}
	handler := TemplateView("page.html", func(*web.Request) (templates.D, error) {
		return templates.D{"name": "Ada"}, nil
	})
	recorder := httptest.NewRecorder()
	handler(recorder, testRequest(http.MethodGet, "/"))
	if recorder.Body.String() != "Hi Ada" {
		t.Errorf("body = %q", recorder.Body.String())
	}

	failing := TemplateView("page.html", func(*web.Request) (templates.D, error) {
		return nil, errors.New("boom")
	})
	recorder = httptest.NewRecorder()
	failing(recorder, testRequest(http.MethodGet, "/"))
	if recorder.Code != http.StatusInternalServerError {
		t.Errorf("failing context status = %d", recorder.Code)
	}
}

type testArticle struct{ Title string }

func TestDetailView(t *testing.T) {
	engine := testEngine(t)
	if _, err := engine.Parse("article.html", `{{ object.Title }}`); err != nil {
		t.Fatal(err)
	}
	handler := DetailView[testArticle]("article.html", func(*web.Request) (*testArticle, error) {
		return &testArticle{Title: "Foundry"}, nil
	})
	recorder := httptest.NewRecorder()
	handler(recorder, testRequest(http.MethodGet, "/article/"))
	if recorder.Body.String() != "Foundry" {
		t.Errorf("body = %q", recorder.Body.String())
	}

	missing := DetailView[testArticle]("article.html", func(*web.Request) (*testArticle, error) {
		return nil, fmt.Errorf("%w: article", errs.ErrDoesNotExist)
	})
	recorder = httptest.NewRecorder()
	missing(recorder, testRequest(http.MethodGet, "/article/"))
	if recorder.Code != http.StatusNotFound {
		t.Errorf("missing status = %d", recorder.Code)
	}
}

func TestRenderTemplateResponseHooks(t *testing.T) {
	engine := testEngine(t)
	if _, err := engine.Parse("page.html", `Hello {{ name }}`); err != nil {
		t.Fatal(err)
	}
	if _, err := engine.Parse("other.html", `Other {{ name }}`); err != nil {
		t.Fatal(err)
	}
	var order []string
	inner := web.Hooks{TemplateResponse: func(_ *http.Request, response *web.TemplateResponse) *web.TemplateResponse {
		order = append(order, "inner")
		response.Name = "other.html"
		response.Context["name"] = "Bob"
		response.Status = http.StatusCreated
		response.Headers.Set("X-Inner", "yes")
		return response
	}}
	outer := web.Hooks{TemplateResponse: func(_ *http.Request, response *web.TemplateResponse) *web.TemplateResponse {
		order = append(order, "outer")
		response.Headers.Set("X-Outer", "yes")
		return response
	}}
	router := web.Patterns(web.Path("/", func(w http.ResponseWriter, r *web.Request) {
		Render(w, r, "page.html", templates.D{"name": "Alice"})
	}))
	recorder := httptest.NewRecorder()
	outer.Process(inner.Process(router)).ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/", nil))
	if recorder.Code != http.StatusCreated || recorder.Body.String() != "Other Bob" {
		t.Fatalf("response = %d %q", recorder.Code, recorder.Body.String())
	}
	if recorder.Header().Get("X-Inner") != "yes" || recorder.Header().Get("X-Outer") != "yes" {
		t.Fatalf("headers = %v", recorder.Header())
	}
	if strings.Join(order, ",") != "inner,outer" {
		t.Fatalf("order = %v", order)
	}
}
