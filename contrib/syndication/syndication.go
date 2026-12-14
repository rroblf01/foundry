// Package syndication generates RSS 2.0 and Atom 1.0 feeds.
package syndication

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"net/http"
	"time"

	"github.com/rroblf01/foundry/v3/web"
)

// Item is one feed entry.
type Item struct {
	Title       string
	Link        string
	Description string
	GUID        string
	Author      string
	PubDate     time.Time
}

// Feed describes a syndication feed.
type Feed struct {
	Title       string
	Link        string
	Description string
	Language    string
	Updated     time.Time
	Items       []Item
}

// RSS renders an RSS 2.0 document.
func RSS(feed Feed) []byte {
	var buffer bytes.Buffer
	buffer.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n")
	buffer.WriteString(`<rss version="2.0"><channel>` + "\n")
	fmt.Fprintf(&buffer, "<title>%s</title>\n", escape(feed.Title))
	fmt.Fprintf(&buffer, "<link>%s</link>\n", escape(feed.Link))
	fmt.Fprintf(&buffer, "<description>%s</description>\n", escape(feed.Description))
	if feed.Language != "" {
		fmt.Fprintf(&buffer, "<language>%s</language>\n", escape(feed.Language))
	}
	if !feed.Updated.IsZero() {
		fmt.Fprintf(&buffer, "<lastBuildDate>%s</lastBuildDate>\n", feed.Updated.UTC().Format(time.RFC1123Z))
	}
	for _, item := range feed.Items {
		buffer.WriteString("<item>\n")
		fmt.Fprintf(&buffer, "  <title>%s</title>\n", escape(item.Title))
		fmt.Fprintf(&buffer, "  <link>%s</link>\n", escape(item.Link))
		fmt.Fprintf(&buffer, "  <description>%s</description>\n", escape(item.Description))
		guid := item.GUID
		if guid == "" {
			guid = item.Link
		}
		if guid != "" {
			fmt.Fprintf(&buffer, "  <guid>%s</guid>\n", escape(guid))
		}
		if item.Author != "" {
			fmt.Fprintf(&buffer, "  <author>%s</author>\n", escape(item.Author))
		}
		if !item.PubDate.IsZero() {
			fmt.Fprintf(&buffer, "  <pubDate>%s</pubDate>\n", item.PubDate.UTC().Format(time.RFC1123Z))
		}
		buffer.WriteString("</item>\n")
	}
	buffer.WriteString("</channel></rss>\n")
	return buffer.Bytes()
}

// Atom renders an Atom 1.0 document.
func Atom(feed Feed) []byte {
	var buffer bytes.Buffer
	buffer.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n")
	buffer.WriteString(`<feed xmlns="http://www.w3.org/2005/Atom">` + "\n")
	fmt.Fprintf(&buffer, "<title>%s</title>\n", escape(feed.Title))
	fmt.Fprintf(&buffer, "<id>%s</id>\n", escape(feed.Link))
	fmt.Fprintf(&buffer, `<link href="%s"/>`+"\n", escape(feed.Link))
	if feed.Description != "" {
		fmt.Fprintf(&buffer, "<subtitle>%s</subtitle>\n", escape(feed.Description))
	}
	updated := feed.Updated
	if updated.IsZero() {
		updated = time.Now().UTC()
	}
	fmt.Fprintf(&buffer, "<updated>%s</updated>\n", updated.UTC().Format(time.RFC3339))
	for _, item := range feed.Items {
		buffer.WriteString("<entry>\n")
		fmt.Fprintf(&buffer, "  <title>%s</title>\n", escape(item.Title))
		fmt.Fprintf(&buffer, "  <link href=\"%s\"/>\n", escape(item.Link))
		guid := item.GUID
		if guid == "" {
			guid = item.Link
		}
		fmt.Fprintf(&buffer, "  <id>%s</id>\n", escape(guid))
		if item.Author != "" {
			fmt.Fprintf(&buffer, "  <author><name>%s</name></author>\n", escape(item.Author))
		}
		if !item.PubDate.IsZero() {
			fmt.Fprintf(&buffer, "  <updated>%s</updated>\n", item.PubDate.UTC().Format(time.RFC3339))
		}
		if item.Description != "" {
			fmt.Fprintf(&buffer, "  <summary>%s</summary>\n", escape(item.Description))
		}
		buffer.WriteString("</entry>\n")
	}
	buffer.WriteString("</feed>\n")
	return buffer.Bytes()
}

// RSSHandler serves an RSS feed built per request.
func RSSHandler(build func(*web.Request) Feed) web.Handler {
	return func(w http.ResponseWriter, r *web.Request) {
		feed := Feed{}
		if build != nil {
			feed = build(r)
		}
		w.Header().Set("Content-Type", "application/rss+xml; charset=utf-8")
		_, _ = w.Write(RSS(feed))
	}
}

// AtomHandler serves an Atom feed built per request.
func AtomHandler(build func(*web.Request) Feed) web.Handler {
	return func(w http.ResponseWriter, r *web.Request) {
		feed := Feed{}
		if build != nil {
			feed = build(r)
		}
		w.Header().Set("Content-Type", "application/atom+xml; charset=utf-8")
		_, _ = w.Write(Atom(feed))
	}
}

func escape(value string) string {
	var buffer bytes.Buffer
	_ = xml.EscapeText(&buffer, []byte(value))
	return buffer.String()
}
