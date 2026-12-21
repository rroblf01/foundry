package middleware

import (
	"bytes"
	"net/http"
	"strings"
)

// Common applies common URL normalizations similar to Django's
// CommonMiddleware: when a GET/HEAD request without a trailing slash would
// otherwise return 404, it redirects permanently to the slash-terminated URL,
// preserving the query string. Optionally it can also prepend "www." to a bare
// host.
type Common struct {
	// DisableAppendSlash turns off APPEND_SLASH behaviour.
	DisableAppendSlash bool
	// PrependWWW redirects GET/HEAD requests whose host does not start with
	// "www." to the same host with the prefix. Localhost and IP literals are
	// left alone.
	PrependWWW bool
}

// CommonMiddleware is an alias using Django's middleware name.
type CommonMiddleware = Common

// Process implements conf.Middleware.
func (c Common) Process(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if c.PrependWWW && (r.Method == http.MethodGet || r.Method == http.MethodHead) &&
			shouldPrependWWW(r.Host) {
			target := requestScheme(r) + "://www." + r.Host + r.URL.RequestURI()
			http.Redirect(w, r, target, http.StatusMovedPermanently)
			return
		}
		if c.DisableAppendSlash || (r.Method != http.MethodGet && r.Method != http.MethodHead) ||
			r.URL.Path == "" || strings.HasSuffix(r.URL.Path, "/") {
			next.ServeHTTP(w, r)
			return
		}
		// Only buffer slash-less safe requests so a 404 can be converted into
		// the canonical slash redirect without copying normal streaming calls.
		recorder := &bufferedHTTPResponse{header: make(http.Header), status: http.StatusOK}
		next.ServeHTTP(recorder, r)
		target := r.URL.Path + "/"
		if r.URL.RawQuery != "" {
			target += "?" + r.URL.RawQuery
		}
		if recorder.status == http.StatusNotFound {
			http.Redirect(w, r, target, http.StatusMovedPermanently)
			return
		}
		if (recorder.status == http.StatusMovedPermanently || recorder.status == http.StatusFound ||
			recorder.status == http.StatusTemporaryRedirect || recorder.status == http.StatusPermanentRedirect) &&
			recorder.header.Get("Location") == target {
			for key, values := range recorder.header {
				w.Header()[key] = append([]string(nil), values...)
			}
			w.Header().Del("Content-Type")
			w.Header().Del("Content-Length")
			w.WriteHeader(http.StatusMovedPermanently)
			return
		}
		for key, values := range recorder.header {
			w.Header()[key] = append([]string(nil), values...)
		}
		w.WriteHeader(recorder.status)
		if r.Method != http.MethodHead && recorder.body.Len() > 0 {
			_, _ = w.Write(recorder.body.Bytes())
		}
	})
}

type bufferedHTTPResponse struct {
	header http.Header
	status int
	body   bytes.Buffer
}

func (b *bufferedHTTPResponse) Header() http.Header { return b.header }
func (b *bufferedHTTPResponse) WriteHeader(status int) {
	b.status = status
}
func (b *bufferedHTTPResponse) Write(p []byte) (int, error) { return b.body.Write(p) }

func requestScheme(r *http.Request) string {
	if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		return "https"
	}
	return "http"
}

func shouldPrependWWW(host string) bool {
	hostname := host
	if index := strings.LastIndex(hostname, ":"); index > 0 && !strings.Contains(hostname[index:], "]") {
		hostname = hostname[:index]
	}
	hostname = strings.ToLower(strings.TrimSpace(hostname))
	if hostname == "" || hostname == "localhost" || strings.HasPrefix(hostname, "www.") ||
		strings.HasSuffix(hostname, ".localhost") || hostname[0] == '[' {
		return false
	}
	for _, r := range hostname {
		if r == '.' {
			continue
		}
		if r < '0' || r > '9' {
			return true
		}
	}
	return false
}
