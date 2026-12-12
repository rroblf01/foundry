package middleware

import (
	"context"
	"net/http"
	"time"
)

// Metrics records one observation per request. Applications can adapt it to
// Prometheus, OpenTelemetry or any other metrics backend.
type Metrics struct {
	Observe func(ctx context.Context, method, path string, status int, duration time.Duration)
	Skip    func(*http.Request) bool
}

func (m Metrics) Process(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if m.Observe == nil {
			next.ServeHTTP(w, r)
			return
		}
		if m.Skip != nil && m.Skip(r) {
			next.ServeHTTP(w, r)
			return
		}
		start := time.Now()
		writer := &statusWriter{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(writer, r)
		m.Observe(r.Context(), r.Method, r.URL.Path, writer.status, time.Since(start))
	})
}
