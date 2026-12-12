package middleware

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestRequestIDAndAccessLog(t *testing.T) {
	var buffer bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&buffer, &slog.HandlerOptions{Level: slog.LevelInfo}))
	var seenID string
	handler := RequestID{}.Process(AccessLog{Logger: logger}.Process(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenID = RequestIDFromContext(r.Context())
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte("ok"))
	})))
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/hello", nil)
	request.Header.Set("X-Request-ID", "abc123")
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusCreated || recorder.Header().Get("X-Request-ID") != "abc123" {
		t.Fatalf("response = %d, id = %q", recorder.Code, recorder.Header().Get("X-Request-ID"))
	}
	if seenID != "abc123" {
		t.Fatalf("context id = %q", seenID)
	}
	logged := buffer.String()
	for _, want := range []string{"http request", "path=/hello", "status=201", "request_id=abc123"} {
		if !strings.Contains(logged, want) {
			t.Errorf("log missing %q: %s", want, logged)
		}
	}
}

func TestRequestIDGeneratesWhenMissing(t *testing.T) {
	handler := RequestID{}.Process(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if RequestIDFromContext(r.Context()) == "" {
			t.Error("missing generated request id")
		}
	}))
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/", nil))
	if id := recorder.Header().Get("X-Request-ID"); len(id) != 32 {
		t.Fatalf("generated id = %q", id)
	}
}

func TestMetricsMiddleware(t *testing.T) {
	var method, path string
	var status int
	var duration time.Duration
	handler := Metrics{Observe: func(_ context.Context, gotMethod, gotPath string, gotStatus int, gotDuration time.Duration) {
		method, path, status, duration = gotMethod, gotPath, gotStatus, gotDuration
	}}.Process(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusAccepted)
	}))
	handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/metrics", nil))
	if method != http.MethodPost || path != "/metrics" || status != http.StatusAccepted || duration < 0 {
		t.Fatalf("metrics = %q %q %d %v", method, path, status, duration)
	}
}

func TestRecoverer(t *testing.T) {
	var logged any
	handler := Recoverer{Log: func(_ *http.Request, value any) { logged = value }}.Process(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		panic("boom")
	}))
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/", nil))
	if recorder.Code != http.StatusInternalServerError || logged != "boom" {
		t.Fatalf("recoverer = %d, %v", recorder.Code, logged)
	}
}

func TestTracingMiddleware(t *testing.T) {
	var finished int
	handler := Tracing{Start: func(ctx context.Context, r *http.Request) (context.Context, func(int)) {
		return context.WithValue(ctx, requestIDKey{}, "trace"), func(status int) { finished = status }
	}}.Process(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if RequestIDFromContext(r.Context()) != "trace" {
			t.Error("trace context missing")
		}
		w.WriteHeader(http.StatusTeapot)
	}))
	handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
	if finished != http.StatusTeapot {
		t.Fatalf("finished = %d", finished)
	}
}

func TestMetricsRegistryExporter(t *testing.T) {
	registry := NewMetricsRegistry()
	handler := Metrics{Observe: registry.Observe}.Process(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/missing" {
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/ok", nil))
	handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/ok", nil))
	handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/missing", nil))
	recorder := httptest.NewRecorder()
	registry.Handler().ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	body := recorder.Body.String()
	for _, want := range []string{
		`foundry_http_requests_total{method="GET",path="/ok",status="200"} 2`,
		`foundry_http_requests_total{method="GET",path="/missing",status="404"} 1`,
		"# TYPE foundry_http_requests_total counter",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("metrics missing %q:\n%s", want, body)
		}
	}
}
