package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3/web"
)

func swaggerRequest(t *testing.T, router *Router, options SwaggerUIOptions, method, target string) *httptest.ResponseRecorder {
	t.Helper()
	handler := router.SwaggerUIHandler(options)
	httpHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handler(w, &web.Request{Request: r, Params: map[string]string{}})
	})
	return apiRequest(t, httpHandler, method, target, "")
}

func TestSwaggerUIDisabledByDefault(t *testing.T) {
	router := NewRouter("api")
	recorder := swaggerRequest(t, router, SwaggerUIOptions{}, http.MethodGet, "/docs/")
	if recorder.Code != http.StatusNotFound {
		t.Fatalf("disabled Swagger UI status = %d, want 404", recorder.Code)
	}
	if !strings.Contains(recorder.Body.String(), "Swagger UI is disabled") {
		t.Fatalf("disabled body = %s", recorder.Body.String())
	}
	recorder = swaggerRequest(t, router, SwaggerUIOptions{}, http.MethodGet, "/docs/?asset=swagger-ui.css")
	if recorder.Code != http.StatusNotFound {
		t.Fatalf("disabled Swagger UI asset status = %d, want 404", recorder.Code)
	}
}

func TestSwaggerUIHandlerAndAssets(t *testing.T) {
	router := NewRouter("api")
	options := SwaggerUIOptions{
		Enabled: true,
		Title:   `API <Docs>`,
		SpecURL: `/custom/openapi.json?x=1&y=2`,
	}
	recorder := swaggerRequest(t, router, options, http.MethodGet, "/docs/")
	if recorder.Code != http.StatusOK {
		t.Fatalf("Swagger UI status = %d body=%s", recorder.Code, recorder.Body.String())
	}
	if contentType := recorder.Header().Get("Content-Type"); !strings.HasPrefix(contentType, "text/html") {
		t.Fatalf("Swagger UI content type = %q", contentType)
	}
	if recorder.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatal("Swagger UI is missing nosniff")
	}
	if recorder.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("Swagger UI Cache-Control = %q", recorder.Header().Get("Cache-Control"))
	}
	body := recorder.Body.String()
	for _, want := range []string{
		`<title>API &lt;Docs&gt;</title>`,
		`href="/docs/?asset=swagger-ui.css"`,
		`src="/docs/?asset=swagger-ui-bundle.js"`,
		`src="/docs/?asset=swagger-ui-standalone-preset.js"`,
		`src="/docs/?asset=initializer.js"`,
		`<div id="swagger-ui"></div>`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("Swagger UI HTML missing %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, `<script>alert`) || strings.Contains(body, `http://`) || strings.Contains(body, `https://`) {
		t.Fatalf("Swagger UI HTML contains unsafe/external content: %s", body)
	}

	css := swaggerRequest(t, router, options, http.MethodGet, "/docs/?asset=swagger-ui.css")
	if css.Code != http.StatusOK || !strings.HasPrefix(css.Header().Get("Content-Type"), "text/css") || css.Body.Len() == 0 {
		t.Fatalf("Swagger UI CSS status=%d type=%q size=%d", css.Code, css.Header().Get("Content-Type"), css.Body.Len())
	}
	if !strings.Contains(css.Body.String(), ".swagger-ui") {
		t.Fatal("Swagger UI CSS content is unexpected")
	}
	if css.Header().Get("Cache-Control") != "public, max-age=3600" {
		t.Fatalf("Swagger UI CSS Cache-Control = %q", css.Header().Get("Cache-Control"))
	}

	bundle := swaggerRequest(t, router, options, http.MethodGet, "/docs/?asset=swagger-ui-bundle.js")
	if bundle.Code != http.StatusOK || !strings.HasPrefix(bundle.Header().Get("Content-Type"), "text/javascript") || bundle.Body.Len() < 1000 {
		t.Fatalf("Swagger UI bundle status=%d type=%q size=%d", bundle.Code, bundle.Header().Get("Content-Type"), bundle.Body.Len())
	}
	preset := swaggerRequest(t, router, options, http.MethodGet, "/docs/?asset=swagger-ui-standalone-preset.js")
	if preset.Code != http.StatusOK || !strings.HasPrefix(preset.Header().Get("Content-Type"), "text/javascript") || preset.Body.Len() < 1000 {
		t.Fatalf("Swagger UI preset status=%d type=%q size=%d", preset.Code, preset.Header().Get("Content-Type"), preset.Body.Len())
	}
	init := swaggerRequest(t, router, options, http.MethodGet, "/docs/?asset=initializer.js")
	if init.Code != http.StatusOK || !strings.HasPrefix(init.Header().Get("Content-Type"), "text/javascript") {
		t.Fatalf("Swagger UI initializer status=%d type=%q", init.Code, init.Header().Get("Content-Type"))
	}
	initBody := init.Body.String()
	for _, want := range []string{"SwaggerUIBundle", "SwaggerUIStandalonePreset", `url: "/custom/openapi.json?x=1\u0026y=2"`, `dom_id: "#swagger-ui"`} {
		if !strings.Contains(initBody, want) {
			t.Errorf("Swagger UI initializer missing %q:\n%s", want, initBody)
		}
	}

	head := swaggerRequest(t, router, options, http.MethodHead, "/docs/")
	if head.Code != http.StatusOK || head.Body.Len() != 0 {
		t.Fatalf("Swagger UI HEAD status=%d size=%d", head.Code, head.Body.Len())
	}
	post := swaggerRequest(t, router, options, http.MethodPost, "/docs/")
	if post.Code != http.StatusMethodNotAllowed || !strings.Contains(post.Header().Get("Allow"), "HEAD") {
		t.Fatalf("Swagger UI POST status=%d allow=%q", post.Code, post.Header().Get("Allow"))
	}
	missing := swaggerRequest(t, router, options, http.MethodGet, "/docs/?asset=missing.js")
	if missing.Code != http.StatusNotFound {
		t.Fatalf("unknown Swagger UI asset status = %d", missing.Code)
	}
}

func TestSwaggerUIDefaults(t *testing.T) {
	router := NewRouter("api")
	recorder := swaggerRequest(t, router, SwaggerUIOptions{Enabled: true}, http.MethodGet, "/docs/")
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d", recorder.Code)
	}
	body := recorder.Body.String()
	if !strings.Contains(body, `<title>Swagger UI</title>`) {
		t.Fatalf("default title missing: %s", body)
	}
	init := swaggerRequest(t, router, SwaggerUIOptions{Enabled: true}, http.MethodGet, "/docs/?asset=initializer.js")
	if !strings.Contains(init.Body.String(), `url: "/openapi.json"`) {
		t.Fatalf("default spec URL missing: %s", init.Body.String())
	}
}
