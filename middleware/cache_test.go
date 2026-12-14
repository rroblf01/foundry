package middleware

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v2/cache"
)

func cachedHandler(counter *int, status int) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*counter++
		w.Header().Set("X-Handler", "yes")
		w.WriteHeader(status)
		fmt.Fprintf(w, "response %d", *counter)
	})
}

func serveCached(t *testing.T, handler http.Handler, method, target string) *httptest.ResponseRecorder {
	t.Helper()
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(method, target, nil))
	return recorder
}

func TestCacheMiddlewareHitsAndVariesByURL(t *testing.T) {
	backend := cache.NewLocMemCache("")
	var counter int
	handler := CacheMiddleware{Backend: backend, Timeout: -1}.Process(cachedHandler(&counter, http.StatusOK))

	first := serveCached(t, handler, http.MethodGet, "http://example.com/page?q=1")
	second := serveCached(t, handler, http.MethodGet, "http://example.com/page?q=1")
	if counter != 1 {
		t.Fatalf("handler calls = %d", counter)
	}
	if second.Code != http.StatusOK || second.Body.String() != first.Body.String() {
		t.Fatalf("hit = %d %q", second.Code, second.Body.String())
	}
	if second.Header().Get("X-Handler") != "yes" {
		t.Errorf("cached headers = %v", second.Header())
	}

	other := serveCached(t, handler, http.MethodGet, "http://example.com/page?q=2")
	if counter != 2 || other.Body.String() != "response 2" {
		t.Fatalf("query cache = %d %q", counter, other.Body.String())
	}
	host := serveCached(t, handler, http.MethodGet, "http://other.example.com/page?q=1")
	if counter != 3 || host.Body.String() != "response 3" {
		t.Fatalf("host cache = %d %q", counter, host.Body.String())
	}
}

func TestCacheMiddlewareSkipsNonCacheable(t *testing.T) {
	tests := []struct {
		name   string
		method string
		status int
		setup  func(http.ResponseWriter)
	}{
		{name: "post", method: http.MethodPost, status: http.StatusOK},
		{name: "error", method: http.MethodGet, status: http.StatusNotFound},
		{name: "cookie", method: http.MethodGet, status: http.StatusOK, setup: func(w http.ResponseWriter) {
			http.SetCookie(w, &http.Cookie{Name: "sessionid", Value: "x"})
		}},
		{name: "private", method: http.MethodGet, status: http.StatusOK, setup: func(w http.ResponseWriter) {
			w.Header().Set("Cache-Control", "private, max-age=60")
		}},
		{name: "no-store", method: http.MethodGet, status: http.StatusOK, setup: func(w http.ResponseWriter) {
			w.Header().Set("Cache-Control", "no-store")
		}},
		{name: "vary-cookie", method: http.MethodGet, status: http.StatusOK, setup: func(w http.ResponseWriter) {
			w.Header().Set("Vary", "Accept-Encoding, Cookie")
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			backend := cache.NewLocMemCache("")
			var counter int
			base := cachedHandler(&counter, test.status)
			handler := CacheMiddleware{Backend: backend, Timeout: -1}.Process(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if test.setup != nil {
					test.setup(w)
				}
				base.ServeHTTP(w, r)
			}))
			serveCached(t, handler, test.method, "http://example.com/page")
			serveCached(t, handler, test.method, "http://example.com/page")
			if counter != 2 {
				t.Fatalf("handler calls = %d", counter)
			}
		})
	}
}

func TestCacheMiddlewareHeadSeparate(t *testing.T) {
	backend := cache.NewLocMemCache("")
	var counter int
	handler := CacheMiddleware{Backend: backend, Timeout: -1}.Process(cachedHandler(&counter, http.StatusOK))
	head := serveCached(t, handler, http.MethodHead, "http://example.com/page")
	if counter != 1 || head.Body.Len() != 0 {
		t.Fatalf("head = %d calls, body %q", counter, head.Body.String())
	}
	get := serveCached(t, handler, http.MethodGet, "http://example.com/page")
	if counter != 2 || get.Body.String() != "response 2" {
		t.Fatalf("get after head = %d %q", counter, get.Body.String())
	}
	if hit := serveCached(t, handler, http.MethodGet, "http://example.com/page"); counter != 2 || hit.Body.String() != "response 2" {
		t.Fatalf("get hit = %d %q", counter, hit.Body.String())
	}
}

func TestPageCacheUsesDefault(t *testing.T) {
	previous := cache.Default
	backend := cache.NewLocMemCache("")
	cache.SetDefault(backend)
	t.Cleanup(func() { cache.SetDefault(previous) })
	var counter int
	handler := PageCache(-1, cachedHandler(&counter, http.StatusOK))
	serveCached(t, handler, http.MethodGet, "http://example.com/decorated")
	serveCached(t, handler, http.MethodGet, "http://example.com/decorated")
	if counter != 1 {
		t.Fatalf("handler calls = %d", counter)
	}
}

func TestCacheMiddlewareTimeout(t *testing.T) {
	backend := cache.NewLocMemCache("")
	var counter int
	handler := CacheMiddleware{Backend: backend, Timeout: 5 * time.Millisecond}.Process(cachedHandler(&counter, http.StatusOK))
	serveCached(t, handler, http.MethodGet, "http://example.com/short")
	time.Sleep(20 * time.Millisecond)
	serveCached(t, handler, http.MethodGet, "http://example.com/short")
	if counter != 2 {
		t.Fatalf("expired entry was used: %d calls", counter)
	}
}

func TestCacheMiddlewareBypassesStreaming(t *testing.T) {
	backend := cache.NewLocMemCache("")
	calls := 0
	handler := CacheMiddleware{Backend: backend, Timeout: -1}.Process(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.Header().Set("Content-Type", "text/event-stream")
		w.Write([]byte("data"))
	}))
	for i := 0; i < 2; i++ {
		request := httptest.NewRequest(http.MethodGet, "http://example.com/events", nil)
		request.Header.Set("Accept", "text/event-stream")
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, request)
		if recorder.Body.String() != "data" {
			t.Fatalf("body = %q", recorder.Body.String())
		}
	}
	if calls != 2 {
		t.Fatalf("streaming response was cached: calls = %d", calls)
	}
}
