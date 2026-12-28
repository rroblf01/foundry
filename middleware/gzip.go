package middleware

import (
	"compress/gzip"
	"io"
	"net/http"
	"strconv"
	"strings"
)

// GZip compresses eligible HTTP responses with gzip. Responses are compressed
// only for clients that advertise gzip support, for compressible content types,
// and when the response does not opt out with Content-Encoding or an
// unsupported status. Streaming responses (SSE/WebSocket upgrades) are passed
// through untouched so Flush and Hijack keep working.
type GZip struct {
	// MinLength skips responses whose declared Content-Length is below this
	// threshold. Zero selects 512 bytes.
	MinLength int
	// Level is the gzip compression level. Zero uses gzip.DefaultCompression.
	Level int
	// Exclude optionally opts individual requests out of compression.
	Exclude func(*http.Request) bool
	// PoolSize bounds how many gzip writers are retained for reuse. Zero uses
	// a small default; a negative value disables pooling.
	PoolSize int
}

// GZipMiddleware is an alias using Django's middleware name.
type GZipMiddleware = GZip

// Process implements conf.Middleware.
func (g GZip) Process(next http.Handler) http.Handler {
	minLength := g.MinLength
	if minLength <= 0 {
		minLength = 512
	}
	level := g.Level
	if level == 0 {
		level = gzip.DefaultCompression
	}
	poolSize := g.writerPoolSize()
	var pool chan *gzip.Writer
	if poolSize > 0 {
		pool = make(chan *gzip.Writer, poolSize)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead || !acceptsGZip(r.Header.Get("Accept-Encoding")) ||
			isUpgradeOrStream(r) || (g.Exclude != nil && g.Exclude(r)) {
			next.ServeHTTP(w, r)
			return
		}
		gw := &gzipResponseWriter{
			ResponseWriter: w,
			status:         http.StatusOK,
			level:          level,
			minLength:      minLength,
			pool:           pool,
		}
		next.ServeHTTP(gw, r)
		gw.close()
	})
}

const defaultGZipPoolSize = 8

func (g GZip) writerPoolSize() int {
	if g.PoolSize == 0 {
		return defaultGZipPoolSize
	}
	return g.PoolSize
}

type gzipResponseWriter struct {
	http.ResponseWriter
	gz          *gzip.Writer
	status      int
	level       int
	minLength   int
	decided     bool
	compress    bool
	wroteHeader bool
	finished    bool
	pool        chan *gzip.Writer
}

func (w *gzipResponseWriter) WriteHeader(status int) {
	if w.wroteHeader || w.finished {
		return
	}
	w.status = status
	if status < 200 || status == http.StatusNoContent || status == http.StatusNotModified {
		w.decided = true
		w.compress = false
		w.writeUnderlyingHeader()
	}
}

func (w *gzipResponseWriter) Write(p []byte) (int, error) {
	if w.finished {
		return 0, http.ErrBodyNotAllowed
	}
	if !w.decided {
		w.decide(p)
	}
	if !w.compress {
		if !w.wroteHeader {
			w.writeUnderlyingHeader()
		}
		return w.ResponseWriter.Write(p)
	}
	if !w.wroteHeader {
		w.writeUnderlyingHeader()
	}
	return w.gz.Write(p)
}

func (w *gzipResponseWriter) decide(sample []byte) {
	w.decided = true
	header := w.Header()
	if header.Get("Content-Encoding") != "" || header.Get("Content-Range") != "" {
		w.compress = false
		return
	}
	if w.status < 200 || w.status == http.StatusNoContent || w.status == http.StatusNotModified {
		w.compress = false
		return
	}
	if header.Get("Content-Type") == "" && len(sample) > 0 {
		header.Set("Content-Type", http.DetectContentType(sample))
	}
	if !compressibleContentType(header.Get("Content-Type")) {
		w.compress = false
		return
	}
	if raw := header.Get("Content-Length"); raw != "" {
		if length, err := strconv.Atoi(raw); err != nil || length < w.minLength {
			w.compress = false
			return
		}
	}
	var gz *gzip.Writer
	if w.pool != nil {
		select {
		case gz = <-w.pool:
			gz.Reset(w.ResponseWriter)
		default:
		}
	}
	if gz == nil {
		var err error
		gz, err = gzip.NewWriterLevel(w.ResponseWriter, w.level)
		if err != nil {
			w.compress = false
			return
		}
	}
	w.gz = gz
	w.compress = true
	header.Del("Content-Length")
	header.Set("Content-Encoding", "gzip")
	header.Add("Vary", "Accept-Encoding")
}

func (w *gzipResponseWriter) writeUnderlyingHeader() {
	if w.wroteHeader {
		return
	}
	if w.status == 0 {
		w.status = http.StatusOK
	}
	w.ResponseWriter.WriteHeader(w.status)
	w.wroteHeader = true
}

func (w *gzipResponseWriter) Flush() {
	if w.finished {
		return
	}
	if !w.decided {
		w.decide(nil)
	}
	if w.compress {
		if !w.wroteHeader {
			w.writeUnderlyingHeader()
		}
		_ = w.gz.Flush()
	}
	if flusher, ok := w.ResponseWriter.(http.Flusher); ok {
		if !w.wroteHeader {
			w.writeUnderlyingHeader()
		}
		flusher.Flush()
	}
}

func (w *gzipResponseWriter) close() {
	if w.finished {
		return
	}
	w.finished = true
	if w.decided && w.compress && w.gz != nil {
		_ = w.gz.Close()
		if w.pool != nil {
			w.gz.Reset(io.Discard)
			select {
			case w.pool <- w.gz:
			default:
			}
		}
		w.gz = nil
	}
	if !w.wroteHeader {
		w.writeUnderlyingHeader()
	}
}

// Unwrap lets http.ResponseController reach the underlying writer.
func (w *gzipResponseWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func acceptsGZip(header string) bool {
	for _, part := range strings.Split(header, ",") {
		fields := strings.Split(part, ";")
		encoding := strings.TrimSpace(strings.ToLower(fields[0]))
		if encoding != "gzip" && encoding != "*" {
			continue
		}
		quality := 1.0
		for _, param := range fields[1:] {
			key, value, ok := strings.Cut(strings.TrimSpace(param), "=")
			if !ok || !strings.EqualFold(strings.TrimSpace(key), "q") {
				continue
			}
			if parsed, err := strconv.ParseFloat(strings.TrimSpace(value), 64); err == nil {
				quality = parsed
			}
		}
		if quality > 0 {
			return true
		}
	}
	return false
}

func compressibleContentType(contentType string) bool {
	contentType = strings.ToLower(strings.TrimSpace(strings.Split(contentType, ";")[0]))
	if contentType == "" {
		return true
	}
	if strings.HasPrefix(contentType, "text/") {
		return true
	}
	switch contentType {
	case "application/json", "application/javascript", "application/x-javascript",
		"application/xml", "application/xhtml+xml", "application/rss+xml", "application/atom+xml",
		"application/x-www-form-urlencoded", "application/wasm", "image/svg+xml":
		return true
	}
	return strings.HasSuffix(contentType, "+json") || strings.HasSuffix(contentType, "+xml")
}

func isUpgradeOrStream(r *http.Request) bool {
	if strings.Contains(strings.ToLower(r.Header.Get("Connection")), "upgrade") ||
		strings.Contains(strings.ToLower(r.Header.Get("Upgrade")), "websocket") ||
		strings.HasPrefix(strings.TrimSpace(strings.ToLower(r.Header.Get("Accept"))), "text/event-stream") {
		return true
	}
	return false
}
