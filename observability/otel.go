// Package observability bridges Foundry middleware to OpenTelemetry's OTLP/
// HTTP JSON protocol without external dependencies.
package observability

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/rroblf01/foundry/v3/internal/buildinfo"
	"github.com/rroblf01/foundry/v3/middleware"
)

// HTTPClient is the subset of http.Client used by the exporter.
type HTTPClient interface {
	Do(*http.Request) (*http.Response, error)
}

// Exporter buffers spans and request metrics and flushes them to an OTLP/HTTP
// collector.
type Exporter struct {
	Endpoint    string
	ServiceName string
	Headers     map[string]string
	Client      HTTPClient
	Timeout     time.Duration

	mu        sync.Mutex
	started   time.Time
	spans     []spanData
	requests  map[metricKey]uint64
	durations map[metricKey]*histogram
}

type metricKey struct {
	Method string
	Path   string
	Status int
}

type spanData struct {
	TraceID      string
	SpanID       string
	ParentSpanID string
	Name         string
	Method       string
	Target       string
	Status       int
	Start        time.Time
	End          time.Time
}

type histogram struct {
	Count   uint64
	Sum     float64
	Buckets []uint64
}

var durationBounds = []float64{0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10}

// NewExporter returns an exporter with OTLP/HTTP defaults.
func NewExporter() *Exporter {
	return &Exporter{
		Endpoint:    "http://127.0.0.1:4318",
		ServiceName: "foundry",
		Timeout:     10 * time.Second,
		started:     time.Now().UTC(),
		requests:    make(map[metricKey]uint64),
		durations:   make(map[metricKey]*histogram),
	}
}

// Tracing returns the middleware hook that records server spans and W3C
// trace-context propagation.
func (e *Exporter) Tracing() middleware.Tracing {
	return middleware.Tracing{Start: e.StartSpan}
}

// Metrics returns the middleware hook that records request counts and latency.
func (e *Exporter) Metrics() middleware.Metrics {
	return middleware.Metrics{Observe: e.Observe}
}

// StartSpan implements middleware.Tracing.Start.
func (e *Exporter) StartSpan(ctx context.Context, r *http.Request) (context.Context, func(int)) {
	if e == nil {
		return ctx, func(int) {}
	}
	traceID, parentSpanID, flags := ParseTraceparent(r.Header.Get("Traceparent"))
	if traceID == "" {
		traceID = randomHex(16)
	}
	spanID := randomHex(8)
	spanCtx := traceContext{traceID: traceID, spanID: spanID, flags: flags}
	ctx = context.WithValue(ctx, traceContextKey{}, spanCtx)
	start := time.Now().UTC()
	return ctx, func(status int) {
		if e == nil {
			return
		}
		e.mu.Lock()
		e.spans = append(e.spans, spanData{
			TraceID: traceID, SpanID: spanID, ParentSpanID: parentSpanID,
			Name: r.Method + " " + r.URL.Path, Method: r.Method, Target: r.URL.Path,
			Status: status, Start: start, End: time.Now().UTC(),
		})
		e.mu.Unlock()
	}
}

// Observe implements middleware.Metrics.Observe.
func (e *Exporter) Observe(_ context.Context, method, path string, status int, duration time.Duration) {
	if e == nil {
		return
	}
	key := metricKey{Method: method, Path: path, Status: status}
	e.mu.Lock()
	e.requests[key]++
	hist := e.durations[key]
	if hist == nil {
		hist = &histogram{Buckets: make([]uint64, len(durationBounds)+1)}
		e.durations[key] = hist
	}
	hist.Count++
	seconds := duration.Seconds()
	hist.Sum += seconds
	bucket := len(durationBounds)
	for i, bound := range durationBounds {
		if seconds <= bound {
			bucket = i
			break
		}
	}
	hist.Buckets[bucket]++
	e.mu.Unlock()
}

// Flush sends buffered traces and metrics to the collector.
func (e *Exporter) Flush(ctx context.Context) error {
	if e == nil {
		return nil
	}
	e.mu.Lock()
	spans := append([]spanData(nil), e.spans...)
	requests := make(map[metricKey]uint64, len(e.requests))
	for key, value := range e.requests {
		requests[key] = value
	}
	durations := make(map[metricKey]*histogram, len(e.durations))
	for key, value := range e.durations {
		copied := *value
		copied.Buckets = append([]uint64(nil), value.Buckets...)
		durations[key] = &copied
	}
	e.mu.Unlock()
	if len(spans) == 0 && len(requests) == 0 && len(durations) == 0 {
		return nil
	}
	if len(spans) > 0 {
		if err := e.post(ctx, "/v1/traces", e.tracesPayload(spans)); err != nil {
			return err
		}
	}
	if len(requests) > 0 || len(durations) > 0 {
		if err := e.post(ctx, "/v1/metrics", e.metricsPayload(requests, durations)); err != nil {
			return err
		}
	}
	e.mu.Lock()
	e.spans = nil
	e.requests = make(map[metricKey]uint64)
	e.durations = make(map[metricKey]*histogram)
	e.mu.Unlock()
	return nil
}

func (e *Exporter) post(ctx context.Context, path string, payload any) error {
	data, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	endpoint := strings.TrimSuffix(e.Endpoint, "/") + path
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(data))
	if err != nil {
		return err
	}
	request.Header.Set("Content-Type", "application/json")
	for key, value := range e.Headers {
		request.Header.Set(key, value)
	}
	client := e.Client
	if client == nil {
		timeout := e.Timeout
		if timeout <= 0 {
			timeout = 10 * time.Second
		}
		client = &http.Client{Timeout: timeout}
	}
	response, err := client.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return fmt.Errorf("observability: OTLP %s returned %s", path, response.Status)
	}
	return nil
}

