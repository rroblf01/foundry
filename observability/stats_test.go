package observability

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v3/cache"
	"github.com/rroblf01/foundry/v3/middleware"
)

type testProviderStats struct {
	Value int `json:"value"`
}

type testProvider struct{ value int }

func (p testProvider) Stats() testProviderStats { return testProviderStats{Value: p.value} }

func TestStatsHandler(t *testing.T) {
	backend := cache.NewLocMemCache("")
	_ = backend.Set(context.Background(), "a", "1", time.Minute)
	_, _ = backend.Get(context.Background(), "a")
	_, _ = backend.Get(context.Background(), "missing")
	metrics := middleware.NewMetricsRegistry()
	metrics.Observe(context.Background(), "GET", "/x", 200, time.Millisecond)

	handler := StatsHandler(StatsOptions{
		Databases: map[string]any{"default": testProvider{value: 7}},
		Caches:    map[string]any{"default": backend},
		Metrics:   map[string]any{"http": metrics},
		Extra:     map[string]func() any{"custom": func() any { return map[string]string{"ok": "yes"} }},
	})
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/debug/stats", nil))
	if rec.Code != http.StatusOK || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("status=%d headers=%v", rec.Code, rec.Header())
	}
	var snapshot StatsSnapshot
	if err := json.Unmarshal(rec.Body.Bytes(), &snapshot); err != nil {
		t.Fatal(err)
	}
	if snapshot.Runtime.Goroutines <= 0 || snapshot.Runtime.HeapAlloc == 0 || snapshot.Runtime.Version == "" {
		t.Fatalf("runtime stats = %+v", snapshot.Runtime)
	}
	if snapshot.Databases["default"]["value"] != float64(7) {
		t.Fatalf("db stats = %+v", snapshot.Databases)
	}
	if snapshot.Caches["default"]["entries"] != float64(1) || snapshot.Caches["default"]["hits"] != float64(1) || snapshot.Caches["default"]["misses"] != float64(1) {
		t.Fatalf("cache stats = %+v", snapshot.Caches)
	}
	if snapshot.Metrics["http"] == nil || len(snapshot.Metrics["http"]) != 1 {
		t.Fatalf("metrics = %+v", snapshot.Metrics)
	}
	if snapshot.Extra["custom"] == nil {
		t.Fatalf("extra = %+v", snapshot.Extra)
	}

	denied := StatsHandler(StatsOptions{Authorize: func(*http.Request) bool { return false }})
	rec = httptest.NewRecorder()
	denied.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/debug/stats", nil))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("unauthorized status = %d", rec.Code)
	}
	headRec := httptest.NewRecorder()
	handler.ServeHTTP(headRec, httptest.NewRequest(http.MethodHead, "/debug/stats", nil))
	if headRec.Code != http.StatusOK || headRec.Body.Len() != 0 {
		t.Fatalf("HEAD status=%d body=%d", headRec.Code, headRec.Body.Len())
	}
	postRec := httptest.NewRecorder()
	handler.ServeHTTP(postRec, httptest.NewRequest(http.MethodPost, "/debug/stats", nil))
	if postRec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST status = %d", postRec.Code)
	}
}
