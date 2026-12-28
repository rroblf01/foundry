package observability

import (
	"context"
	"encoding/json"
	"github.com/rroblf01/foundry/v3/cache"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

type capturedRequest struct {
	path    string
	headers http.Header
	payload map[string]any
}

func captureServer(t *testing.T, status int) (*httptest.Server, func() []capturedRequest) {
	t.Helper()
	var mu sync.Mutex
	var captured []capturedRequest
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload map[string]any
		_ = json.NewDecoder(r.Body).Decode(&payload)
		mu.Lock()
		captured = append(captured, capturedRequest{path: r.URL.Path, headers: r.Header.Clone(), payload: payload})
		mu.Unlock()
		w.WriteHeader(status)
	}))
	t.Cleanup(server.Close)
	return server, func() []capturedRequest {
		mu.Lock()
		defer mu.Unlock()
		return append([]capturedRequest(nil), captured...)
	}
}

func findSpan(t *testing.T, payload map[string]any) map[string]any {
	t.Helper()
	resourceSpans, ok := payload["resourceSpans"].([]any)
	if !ok || len(resourceSpans) == 0 {
		t.Fatalf("missing resourceSpans: %+v", payload)
	}
	scopeSpans := resourceSpans[0].(map[string]any)["scopeSpans"].([]any)
	spans := scopeSpans[0].(map[string]any)["spans"].([]any)
	if len(spans) != 1 {
		t.Fatalf("spans = %+v", spans)
	}
	return spans[0].(map[string]any)
}

func TestTraceAndMetricsExport(t *testing.T) {
	server, captured := captureServer(t, http.StatusOK)
	exporter := NewExporter()
	exporter.Endpoint = server.URL
	exporter.ServiceName = "test-service"
	exporter.Headers = map[string]string{"X-Token": "secret"}
	handler := exporter.Tracing().Process(exporter.Metrics().Process(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if TraceparentFromContext(r.Context()) == "" {
			t.Error("traceparent missing from context")
		}
		w.WriteHeader(http.StatusInternalServerError)
	})))
	request := httptest.NewRequest(http.MethodGet, "/hello?x=1", nil)
	request.Header.Set("Traceparent", "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01")
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d", recorder.Code)
	}
	if err := exporter.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	requests := captured()
	if len(requests) != 2 {
		t.Fatalf("requests = %d", len(requests))
	}
	traces := requests[0]
	if traces.path != "/v1/traces" || traces.headers.Get("Content-Type") != "application/json" || traces.headers.Get("X-Token") != "secret" {
		t.Fatalf("trace request = %+v", traces)
	}
	span := findSpan(t, traces.payload)
	if span["traceId"] != "4bf92f3577b34da6a3ce929d0e0e4736" || span["parentSpanId"] != "00f067aa0ba902b7" {
		t.Fatalf("span = %+v", span)
	}
	if span["name"] != "GET /hello" || span["kind"] != float64(2) {
		t.Fatalf("span = %+v", span)
	}
	status := span["status"].(map[string]any)
	if status["code"] != float64(2) {
		t.Fatalf("status = %+v", status)
	}
	attributes := span["attributes"].([]any)
	if len(attributes) != 3 {
		t.Fatalf("attributes = %+v", attributes)
	}

	metrics := requests[1]
	if metrics.path != "/v1/metrics" {
		t.Fatalf("metrics request = %+v", metrics)
	}
	resourceMetrics := metrics.payload["resourceMetrics"].([]any)
	scopeMetrics := resourceMetrics[0].(map[string]any)["scopeMetrics"].([]any)
	metricList := scopeMetrics[0].(map[string]any)["metrics"].([]any)
	if len(metricList) != 2 {
		t.Fatalf("metrics = %+v", metricList)
	}
	sum := metricList[0].(map[string]any)["sum"].(map[string]any)
	points := sum["dataPoints"].([]any)
	if len(points) != 1 {
		t.Fatalf("sum points = %+v", points)
	}
	point := points[0].(map[string]any)
	if point["asInt"] != "1" {
		t.Fatalf("sum = %+v", point)
	}
	attributes = point["attributes"].([]any)
	values := map[string]string{}
	for _, item := range attributes {
		attribute := item.(map[string]any)
		value := attribute["value"].(map[string]any)
		if text, ok := value["stringValue"].(string); ok {
			values[attribute["key"].(string)] = text
		} else if number, ok := value["intValue"].(string); ok {
			values[attribute["key"].(string)] = number
		}
	}
	if values["http.method"] != "GET" || values["http.route"] != "/hello" {
		t.Fatalf("attributes = %+v", values)
	}
	histogram := metricList[1].(map[string]any)["histogram"].(map[string]any)
	histPoints := histogram["dataPoints"].([]any)
	if len(histPoints) != 1 || histPoints[0].(map[string]any)["count"] != "1" {
		t.Fatalf("histogram = %+v", histPoints)
	}
	buckets := histPoints[0].(map[string]any)["bucketCounts"].([]any)
	if len(buckets) != len(durationBounds)+1 {
		t.Fatalf("bucket count = %d", len(buckets))
	}
}

