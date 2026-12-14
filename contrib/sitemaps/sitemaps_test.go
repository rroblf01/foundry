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
