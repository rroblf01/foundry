package middleware

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Conditional adds ETag validation and handles conditional GET/HEAD requests.
// It computes a strong ETag from the response body when the handler did not
// set one, honours If-None-Match and If-Modified-Since, and returns 304 Not
// Modified with an empty body when the client's cached representation is
// still valid.
type Conditional struct {
	// DisableETag stops automatic ETag generation. Existing ETag headers are
	// still validated.
	DisableETag bool
	// MaxBuffer caps the response body buffered to compute an ETag. Zero
	// selects 4 MiB. Larger responses are streamed without an automatic ETag.
	MaxBuffer int
}

// ConditionalGetMiddleware is an alias using Django's middleware name.
type ConditionalGetMiddleware = Conditional

// Process implements conf.Middleware.
func (c Conditional) Process(next http.Handler) http.Handler {
	maxBuffer := c.MaxBuffer
	if maxBuffer <= 0 {
		maxBuffer = 4 << 20
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if (r.Method != http.MethodGet && r.Method != http.MethodHead) || isUpgradeOrStream(r) {
			next.ServeHTTP(w, r)
			return
		}
		cw := &conditionalResponseWriter{
			ResponseWriter: w,
			status:         http.StatusOK,
			maxBuffer:      maxBuffer,
		}
		next.ServeHTTP(cw, r)
		cw.finish(r, c.DisableETag)
	})
}

type conditionalResponseWriter struct {
	http.ResponseWriter
	status      int
	body        bytes.Buffer
	maxBuffer   int
	streaming   bool
	wroteHeader bool
}

func (w *conditionalResponseWriter) WriteHeader(status int) {
	if w.wroteHeader || w.streaming {
		return
	}
	w.status = status
}

func (w *conditionalResponseWriter) Write(p []byte) (int, error) {
	if w.streaming {
		return w.ResponseWriter.Write(p)
	}
	if w.body.Len()+len(p) > w.maxBuffer {
		w.startStreaming()
		return w.ResponseWriter.Write(p)
	}
	return w.body.Write(p)
}

func (w *conditionalResponseWriter) Flush() {
	if !w.streaming {
		w.startStreaming()
	}
	if flusher, ok := w.ResponseWriter.(http.Flusher); ok {
		flusher.Flush()
	}
}

func (w *conditionalResponseWriter) startStreaming() {
	if w.streaming {
		return
	}
	w.streaming = true
	if !w.wroteHeader {
		w.ResponseWriter.WriteHeader(w.status)
		w.wroteHeader = true
	}
	if w.body.Len() > 0 {
		_, _ = w.ResponseWriter.Write(w.body.Bytes())
		w.body.Reset()
	}
}

func (w *conditionalResponseWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w *conditionalResponseWriter) finish(r *http.Request, disableETag bool) {
	if w.streaming {
		return
	}
	header := w.Header()
	body := w.body.Bytes()
	if !disableETag && header.Get("ETag") == "" && r.Method == http.MethodGet && len(body) > 0 {
		sum := sha256.Sum256(body)
		header.Set("ETag", `"`+hex.EncodeToString(sum[:])+`"`)
	}
	notModified := false
	if etag := header.Get("ETag"); etag != "" && r.Method == http.MethodGet {
		if matchesIfNoneMatch(r.Header.Get("If-None-Match"), etag) {
			notModified = true
		}
	}
	if !notModified && r.Header.Get("If-None-Match") == "" && r.Header.Get("If-Modified-Since") != "" {
		if lastModified := header.Get("Last-Modified"); lastModified != "" {
			if modified, err := http.ParseTime(lastModified); err == nil {
				if since, err := http.ParseTime(r.Header.Get("If-Modified-Since")); err == nil {
					modified = modified.Truncate(time.Second)
					since = since.Truncate(time.Second)
					if !modified.After(since) {
						notModified = true
					}
				}
			}
		}
	}
	if notModified && (w.status == http.StatusOK || w.status == 0) {
		header.Del("Content-Length")
		header.Del("Content-Type")
		w.ResponseWriter.WriteHeader(http.StatusNotModified)
		w.wroteHeader = true
		return
	}
	if w.status == http.StatusNoContent || w.status == http.StatusNotModified || w.status < 200 {
		header.Del("Content-Length")
		w.ResponseWriter.WriteHeader(w.status)
		w.wroteHeader = true
		return
	}
	if header.Get("Content-Length") == "" {
		header.Set("Content-Length", strconv.Itoa(len(body)))
	}
	w.ResponseWriter.WriteHeader(w.status)
	w.wroteHeader = true
	if r.Method != http.MethodHead && len(body) > 0 {
		_, _ = w.ResponseWriter.Write(body)
	}
}

func matchesIfNoneMatch(header, etag string) bool {
	header = strings.TrimSpace(header)
	if header == "" {
		return false
	}
	if header == "*" {
		return true
	}
	target := strings.TrimPrefix(strings.TrimSpace(etag), "W/")
	for _, candidate := range strings.Split(header, ",") {
		candidate = strings.TrimSpace(candidate)
		if candidate == "*" {
			return true
		}
		if strings.TrimPrefix(candidate, "W/") == target {
			return true
		}
	}
	return false
}
