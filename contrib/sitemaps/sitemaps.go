// Package sitemaps generates sitemap XML for Foundry applications.
package sitemaps

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/rroblf01/foundry/v3/web"
)

// MaxURLs is the protocol limit of URLs in one sitemap file.
const MaxURLs = 50000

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

// Handler serves a sitemap generated per request. Locations starting with "/"
// are made absolute with the request's host. Results over MaxURLs are split in
// pages selected with "?p=N"; use Routes to publish an index of them.
func Handler(build func(*web.Request) []URL) web.Handler {
	section := NewSection("", build)
	return func(w http.ResponseWriter, r *web.Request) {
		serveSection(w, r, section)
	}
}

// Section is one named sitemap, the counterpart of a Django Sitemap class.
// Count and Items let large sections load one page at a time; NewSection
// builds a section from a function returning every URL.
type Section struct {
	// Name identifies the section in "sitemap-<name>.xml".
	Name string
	// Limit is the number of URLs per page. Zero, or anything above MaxURLs,
	// selects MaxURLs.
	Limit int
	// Count returns the total number of URLs.
	Count func(*web.Request) (int, error)
	// Items returns at most limit URLs starting at offset.
	Items func(r *web.Request, offset, limit int) ([]URL, error)
	// LastMod optionally dates the section in the sitemap index.
	LastMod func(*web.Request) (time.Time, error)
}

// NewSection builds a section from a function returning all its URLs.
func NewSection(name string, build func(*web.Request) []URL) Section {
	all := func(r *web.Request) []URL {
		if build == nil {
			return nil
		}
		return build(r)
	}
	return Section{Name: name, Items: func(r *web.Request, offset, limit int) ([]URL, error) {
		entries := all(r)
		if offset >= len(entries) {
			return nil, nil
		}
		return entries[offset:min(offset+limit, len(entries))], nil
	}, Count: func(r *web.Request) (int, error) { return len(all(r)), nil }}
}

func (s Section) limit() int {
	if s.Limit <= 0 || s.Limit > MaxURLs {
		return MaxURLs
	}
	return s.Limit
}

func (s Section) pages(r *web.Request) (int, error) {
	if s.Count == nil {
		return 1, nil
	}
	count, err := s.Count(r)
	if err != nil {
		return 0, err
	}
	return max(1, (count+s.limit()-1)/s.limit()), nil
}

// Routes serves "sitemap.xml", the sitemap index, and "sitemap-<name>.xml" for
// each section, like Django's sitemaps index and sitemap views. Mount it with
// web.Include. It panics on a section without a unique name or without Items.
func Routes(sections ...Section) *web.Router {
	byName := make(map[string]Section, len(sections))
	for _, section := range sections {
		if _, exists := byName[section.Name]; exists || section.Name == "" || section.Items == nil {
			panic(fmt.Sprintf("sitemaps: section %q needs a unique name and Items", section.Name))
		}
		byName[section.Name] = section
	}
	index := func(w http.ResponseWriter, r *web.Request) {
		base := strings.TrimSuffix(r.URL.Path, "sitemap.xml")
		var buffer bytes.Buffer
		buffer.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n")
		buffer.WriteString(`<sitemapindex xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">` + "\n")
		for _, section := range sections {
			pages, err := section.pages(r)
			if err != nil {
				web.ServerError(w, r, err)
				return
			}
			var lastMod time.Time
			if section.LastMod != nil {
				if lastMod, err = section.LastMod(r); err != nil {
					web.ServerError(w, r, err)
					return
				}
			}
			for page := 1; page <= pages; page++ {
				location := absolute(r, base+"sitemap-"+url.PathEscape(section.Name)+".xml")
				if page > 1 {
					location += "?p=" + strconv.Itoa(page)
				}
				fmt.Fprintf(&buffer, "  <sitemap>\n    <loc>%s</loc>\n", escape(location))
				if !lastMod.IsZero() {
					fmt.Fprintf(&buffer, "    <lastmod>%s</lastmod>\n", lastMod.UTC().Format(time.RFC3339))
				}
				buffer.WriteString("  </sitemap>\n")
			}
		}
		buffer.WriteString("</sitemapindex>\n")
		writeXML(w, buffer.Bytes())
	}
	return web.Patterns(
		web.Path("sitemap.xml", index, "sitemap_index"),
		web.Path("sitemap-<section>.xml", func(w http.ResponseWriter, r *web.Request) {
			section, ok := byName[r.Param("section")]
			if !ok {
				web.NotFound(w, r)
				return
			}
			serveSection(w, r, section)
		}, "sitemap_section"),
	)
}

func serveSection(w http.ResponseWriter, r *web.Request, section Section) {
	page := 1
	if raw := r.URL.Query().Get("p"); raw != "" {
		number, err := strconv.Atoi(raw)
		if err != nil || number < 1 {
			web.NotFound(w, r)
			return
		}
		page = number
	}
	if page > 1 {
		pages, err := section.pages(r)
		if err != nil {
			web.ServerError(w, r, err)
			return
		}
		if page > pages {
			web.NotFound(w, r)
			return
		}
	}
	items, err := section.Items(r, (page-1)*section.limit(), section.limit())
	if err != nil {
		web.ServerError(w, r, err)
		return
	}
	entries := make([]URL, len(items))
	for i, entry := range items {
		entry.Loc = absolute(r, entry.Loc)
		entries[i] = entry
	}
	writeXML(w, XML(entries))
}

func writeXML(w http.ResponseWriter, body []byte) {
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	_, _ = w.Write(body)
}

// absolute completes a root-relative location with the request's origin.
func absolute(r *web.Request, location string) string {
	if !strings.HasPrefix(location, "/") || strings.HasPrefix(location, "//") {
		return location
	}
	scheme := "http"
	if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		scheme = "https"
	}
	return scheme + "://" + r.Host + location
}

func escape(value string) string {
	var buffer bytes.Buffer
	_ = xml.EscapeText(&buffer, []byte(value))
	return buffer.String()
}
