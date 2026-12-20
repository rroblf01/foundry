package middleware

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v3/cache"
)

type fakeClock struct{ current time.Time }

func (c *fakeClock) Now() time.Time { return c.current }

func (c *fakeClock) Advance(duration time.Duration) { c.current = c.current.Add(duration) }

func rateLimitRequest(handler http.Handler, remote, path string, headers map[string]string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(http.MethodGet, path, nil)
	request.RemoteAddr = remote
	for name, value := range headers {
		request.Header.Set(name, value)
	}
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	return recorder
}

func TestRateLimitWindowAndReset(t *testing.T) {
	clock := &fakeClock{current: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
	limiter := &RateLimit{Limit: 2, Window: time.Minute, Now: clock.Now}
	handler := limiter.Process(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	for i := 0; i < 2; i++ {
		if response := rateLimitRequest(handler, "192.0.2.1:1000", "/", nil); response.Code != http.StatusOK {
			t.Fatalf("request %d = %d, want 200", i+1, response.Code)
		}
	}
	blocked := rateLimitRequest(handler, "192.0.2.1:1000", "/", nil)
	if blocked.Code != http.StatusTooManyRequests {
		t.Fatalf("third request = %d, want 429", blocked.Code)
	}
	if blocked.Header().Get("Retry-After") == "" {
		t.Fatal("429 response has no Retry-After header")
	}
	clock.Advance(time.Minute + time.Second)
	if response := rateLimitRequest(handler, "192.0.2.1:1000", "/", nil); response.Code != http.StatusOK {
		t.Fatalf("request after window = %d, want 200", response.Code)
	}
}

func TestRateLimitKeysByClient(t *testing.T) {
	clock := &fakeClock{current: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
	limiter := &RateLimit{Limit: 1, Window: time.Minute, Now: clock.Now}
	handler := limiter.Process(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	if response := rateLimitRequest(handler, "192.0.2.1:1000", "/", nil); response.Code != http.StatusOK {
		t.Fatalf("first client = %d", response.Code)
	}
	if response := rateLimitRequest(handler, "192.0.2.1:1000", "/", nil); response.Code != http.StatusTooManyRequests {
		t.Fatalf("first client second request = %d", response.Code)
	}
	if response := rateLimitRequest(handler, "192.0.2.2:1000", "/", nil); response.Code != http.StatusOK {
		t.Fatalf("second client = %d, want 200", response.Code)
	}
}

func TestRateLimitTrustProxyAndExempt(t *testing.T) {
	clock := &fakeClock{current: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
	limiter := &RateLimit{Limit: 1, Window: time.Minute, TrustProxy: true, Exempt: []string{"/health"}, Now: clock.Now}
	handler := limiter.Process(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	headers := map[string]string{"X-Forwarded-For": "203.0.113.1, 10.0.0.1"}
	if response := rateLimitRequest(handler, "10.0.0.1:1000", "/", headers); response.Code != http.StatusOK {
		t.Fatalf("proxy client = %d", response.Code)
	}
	if response := rateLimitRequest(handler, "10.0.0.1:1000", "/", headers); response.Code != http.StatusTooManyRequests {
		t.Fatalf("proxy client second request = %d", response.Code)
	}
	other := map[string]string{"X-Forwarded-For": "203.0.113.2"}
	if response := rateLimitRequest(handler, "10.0.0.1:1000", "/", other); response.Code != http.StatusOK {
		t.Fatalf("other proxy client = %d", response.Code)
	}
	for i := 0; i < 3; i++ {
		if response := rateLimitRequest(handler, "10.0.0.1:1000", "/health", headers); response.Code != http.StatusOK {
			t.Fatalf("exempt request %d = %d", i+1, response.Code)
		}
	}
}

func TestRateLimitSharedCacheAcrossInstances(t *testing.T) {
	clock := &fakeClock{current: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
	shared := cache.NewLocMemCache("")
	newHandler := func() http.Handler {
		limiter := &RateLimit{Limit: 2, Window: time.Minute, Now: clock.Now, Cache: shared}
		return limiter.Process(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusOK)
		}))
	}
	first, second := newHandler(), newHandler()
	if response := rateLimitRequest(first, "192.0.2.1:1000", "/", nil); response.Code != http.StatusOK {
		t.Fatalf("first instance request 1 = %d", response.Code)
	}
	if response := rateLimitRequest(second, "192.0.2.1:1000", "/", nil); response.Code != http.StatusOK {
		t.Fatalf("second instance request 2 = %d", response.Code)
	}
	if response := rateLimitRequest(first, "192.0.2.1:1000", "/", nil); response.Code != http.StatusTooManyRequests {
		t.Fatalf("third request across instances = %d, want 429", response.Code)
	}
	clock.Advance(time.Minute)
	if response := rateLimitRequest(second, "192.0.2.1:1000", "/", nil); response.Code != http.StatusOK {
		t.Fatalf("request after window = %d, want 200", response.Code)
	}
}

func TestRateLimitCacheOutageFallsBackToMemory(t *testing.T) {
	clock := &fakeClock{current: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
	limiter := &RateLimit{Limit: 1, Window: time.Minute, Now: clock.Now, Cache: failingCache{}}
	handler := limiter.Process(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	if response := rateLimitRequest(handler, "192.0.2.1:1000", "/", nil); response.Code != http.StatusOK {
		t.Fatalf("first request = %d", response.Code)
	}
	if response := rateLimitRequest(handler, "192.0.2.1:1000", "/", nil); response.Code != http.StatusTooManyRequests {
		t.Fatalf("second request = %d, want 429 from memory fallback", response.Code)
	}
}

type failingCache struct{}

func (failingCache) Get(context.Context, string) (any, bool)               { return nil, false }
func (failingCache) Set(context.Context, string, any, time.Duration) error { return errCacheDown }
func (failingCache) Add(context.Context, string, any, time.Duration) (bool, error) {
	return false, errCacheDown
}
func (failingCache) Delete(context.Context, string) error { return nil }
func (failingCache) GetMany(context.Context, []string) (map[string]any, error) {
	return nil, errCacheDown
}
func (failingCache) SetMany(context.Context, map[string]any, time.Duration) error {
	return errCacheDown
}
func (failingCache) DeleteMany(context.Context, []string) error         { return nil }
func (failingCache) Has(context.Context, string) bool                   { return false }
func (failingCache) Touch(context.Context, string, time.Duration) bool  { return false }
func (failingCache) Incr(context.Context, string, int64) (int64, error) { return 0, errCacheDown }
func (failingCache) Decr(context.Context, string, int64) (int64, error) { return 0, errCacheDown }
func (failingCache) Clear(context.Context) error                        { return nil }

var errCacheDown = errors.New("cache down")

func TestRateLimitDisabled(t *testing.T) {
	limiter := &RateLimit{Limit: 0}
	called := 0
	handler := limiter.Process(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		called++
		w.WriteHeader(http.StatusOK)
	}))
	for i := 0; i < 10; i++ {
		if response := rateLimitRequest(handler, "192.0.2.1:1000", "/", nil); response.Code != http.StatusOK {
			t.Fatalf("request %d = %d", i+1, response.Code)
		}
	}
	if called != 10 {
		t.Fatalf("handler called %d times, want 10", called)
	}
}
