package api

import (
	"encoding/xml"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3/orm"
)

func TestViewSetFormatNegotiation(t *testing.T) {
	_ = apiDB(t)
	seedPosts(t, 2)
	router := NewRouter("api")
	if err := router.Register("posts", testViewSet(t)); err != nil {
		t.Fatal(err)
	}
	handler := router.URLs()

	// XML via query parameter.
	recorder := apiRequest(t, handler, http.MethodGet, "/api/posts/?format=xml", "")
	if recorder.Code != http.StatusOK {
		t.Fatalf("xml status = %d body=%s", recorder.Code, recorder.Body.String())
	}
	if contentType := recorder.Header().Get("Content-Type"); !strings.HasPrefix(contentType, "application/xml") {
		t.Fatalf("xml content type = %q", contentType)
	}
	var parsed struct {
		Count   int `xml:"count"`
		Results []struct {
			Title string `xml:"title"`
		} `xml:"results>item"`
	}
	if err := xml.Unmarshal(recorder.Body.Bytes(), &parsed); err != nil {
		t.Fatalf("decode xml %q: %v", recorder.Body.String(), err)
	}
	if parsed.Count != 2 || len(parsed.Results) != 2 {
		t.Fatalf("xml body = %s", recorder.Body.String())
	}

	// YAML via Accept header.
	request := httptest.NewRequest(http.MethodGet, "/api/posts/", nil)
	request.Header.Set("Accept", "application/yaml")
	yamlRecorder := httptest.NewRecorder()
	handler.ServeHTTP(yamlRecorder, request)
	if yamlRecorder.Code != http.StatusOK {
		t.Fatalf("yaml status = %d body=%s", yamlRecorder.Code, yamlRecorder.Body.String())
	}
	if contentType := yamlRecorder.Header().Get("Content-Type"); !strings.HasPrefix(contentType, "application/yaml") {
		t.Fatalf("yaml content type = %q", contentType)
	}
	if body := yamlRecorder.Body.String(); !strings.Contains(body, "count: 2") || !strings.Contains(body, "title: Post 1") {
		t.Fatalf("yaml body = %s", body)
	}

	// Browsable HTML API via browser Accept header.
	htmlRequest := httptest.NewRequest(http.MethodGet, "/api/posts/", nil)
	htmlRequest.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
	htmlRecorder := httptest.NewRecorder()
	handler.ServeHTTP(htmlRecorder, htmlRequest)
	if htmlRecorder.Code != http.StatusOK {
		t.Fatalf("html status = %d", htmlRecorder.Code)
	}
	if contentType := htmlRecorder.Header().Get("Content-Type"); !strings.HasPrefix(contentType, "text/html") {
		t.Fatalf("html content type = %q", contentType)
	}
	htmlBody := htmlRecorder.Body.String()
	for _, want := range []string{"Foundry API", "api-submit", "?format=xml", "?format=yaml", "Post 1"} {
		if !strings.Contains(htmlBody, want) {
			t.Fatalf("browsable HTML missing %q:\n%s", want, htmlBody)
		}
	}

	// Unsupported format is rejected.
	bad := apiRequest(t, handler, http.MethodGet, "/api/posts/?format=toml", "")
	if bad.Code != http.StatusBadRequest {
		t.Fatalf("unsupported format status = %d", bad.Code)
	}
}

func TestViewSetRestrictedRenderers(t *testing.T) {
	_ = apiDB(t)
	viewset := testViewSet(t)
	viewset.Renderers = []string{"json"}
	router := NewRouter("api")
	if err := router.Register("posts", viewset); err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodGet, "/api/posts/", nil)
	request.Header.Set("Accept", "text/html")
	recorder := httptest.NewRecorder()
	router.URLs().ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("restricted html status = %d body=%s", recorder.Code, recorder.Body.String())
	}
	if contentType := recorder.Header().Get("Content-Type"); !strings.HasPrefix(contentType, "application/json") {
		t.Fatalf("restricted content type = %q", contentType)
	}
	xmlBad := apiRequest(t, router.URLs(), http.MethodGet, "/api/posts/?format=xml", "")
	if xmlBad.Code != http.StatusBadRequest {
		t.Fatalf("restricted xml status = %d", xmlBad.Code)
	}
}

func TestViewSetXMLAndYAMLInput(t *testing.T) {
	_ = apiDB(t)
	author := seedAuthor(t)
	router := NewRouter("api")
	if err := router.Register("posts", testViewSet(t)); err != nil {
		t.Fatal(err)
	}
	handler := router.URLs()

	xmlBody := `<root><author>` + strconv.FormatInt(author.ID, 10) + `</author><title>From XML</title><body>XML body</body><published>true</published></root>`
	request := httptest.NewRequest(http.MethodPost, "/api/posts/", strings.NewReader(xmlBody))
	request.Header.Set("Content-Type", "application/xml")
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusCreated {
		t.Fatalf("xml create = %d body=%s", recorder.Code, recorder.Body.String())
	}
	items, err := orm.Objects[apiPost]().Filter("Title", "From XML").All(t.Context())
	if err != nil || len(items) != 1 || items[0].Body != "XML body" || !items[0].Published {
		t.Fatalf("xml created = %+v, %v", items, err)
	}

	yamlBody := "author: " + strconv.FormatInt(author.ID, 10) + "\ntitle: From YAML\nbody: YAML body\npublished: false\n"
	request = httptest.NewRequest(http.MethodPost, "/api/posts/", strings.NewReader(yamlBody))
	request.Header.Set("Content-Type", "application/yaml")
	recorder = httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusCreated {
		t.Fatalf("yaml create = %d body=%s", recorder.Code, recorder.Body.String())
	}
	items, err = orm.Objects[apiPost]().Filter("Title", "From YAML").All(t.Context())
	if err != nil || len(items) != 1 || items[0].Body != "YAML body" || items[0].Published {
		t.Fatalf("yaml created = %+v, %v", items, err)
	}
}