func (e *Exporter) tracesPayload(spans []spanData) map[string]any {
	items := make([]map[string]any, 0, len(spans))
	for _, span := range spans {
		statusCode := 1
		if span.Status >= 500 {
			statusCode = 2
		}
		item := map[string]any{
			"traceId":           span.TraceID,
			"spanId":            span.SpanID,
			"name":              span.Name,
			"kind":              2,
			"startTimeUnixNano": fmt.Sprint(span.Start.UnixNano()),
			"endTimeUnixNano":   fmt.Sprint(span.End.UnixNano()),
			"status":            map[string]any{"code": statusCode},
			"attributes": []map[string]any{
				stringAttribute("http.method", span.Method),
				stringAttribute("http.target", span.Target),
				intAttribute("http.status_code", int64(span.Status)),
			},
		}
		if span.ParentSpanID != "" {
			item["parentSpanId"] = span.ParentSpanID
		}
		items = append(items, item)
	}
	return map[string]any{"resourceSpans": []any{map[string]any{
		"resource":   e.resource(),
		"scopeSpans": []any{map[string]any{"scope": e.scope(), "spans": items}},
	}}}
}

func (e *Exporter) metricsPayload(requests map[metricKey]uint64, durations map[metricKey]*histogram) map[string]any {
	now := fmt.Sprint(time.Now().UTC().UnixNano())
	start := fmt.Sprint(e.started.UnixNano())
	var requestPoints []map[string]any
	for key, value := range requests {
		requestPoints = append(requestPoints, map[string]any{
			"attributes":        metricAttributes(key),
			"startTimeUnixNano": start,
			"timeUnixNano":      now,
			"asInt":             fmt.Sprint(value),
		})
	}
	var durationPoints []map[string]any
	for key, value := range durations {
		buckets := make([]string, len(value.Buckets))
		for i, count := range value.Buckets {
			buckets[i] = fmt.Sprint(count)
		}
		point := map[string]any{
			"attributes":        metricAttributes(key),
			"startTimeUnixNano": start,
			"timeUnixNano":      now,
			"count":             fmt.Sprint(value.Count),
			"sum":               value.Sum,
			"bucketCounts":      buckets,
			"explicitBounds":    durationBounds,
		}
		durationPoints = append(durationPoints, point)
	}
	metrics := []map[string]any{
		{
			"name": "foundry.http.server.requests",
			"unit": "1",
			"sum": map[string]any{
				"dataPoints":             requestPoints,
				"aggregationTemporality": 2,
				"isMonotonic":            true,
			},
		},
		{
			"name": "foundry.http.server.duration",
			"unit": "s",
			"histogram": map[string]any{
				"dataPoints":             durationPoints,
				"aggregationTemporality": 2,
			},
		},
	}
	return map[string]any{"resourceMetrics": []any{map[string]any{
		"resource":     e.resource(),
		"scopeMetrics": []any{map[string]any{"scope": e.scope(), "metrics": metrics}},
	}}}
}

func (e *Exporter) resource() map[string]any {
	service := e.ServiceName
	if service == "" {
		service = "foundry"
	}
	return map[string]any{"attributes": []map[string]any{
		stringAttribute("service.name", service),
		stringAttribute("telemetry.sdk.name", "foundry"),
		stringAttribute("telemetry.sdk.language", "go"),
	}}
}

func (e *Exporter) scope() map[string]any {
	return map[string]any{"name": "github.com/rroblf01/foundry/v3/observability", "version": buildinfo.Version}
}

func stringAttribute(key, value string) map[string]any {
	return map[string]any{"key": key, "value": map[string]any{"stringValue": value}}
}

func intAttribute(key string, value int64) map[string]any {
	return map[string]any{"key": key, "value": map[string]any{"intValue": fmt.Sprint(value)}}
}

func metricAttributes(key metricKey) []map[string]any {
	return []map[string]any{
		stringAttribute("http.method", key.Method),
		stringAttribute("http.route", key.Path),
		intAttribute("http.status_code", int64(key.Status)),
	}
}

type traceContext struct {
	traceID string
	spanID  string
	flags   string
}

type traceContextKey struct{}

// TraceparentFromContext returns the W3C traceparent for outbound requests.
func TraceparentFromContext(ctx context.Context) string {
	value, _ := ctx.Value(traceContextKey{}).(traceContext)
	if value.traceID == "" || value.spanID == "" {
		return ""
	}
	flags := value.flags
	if flags == "" {
		flags = "01"
	}
	return "00-" + value.traceID + "-" + value.spanID + "-" + flags
}

// ParseTraceparent parses a W3C traceparent header. Invalid values return
// empty trace and span IDs.
func ParseTraceparent(header string) (traceID, spanID, flags string) {
	parts := strings.Split(strings.TrimSpace(header), "-")
	if len(parts) != 4 || parts[0] != "00" || len(parts[1]) != 32 || len(parts[2]) != 16 {
		return "", "", ""
	}
	if !isHex(parts[1]) || !isHex(parts[2]) || len(parts[3]) != 2 || !isHex(parts[3]) {
		return "", "", ""
	}
	if strings.Trim(parts[1], "0") == "" || strings.Trim(parts[2], "0") == "" {
		return "", "", ""
	}
	return parts[1], parts[2], parts[3]
}

func isHex(value string) bool {
	_, err := hex.DecodeString(value)
	return err == nil
}

func randomHex(bytes int) string {
	raw := make([]byte, bytes)
	if _, err := rand.Read(raw); err != nil {
		return strings.Repeat("0", bytes*2)
	}
	return hex.EncodeToString(raw)
}
