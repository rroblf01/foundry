package middleware

import (
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v3/cache"
)

func TestRateLimitConcurrentSharedCacheAndMemory(t *testing.T) {
	clock := &fakeClock{current: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
	shared := cache.NewLocMemCache("ratelimit-load")
	const limit = 100
	handler1 := (&RateLimit{Limit: limit, Window: time.Minute, Now: clock.Now, Cache: shared}).Process(
		http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }))
	handler2 := (&RateLimit{Limit: limit, Window: time.Minute, Now: clock.Now, Cache: shared}).Process(
		http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }))
	const total = 400
	var allowed, blocked, unexpected atomic.Int64
	var wg sync.WaitGroup
	for i := 0; i < total; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			handler := handler1
			if i%2 == 1 {
				handler = handler2
			}
			response := rateLimitRequest(handler, "192.0.2.10:1234", "/", nil)
			switch response.Code {
			case http.StatusOK:
				allowed.Add(1)
			case http.StatusTooManyRequests:
				blocked.Add(1)
			default:
				unexpected.Add(1)
			}
		}(i)
	}
	wg.Wait()
	if unexpected.Load() != 0 || allowed.Load() != limit || blocked.Load() != total-limit {
		t.Fatalf("shared rate limit allowed=%d blocked=%d unexpected=%d", allowed.Load(), blocked.Load(), unexpected.Load())
	}

	const memoryTotal = 300
	memoryLimit := 75
	memoryHandler := (&RateLimit{Limit: memoryLimit, Window: time.Minute, Now: clock.Now}).Process(
		http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }))
	allowed.Store(0)
	blocked.Store(0)
	for i := 0; i < memoryTotal; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			response := rateLimitRequest(memoryHandler, "192.0.2.11:1234", "/", nil)
			switch response.Code {
			case http.StatusOK:
				allowed.Add(1)
			case http.StatusTooManyRequests:
				blocked.Add(1)
			default:
				unexpected.Add(1)
			}
		}()
	}
	wg.Wait()
	if unexpected.Load() != 0 || allowed.Load() != int64(memoryLimit) || blocked.Load() != int64(memoryTotal-memoryLimit) {
		t.Fatalf("memory rate limit allowed=%d blocked=%d unexpected=%d", allowed.Load(), blocked.Load(), unexpected.Load())
	}
}
