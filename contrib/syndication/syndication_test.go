package syndication

import (
	"encoding/xml"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v3/web"
)

func sampleFeed() Feed {
	now := time.Date(2026, 5, 6, 7, 8, 9, 0, time.UTC)
	return Feed{
		Title: "Example & Co", Link: "https://example.com/", Description: "News",
		Language: "en", Updated: now,
		Items: []Item{{Title: "First", Link: "https://example.com/1", Description: "Hello", GUID: "1", Author: "ada", PubDate: now}},
	}
}

func TestRSSAndAtom(t *testing.T) {
	feed := sampleFeed()
	rss := RSS(feed)
	var rssDocument struct {
		Channel struct {
			Title string `xml:"title"`
			Items []struct {
				Title string `xml:"title"`
				Link  string `xml:"link"`
			} `xml:"item"`
		} `xml:"channel"`
	}
	if err := xml.Unmarshal(rss, &rssDocument); err != nil {
		t.Fatalf("rss unmarshal: %v\n%s", err, rss)
	}
	if rssDocument.Channel.Title != feed.Title || len(rssDocument.Channel.Items) != 1 || rssDocument.Channel.Items[0].Title != "First" {
		t.Fatalf("rss = %+v", rssDocument)
	}
	atom := Atom(feed)
	var atomDocument struct {
		Title   string `xml:"title"`
		Entries []struct {
			Title string `xml:"title"`
			ID    string `xml:"id"`
		} `xml:"entry"`
	}
	if err := xml.Unmarshal(atom, &atomDocument); err != nil {
		t.Fatalf("atom unmarshal: %v\n%s", err, atom)
	}
	if atomDocument.Title != feed.Title || len(atomDocument.Entries) != 1 || atomDocument.Entries[0].ID != "1" {
		t.Fatalf("atom = %+v", atomDocument)
	}
	if !strings.Contains(string(rss), "Example &amp; Co") {
		t.Fatalf("rss did not escape: %s", rss)
	}
	for name, handler := range map[string]web.Handler{
		"rss":  RSSHandler(func(*web.Request) Feed { return feed }),
		"atom": AtomHandler(func(*web.Request) Feed { return feed }),
	} {
		recorder := httptest.NewRecorder()
		handler(recorder, &web.Request{Request: httptest.NewRequest(http.MethodGet, "/feed/", nil), Params: map[string]string{}})
		if recorder.Code != http.StatusOK || !strings.Contains(recorder.Header().Get("Content-Type"), "xml") {
			t.Fatalf("%s response = %d %q", name, recorder.Code, recorder.Header().Get("Content-Type"))
		}
	}
}
