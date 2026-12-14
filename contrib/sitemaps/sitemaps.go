// Package sitemaps generates sitemap XML for Foundry applications.
package sitemaps

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"net/http"
	"time"

	"github.com/rroblf01/foundry/v3/web"
)

// URL is one sitemap entry.
type URL struct {
	Loc        string
	LastMod    time.Time
	ChangeFreq string
	Priority   float64
}

// XML renders a sitemap urlset.
func XML(entries []URL) []byte {
	var buffer bytes.Buffer
	buffer.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n")
	buffer.WriteString(`<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">` + "\n")
	for _, entry := range entries {
		buffer.WriteString("  <url>\n")
		fmt.Fprintf(&buffer, "    <loc>%s</loc>\n", escape(entry.Loc))
		if !entry.LastMod.IsZero() {
			fmt.Fprintf(&buffer, "    <lastmod>%s</lastmod>\n", entry.LastMod.UTC().Format(time.RFC3339))
		}
		if entry.ChangeFreq != "" {
			fmt.Fprintf(&buffer, "    <changefreq>%s</changefreq>\n", escape(entry.ChangeFreq))
		}
		if entry.Priority > 0 {
			fmt.Fprintf(&buffer, "    <priority>%.1f</priority>\n", entry.Priority)
		}
		buffer.WriteString("  </url>\n")
	}
	buffer.WriteString("</urlset>\n")
	return buffer.Bytes()
}

// Handler serves a sitemap generated per request.
func Handler(build func(*web.Request) []URL) web.Handler {
	return func(w http.ResponseWriter, r *web.Request) {
		if build == nil {
			build = func(*web.Request) []URL { return nil }
		}
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		_, _ = w.Write(XML(build(r)))
	}
}

func escape(value string) string {
	var buffer bytes.Buffer
	_ = xml.EscapeText(&buffer, []byte(value))
	return buffer.String()
}
