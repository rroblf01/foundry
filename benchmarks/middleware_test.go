package benchmarks

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/rroblf01/foundry/v3/middleware"
	"github.com/rroblf01/foundry/v3/sessions"
	"github.com/rroblf01/foundry/v3/web"
)

type benchResponseWriter struct {
	header http.Header
	status int
	body   int
}

func (w *benchResponseWriter) Header() http.Header    { return w.header }
func (w *benchResponseWriter) WriteHeader(status int) { w.status = status }
func (w *benchResponseWriter) Write(data []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	w.body += len(data)
	return len(data), nil
}

func benchmarkMiddlewareChain() http.Handler {
	var handler http.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte("<html><body>ok</body></html>"))
	})
	manager := sessions.NewCookieManager("benchmark-secret-key-that-is-long-enough-32")
	registry := middleware.NewMetricsRegistry()
	handler = web.WithRequestState(handler)
	handler = middleware.Authentication{}.Process(handler)
	handler = middleware.Messages{}.Process(handler)
	handler = middleware.CSRF{}.Process(handler)
	handler = middleware.Session{Manager: manager}.Process(handler)
	handler = middleware.Metrics{Observe: registry.Observe}.Process(handler)
	handler = middleware.AccessLog{Logger: slog.New(slog.NewTextHandler(discardWriter{}, nil))}.Process(handler)
	handler = middleware.RequestID{}.Process(handler)
	handler = middleware.Security{}.Process(handler)
	return handler
}

type discardWriter struct{}

func (discardWriter) Write(p []byte) (int, error) { return len(p), nil }

func BenchmarkMiddlewareAnonymousGET(b *testing.B) {
	handler := benchmarkMiddlewareChain()
	request := httptest.NewRequest(http.MethodGet, "http://example.com/catalog/", nil)
	writer := &benchResponseWriter{header: make(http.Header)}
	handler.ServeHTTP(writer, request)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		for key := range writer.header {
			delete(writer.header, key)
		}
		writer.status = 0
		writer.body = 0
		handler.ServeHTTP(writer, request)
	}
}

func BenchmarkMiddlewareAnonymousGETWithCookie(b *testing.B) {
	handler := benchmarkMiddlewareChain()
	request := httptest.NewRequest(http.MethodGet, "http://example.com/catalog/", nil)
	request.Header.Set("Cookie", "csrftoken=abcdefghijklmnopqrstuvwxyz012345")
	writer := &benchResponseWriter{header: make(http.Header)}
	handler.ServeHTTP(writer, request)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		for key := range writer.header {
			delete(writer.header, key)
		}
		writer.status = 0
		writer.body = 0
		handler.ServeHTTP(writer, request)
	}
}
