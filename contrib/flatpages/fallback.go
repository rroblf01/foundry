package flatpages

import (
	"bytes"
	"net/http"

	"github.com/rroblf01/foundry/v3/web"
)

// FallbackMiddleware serves a flat page when the application answers 404 to a
// GET or HEAD request, like Django's FlatpageFallbackMiddleware, so no
// catch-all route is needed. Place it after the authentication middleware so
// that LoginRequired pages see the user. A nil lookup selects DefaultLookup.
func FallbackMiddleware(lookup Lookup) func(http.Handler) http.Handler {
	if lookup == nil {
		lookup = DefaultLookup
	}
	view := View(lookup)
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet && r.Method != http.MethodHead {
				next.ServeHTTP(w, r)
				return
			}
			recorder := &notFoundRecorder{ResponseWriter: w}
			next.ServeHTTP(recorder, r)
			if !recorder.notFound {
				return
			}
			// A failed lookup keeps the application's own 404 page.
			if page, err := lookup(r.Context(), r.URL.Path); err != nil || page == nil {
				w.WriteHeader(http.StatusNotFound)
				_, _ = w.Write(recorder.body.Bytes())
				return
			}
			w.Header().Del("Content-Type")
			w.Header().Del("Content-Length")
			w.Header().Del("X-Content-Type-Options")
			view(w, &web.Request{Request: r, Params: map[string]string{}})
		})
	}
}

// notFoundRecorder holds back a 404 response and passes anything else through.
type notFoundRecorder struct {
	http.ResponseWriter
	written  bool
	notFound bool
	body     bytes.Buffer
}

func (w *notFoundRecorder) WriteHeader(status int) {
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

func (w *notFoundRecorder) Write(data []byte) (int, error) {
	w.WriteHeader(http.StatusOK)
	if w.notFound {
		return w.body.Write(data)
	}
	return w.ResponseWriter.Write(data)
}

func (w *notFoundRecorder) Flush() {
	w.WriteHeader(http.StatusOK)
	if flusher, ok := w.ResponseWriter.(http.Flusher); ok && !w.notFound {
		flusher.Flush()
	}
}

// Unwrap lets http.ResponseController reach the underlying writer.
func (w *notFoundRecorder) Unwrap() http.ResponseWriter { return w.ResponseWriter }
