package api

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v3/web"
)

func TestJWTRejectsAlgorithmConfusionAndMalformedTokens(t *testing.T) {
	auth := &JWTAuth{Secret: []byte("test-secret"), Issuer: "security-test", TTL: time.Minute}
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"none","typ":"JWT"}`))
	payload := base64.RawURLEncoding.EncodeToString([]byte(`{"sub":"admin","iss":"security-test","exp":9999999999}`))
	cases := []string{
		header + "." + payload + ".",
		base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"HS512","typ":"JWT"}`)) + "." + payload + ".",
		"not-a-token",
		"a.b",
		"a.b.c.d",
		"!!!.!!!.!!!",
	}
	for _, token := range cases {
		if _, err := auth.Verify(token); err == nil {
			t.Errorf("malformed/forged token accepted: %q", token)
		}
	}
	valid, err := auth.Issue("admin", nil)
	if err != nil {
		t.Fatal(err)
	}
	parts := strings.Split(valid, ".")
	if len(parts) != 3 {
		t.Fatalf("issued token parts = %d", len(parts))
	}
	tamperedPayload := base64.RawURLEncoding.EncodeToString([]byte(`{"sub":"root","iss":"security-test","exp":9999999999}`))
	if _, err := auth.Verify(parts[0] + "." + tamperedPayload + "." + parts[2]); err == nil {
		t.Fatal("tampered payload accepted")
	}
	if _, err := auth.Verify(valid + "x"); err == nil {
		t.Fatal("extra signature bytes accepted")
	}
}

func TestOpenAPISecuritySurface(t *testing.T) {
	_ = apiDB(t)
	viewset := testViewSet(t)
	viewset.Authenticator = &JWTAuth{Secret: []byte("secret"), TTL: time.Minute}
	router := NewRouter("api")
	if err := router.Register("posts", viewset); err != nil {
		t.Fatal(err)
	}
	document := router.OpenAPI(OpenAPIOptions{
		Title:       "Security <script>alert(1)</script>",
		Version:     "1.0.0",
		Description: "</script><script>alert(2)</script>",
	})
	paths, ok := document["paths"].(map[string]any)
	if !ok {
		t.Fatal("paths missing")
	}
	if len(paths) != 2 || paths["/api/posts/"] == nil || paths["/api/posts/{id}/"] == nil {
		t.Fatalf("unexpected OpenAPI paths = %v", paths)
	}
	for path := range paths {
		if strings.Contains(path, "admin") || strings.Contains(path, "accounts") {
			t.Fatalf("internal path exposed in OpenAPI: %q", path)
		}
	}
	components := document["components"].(map[string]any)
	if components["securitySchemes"] == nil {
		t.Fatal("protected route has no security scheme")
	}
	handler := router.OpenAPIHandler(OpenAPIOptions{
		Title:   "Security <script>alert(1)</script>",
		Version: "1.0.0",
	})
	recorder := apiRequest(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handler(w, &web.Request{Request: r, Params: map[string]string{}})
	}), http.MethodGet, "/openapi.json", "")
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d", recorder.Code)
	}
	if contentType := recorder.Header().Get("Content-Type"); !strings.HasPrefix(contentType, "application/json") {
		t.Fatalf("Content-Type = %q", contentType)
	}
	if recorder.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatal("missing nosniff on OpenAPI response")
	}
	if strings.Contains(recorder.Body.String(), "<script>") {
		t.Fatalf("OpenAPI response contains unescaped script tag: %s", recorder.Body.String())
	}
	var decoded map[string]any
	if err := json.Unmarshal(recorder.Body.Bytes(), &decoded); err != nil {
		t.Fatalf("OpenAPI response is not valid JSON: %v", err)
	}
}

func TestViewSetRejectsInjectedFiltersAndOrdering(t *testing.T) {
	_ = apiDB(t)
	seedPosts(t, 1)
	viewset := testViewSet(t)
	viewset.FilterFields = []string{"Views"}
	router := NewRouter("api")
	if err := router.Register("posts", viewset); err != nil {
		t.Fatal(err)
	}
	handler := router.URLs()
	for _, query := range []string{
		"ordering=" + url.QueryEscape("id;DROP TABLE api_posts"),
		"ordering=" + url.QueryEscape("-id,evil"),
		"page_size=" + url.QueryEscape("1 OR 1=1"),
		"views=" + url.QueryEscape("1 OR 1=1"),
	} {
		recorder := apiRequest(t, handler, http.MethodGet, "/api/posts/?"+query, "")
		if recorder.Code != http.StatusBadRequest {
			t.Errorf("query %q status = %d, want 400", query, recorder.Code)
		}
	}
	recorder := apiRequest(t, handler, http.MethodGet, "/api/posts/?search="+url.QueryEscape("' OR 1=1 --")+"&ordering=-id", "")
	if recorder.Code != http.StatusOK {
		t.Fatalf("search with quotes status = %d", recorder.Code)
	}
	var response struct {
		Count   int              `json:"count"`
		Results []map[string]any `json:"results"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if response.Count != 0 || len(response.Results) != 0 {
		t.Fatalf("SQLi search leaked rows: %+v", response)
	}
	// The table and route are still intact after all attempts.
	if recorder := apiRequest(t, handler, http.MethodGet, "/api/posts/", ""); recorder.Code != http.StatusOK {
		t.Fatalf("API unavailable after injection attempts: %d", recorder.Code)
	}
}

func TestViewSetRejectsDeeplyNestedXMLAndYAML(t *testing.T) {
	_ = apiDB(t)
	router := NewRouter("api")
	if err := router.Register("posts", testViewSet(t)); err != nil {
		t.Fatal(err)
	}
	handler := router.URLs()

	xmlBody := strings.Repeat("<a>", 80) + "1" + strings.Repeat("</a>", 80)
	request := httptest.NewRequest(http.MethodPost, "/api/posts/", strings.NewReader(xmlBody))
	request.Header.Set("Content-Type", "application/xml")
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("deep XML status = %d body=%s", recorder.Code, recorder.Body.String())
	}

	var yaml strings.Builder
	for i := 0; i < 140; i++ {
		yaml.WriteString(strings.Repeat("  ", i))
		yaml.WriteString("a:\n")
	}
	yaml.WriteString(strings.Repeat("  ", 140))
	yaml.WriteString("value: 1\n")
	request = httptest.NewRequest(http.MethodPost, "/api/posts/", strings.NewReader(yaml.String()))
	request.Header.Set("Content-Type", "application/yaml")
	recorder = httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("deep YAML status = %d body=%s", recorder.Code, recorder.Body.String())
	}
}
