package middleware

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v3/cache"
)

func TestRateLimitRedisSharedCounter(t *testing.T) {
	address := strings.TrimSpace(os.Getenv("TEST_REDIS_URL"))
	if address == "" {
		address = strings.TrimSpace(os.Getenv("TEST_REDIS_ADDR"))
	}
	if address == "" {
		t.Skip("set TEST_REDIS_URL or TEST_REDIS_ADDR to run Redis rate-limit tests")
	}
	prefix := fmt.Sprintf("foundry_ratelimit_%d", time.Now().UnixNano())
	backendA := cache.NewRedisCache(address)
	backendB := cache.NewRedisCache(address)
	defer backendA.Close()
	defer backendB.Close()
	now := time.Now()
	limiterA := &RateLimit{Limit: 2, Window: time.Minute, Cache: backendA, CachePrefix: prefix, Now: func() time.Time { return now }}
	limiterB := &RateLimit{Limit: 2, Window: time.Minute, Cache: backendB, CachePrefix: prefix, Now: func() time.Time { return now }}
	handlerA := limiterA.Process(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) }))
	handlerB := limiterB.Process(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) }))
	call := func(handler http.Handler) int {
		request := httptest.NewRequest(http.MethodGet, "http://example.com/resource", nil)
		request.RemoteAddr = "192.0.2.10:1234"
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, request)
		return recorder.Code
	}
	if code := call(handlerA); code != http.StatusOK {
		t.Fatalf("first status = %d", code)
	}
	if code := call(handlerB); code != http.StatusOK {
		t.Fatalf("second status = %d", code)
	}
	if code := call(handlerA); code != http.StatusTooManyRequests {
		t.Fatalf("third status = %d, want 429", code)
	}
	if err := backendA.Clear(context.Background()); err != nil {
		t.Fatal(err)
	}
}
