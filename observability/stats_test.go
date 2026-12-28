package observability

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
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

type postgresPoolStatsProvider struct {
	stats struct {
		MaxOpenConns int           `json:"maxOpen"`
		Open         int           `json:"open"`
		Idle         int           `json:"idle"`
		InUse        int           `json:"inUse"`
		AcquireCount int64         `json:"acquireCount"`
		WaitCount    int64         `json:"waitCount"`
		WaitDuration time.Duration `json:"waitDuration"`
		PoolTimeouts int64         `json:"poolTimeouts"`
	}
}

func (p postgresPoolStatsProvider) Stats() any { return p.stats }

func TestStatsCacheMemoryAndPoolWaitMetrics(t *testing.T) {
	backend := cache.NewLocMemCache("")
	backend.MaxBytes = 64
	ctx := context.Background()
	if err := backend.Set(ctx, "small", strings.Repeat("a", 30), time.Minute); err != nil {
		t.Fatal(err)
	}
	if err := backend.Set(ctx, "large", strings.Repeat("b", 50), time.Minute); err != nil {
		t.Fatal(err)
	}
	_, _ = backend.Get(ctx, "missing")
	pool := postgresPoolStatsProvider{}
	pool.stats.MaxOpenConns = 10
	pool.stats.Open = 4
	pool.stats.Idle = 2
	pool.stats.InUse = 2
	pool.stats.WaitCount = 7
	pool.stats.WaitDuration = 250 * time.Millisecond
	pool.stats.AcquireCount = 21

	handler := StatsHandler(StatsOptions{
		Databases: map[string]any{"default": pool},
		Caches:    map[string]any{"default": backend},
	})
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/stats", nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d", recorder.Code)
	}
	var snapshot StatsSnapshot
	if err := json.Unmarshal(recorder.Body.Bytes(), &snapshot); err != nil {
		t.Fatal(err)
	}
	cacheStats := snapshot.Caches["default"]
	if cacheStats["bytes"] == nil || cacheStats["entries"] == nil || cacheStats["evictions"] == nil {
		t.Fatalf("cache stats missing byte fields: %+v", cacheStats)
	}
	if cacheStats["bytes"].(float64) <= 0 || cacheStats["evictions"].(float64) < 1 {
		t.Fatalf("cache stats = %+v", cacheStats)
	}
	dbStats := snapshot.Databases["default"]
	if dbStats["waitCount"] != float64(7) || dbStats["waitDuration"] != float64(250*time.Millisecond) ||
		dbStats["inUse"] != float64(2) || dbStats["idle"] != float64(2) || dbStats["maxOpen"] != float64(10) {
		t.Fatalf("pool stats = %+v", dbStats)
	}

	// Empty/zero providers still produce a valid snapshot with zero values.
	empty := CollectStats(StatsOptions{Databases: map[string]any{"zero": postgresPoolStatsProvider{}}})
	if empty.Databases["zero"]["waitCount"] != float64(0) || empty.Databases["zero"]["waitDuration"] != float64(0) {
		t.Fatalf("zero pool stats = %+v", empty.Databases)
	}
	noProviders := CollectStats(StatsOptions{})
	if noProviders.Databases != nil || noProviders.Caches != nil {
		t.Fatalf("empty snapshot has providers: %+v", noProviders)
	}

	// Concurrent snapshots and cache updates are race-free.
	var wg sync.WaitGroup
	options := StatsOptions{Caches: map[string]any{"default": backend}, Databases: map[string]any{"default": pool}}
	for i := 0; i < 8; i++ {
		wg.Add(2)
		go func(i int) {
			defer wg.Done()
			for j := 0; j < 20; j++ {
				_ = backend.Set(ctx, fmt.Sprintf("k%d", i), strings.Repeat("x", j+1), time.Minute)
			}
		}(i)
		go func() {
			defer wg.Done()
			for j := 0; j < 20; j++ {
				snapshot := CollectStats(options)
				if snapshot.Caches["default"] == nil {
					t.Errorf("missing cache snapshot")
					return
				}
			}
		}()
	}
	wg.Wait()
}
