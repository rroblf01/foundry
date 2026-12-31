// Package notfound lets a middleware answer the requests an application
// answers with 404, like the fallback middleware of Django's contrib apps.
package notfound

import (
	"bufio"
	"bytes"
	"net"
	"net/http"
)

// Fallback wraps next for GET and HEAD requests. When next answers 404,
// handle may write another response; if it returns false, without having
// written anything, the original 404 is sent.
func Fallback(next http.Handler, handle func(http.ResponseWriter, *http.Request) bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			next.ServeHTTP(w, r)
			return
		}
		held := &recorder{ResponseWriter: w}
		next.ServeHTTP(held, r)
		if held.notFound && !handle(w, r) {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write(held.body.Bytes())
		}
	})
}

// DropErrorHeaders removes the headers that describe the held back 404 body.
func DropErrorHeaders(header http.Header) {
	header.Del("Content-Type")
	header.Del("Content-Length")
	header.Del("X-Content-Type-Options")
}

// recorder holds back a 404 response and passes anything else through.
type recorder struct {
	http.ResponseWriter
	written  bool
	notFound bool
	body     bytes.Buffer
}

func (w *recorder) WriteHeader(status int) {
	if w.written {
		return
	}
	if status >= 100 && status < 200 {
		w.ResponseWriter.WriteHeader(status)
		return
	}
	w.written = true
	if status == http.StatusNotFound {
		w.notFound = true
		return
	}
	w.ResponseWriter.WriteHeader(status)
}

func (w *recorder) Write(data []byte) (int, error) {
	w.WriteHeader(http.StatusOK)
	if w.notFound {
		return w.body.Write(data)
	}
	return w.ResponseWriter.Write(data)
}

func (w *recorder) Flush() {
	w.WriteHeader(http.StatusOK)
	if flusher, ok := w.ResponseWriter.(http.Flusher); ok && !w.notFound {
		flusher.Flush()
	}
}

// Unwrap lets http.ResponseController reach the underlying writer.
func (w *recorder) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// Hijack keeps WebSocket upgrades working behind the middleware.
func (w *recorder) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	conn, buffer, err := http.NewResponseController(w.ResponseWriter).Hijack()
	if err == nil {
		w.written = true
	}
	return conn, buffer, err
}
