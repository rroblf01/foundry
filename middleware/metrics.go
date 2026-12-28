package middleware

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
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

// MetricsRegistry is a small in-process counter registry with a Prometheus
// text exposition handler.
type MetricsRegistry struct {
	mu       sync.Mutex
	requests map[string]uint64
}

// NewMetricsRegistry returns an empty registry.
func NewMetricsRegistry() *MetricsRegistry {
	return &MetricsRegistry{requests: make(map[string]uint64)}
}

// Observe implements the Metrics hook.
func (r *MetricsRegistry) Observe(_ context.Context, method, path string, status int, _ time.Duration) {
	if r == nil {
		return
	}
	key := method + "\x1f" + path + "\x1f" + strconv.Itoa(status)
	r.mu.Lock()
	if r.requests == nil {
		r.requests = make(map[string]uint64)
	}
	r.requests[key]++
	r.mu.Unlock()
}

// Stats returns a snapshot of request counters keyed by method, path and status.
func (r *MetricsRegistry) Stats() map[string]uint64 {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make(map[string]uint64, len(r.requests))
	for key, value := range r.requests {
		out[key] = value
	}
	return out
}

// Handler returns a Prometheus text exposition endpoint.
func (r *MetricsRegistry) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; version=0.0.4")
		r.mu.Lock()
		keys := make([]string, 0, len(r.requests))
		for key := range r.requests {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		fmt.Fprintln(w, "# HELP foundry_http_requests_total Total HTTP requests.")
		fmt.Fprintln(w, "# TYPE foundry_http_requests_total counter")
		for _, key := range keys {
			parts := strings.Split(key, "\x1f")
			if len(parts) != 3 {
				continue
			}
			fmt.Fprintf(w, "foundry_http_requests_total{method=\"%s\",path=\"%s\",status=\"%s\"} %d\n",
				escapeMetricLabel(parts[0]), escapeMetricLabel(parts[1]), escapeMetricLabel(parts[2]),
				r.requests[key])
		}
		r.mu.Unlock()
	})
}

func escapeMetricLabel(value string) string {
	value = strings.ReplaceAll(value, `\`, `\\`)
	value = strings.ReplaceAll(value, `"`, `\"`)
	return strings.ReplaceAll(value, "\n", `\n`)
}