func TestTraceparent(t *testing.T) {
	trace, span, flags := ParseTraceparent("00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01")
	if trace != "4bf92f3577b34da6a3ce929d0e0e4736" || span != "00f067aa0ba902b7" || flags != "01" {
		t.Fatalf("parsed = %q %q %q", trace, span, flags)
	}
	for _, invalid := range []string{
		"", "invalid", "00-00000000000000000000000000000000-00f067aa0ba902b7-01",
		"00-4bf92f3577b34da6a3ce929d0e0e4736-0000000000000000-01",
		"01-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01",
		"00-zzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzz-00f067aa0ba902b7-01",
	} {
		if trace, span, _ := ParseTraceparent(invalid); trace != "" || span != "" {
			t.Errorf("invalid %q parsed as %q/%q", invalid, trace, span)
		}
	}
	exporter := NewExporter()
	ctx, finish := exporter.StartSpan(context.Background(), httptest.NewRequest(http.MethodGet, "/x", nil))
	finish(200)
	if value := TraceparentFromContext(ctx); !strings.HasPrefix(value, "00-") || len(value) != 55 {
		t.Fatalf("traceparent = %q", value)
	}
}

func TestFlushRetainsOnError(t *testing.T) {
	server, captured := captureServer(t, http.StatusServiceUnavailable)
	exporter := NewExporter()
	exporter.Endpoint = server.URL
	exporter.Metrics().Observe(context.Background(), "GET", "/", 200, time.Millisecond)
	if err := exporter.Flush(context.Background()); err == nil {
		t.Fatal("expected flush error")
	}
	if len(captured()) != 1 {
		t.Fatalf("captured = %d", len(captured()))
	}
	server.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) })
	if err := exporter.Flush(context.Background()); err != nil {
		t.Fatalf("retry = %v", err)
	}
}

func TestExporterInternalCacheAndPoolMetrics(t *testing.T) {
	server, captured := captureServer(t, http.StatusOK)
	exporter := NewExporter()
	exporter.Endpoint = server.URL
	backend := cache.NewLocMemCache("")
	backend.MaxBytes = 128
	ctx := context.Background()
	_ = backend.Set(ctx, "key", strings.Repeat("x", 40), time.Minute)
	pool := postgresPoolStatsProvider{}
	pool.stats.MaxOpenConns = 10
	pool.stats.Open = 3
	pool.stats.Idle = 1
	pool.stats.InUse = 2
	pool.stats.WaitCount = 5
	pool.stats.WaitDuration = 250 * time.Millisecond
	exporter.Caches = map[string]any{"l1": backend}
	exporter.Databases = map[string]any{"default": pool}
	if err := exporter.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	requests := captured()
	if len(requests) != 1 || requests[0].path != "/v1/metrics" {
		t.Fatalf("requests = %+v", requests)
	}
	resourceMetrics := requests[0].payload["resourceMetrics"].([]any)
	scopeMetrics := resourceMetrics[0].(map[string]any)["scopeMetrics"].([]any)
	metricList := scopeMetrics[0].(map[string]any)["metrics"].([]any)
	gauges := map[string]map[string]any{}
	for _, item := range metricList {
		metric := item.(map[string]any)
		name, _ := metric["name"].(string)
		if gauge, ok := metric["gauge"].(map[string]any); ok {
			gauges[name] = gauge
		}
	}
	for _, name := range []string{
		"foundry.cache.entries", "foundry.cache.bytes", "foundry.cache.evictions",
		"foundry.db.pool.wait_count", "foundry.db.pool.wait_duration",
		"foundry.db.pool.in_use", "foundry.db.pool.idle", "foundry.db.pool.max_open",
	} {
		if gauges[name] == nil {
			t.Fatalf("missing gauge %s in %+v", name, gauges)
		}
	}
	points := gauges["foundry.cache.bytes"]["dataPoints"].([]any)
	point := points[0].(map[string]any)
	if point["asInt"] == nil {
		t.Fatalf("cache bytes point = %+v", point)
	}
	attrs := point["attributes"].([]any)
	attr := attrs[0].(map[string]any)
	if attr["key"] != "cache.name" {
		t.Fatalf("cache attributes = %+v", attrs)
	}
	dbPoints := gauges["foundry.db.pool.wait_count"]["dataPoints"].([]any)
	if dbPoints[0].(map[string]any)["asInt"] != "5" {
		t.Fatalf("wait count points = %+v", dbPoints)
	}
	waitDuration := gauges["foundry.db.pool.wait_duration"]["dataPoints"].([]any)
	if waitDuration[0].(map[string]any)["asDouble"] != 0.25 {
		t.Fatalf("wait duration points = %+v", waitDuration)
	}
}
