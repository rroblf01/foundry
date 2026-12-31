package sitemaps

import (
	"encoding/xml"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v3/web"
)

func TestSitemapXML(t *testing.T) {
	entries := []URL{
		{Loc: "https://example.com/", LastMod: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC), ChangeFreq: "daily", Priority: 1.0},
		{Loc: "https://example.com/a&b", Priority: 0.5},
	}
	data := XML(entries)
	var document struct {
		URLs []struct {
			Loc        string `xml:"loc"`
			LastMod    string `xml:"lastmod"`
			ChangeFreq string `xml:"changefreq"`
			Priority   string `xml:"priority"`
		} `xml:"url"`
	}
	if err := xml.Unmarshal(data, &document); err != nil {
		t.Fatalf("unmarshal %q: %v", data, err)
	}
	if len(document.URLs) != 2 || document.URLs[0].Loc != entries[0].Loc || document.URLs[0].ChangeFreq != "daily" || document.URLs[1].Loc != "https://example.com/a&b" {
		t.Fatalf("document = %+v", document)
	}
	if !strings.Contains(string(data), "http://www.sitemaps.org/schemas/sitemap/0.9") {
		t.Fatal("missing namespace")
	}
	handler := Handler(func(*web.Request) []URL { return entries })
	recorder := httptest.NewRecorder()
	handler(recorder, &web.Request{Request: httptest.NewRequest(http.MethodGet, "/sitemap.xml", nil), Params: map[string]string{}})
	if recorder.Code != http.StatusOK || !strings.HasPrefix(recorder.Header().Get("Content-Type"), "application/xml") {
		t.Fatalf("response = %d %q", recorder.Code, recorder.Header().Get("Content-Type"))
	}
}

func TestRoutesIndexAndPagination(t *testing.T) {
	items := func(*web.Request) []URL {
		return []URL{{Loc: "/a"}, {Loc: "/b"}, {Loc: "https://other.example/c"}}
	}
	posts := NewSection("posts", items)
	posts.Limit = 2
	posts.LastMod = func(*web.Request) (time.Time, error) { return time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC), nil }
	router := web.Include("seo/", Routes(posts, NewSection("empty", nil)))
	get := func(target string) (int, string) {
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, target, nil))
		return recorder.Code, recorder.Body.String()
	}

	code, body := get("/seo/sitemap.xml")
	for _, want := range []string{
		"<sitemapindex", "<loc>http://example.com/seo/sitemap-posts.xml</loc>",
		"<loc>http://example.com/seo/sitemap-posts.xml?p=2</loc>",
		"<loc>http://example.com/seo/sitemap-empty.xml</loc>", "<lastmod>2026-01-02T00:00:00Z</lastmod>",
	} {
		if code != http.StatusOK || !strings.Contains(body, want) {
			t.Fatalf("index = %d, missing %q in %s", code, want, body)
		}
	}

	_, first := get("/seo/sitemap-posts.xml")
	if !strings.Contains(first, "<loc>http://example.com/a</loc>") || strings.Contains(first, "other.example") {
		t.Fatalf("page 1 = %s", first)
	}
	_, second := get("/seo/sitemap-posts.xml?p=2")
	if !strings.Contains(second, "<loc>https://other.example/c</loc>") || strings.Contains(second, "/a</loc>") {
		t.Fatalf("page 2 = %s", second)
	}
	if code, _ := get("/seo/sitemap-empty.xml"); code != http.StatusOK {
		t.Fatalf("empty section = %d", code)
	}
	for _, target := range []string{"/seo/sitemap-posts.xml?p=3", "/seo/sitemap-posts.xml?p=0", "/seo/sitemap-posts.xml?p=x", "/seo/sitemap-none.xml"} {
		if code, _ := get(target); code != http.StatusNotFound {
			t.Errorf("%s = %d, want 404", target, code)
		}
	}
}

func TestHandlerSplitsOverTheProtocolLimit(t *testing.T) {
	handler := Handler(func(*web.Request) []URL { return make([]URL, MaxURLs+1) })
	for target, want := range map[string]int{"/sitemap.xml": MaxURLs, "/sitemap.xml?p=2": 1} {
		recorder := httptest.NewRecorder()
		handler(recorder, &web.Request{Request: httptest.NewRequest(http.MethodGet, target, nil), Params: map[string]string{}})
		if got := strings.Count(recorder.Body.String(), "<url>"); got != want {
			t.Errorf("%s has %d urls, want %d", target, got, want)
		}
	}
}
