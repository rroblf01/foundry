package middleware

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v3/cache"
	"github.com/rroblf01/foundry/v3/csrf"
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

func TestCacheMiddlewareSingleflightMiss(t *testing.T) {
	backend := cache.NewLocMemCache("")
	var calls int32
	start := make(chan struct{})
	handler := CacheMiddleware{Backend: backend, Timeout: -1}.Process(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		<-start
		w.Header().Set("X-Shared", "yes")
		_, _ = w.Write([]byte("shared response"))
	}))
	const workers = 8
	recorders := make([]*httptest.ResponseRecorder, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			recorders[i] = httptest.NewRecorder()
			handler.ServeHTTP(recorders[i], httptest.NewRequest(http.MethodGet, "http://example.com/slow", nil))
		}(i)
	}
	// Give goroutines time to coalesce on the in-flight leader, then release.
	deadline := time.Now().Add(time.Second)
	for atomic.LoadInt32(&calls) == 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	time.Sleep(20 * time.Millisecond)
	close(start)
	wg.Wait()
	if got := atomic.LoadInt32(&calls); got != 1 {
		t.Fatalf("handler calls = %d, want 1", got)
	}
	for i, rec := range recorders {
		if rec.Body.String() != "shared response" || rec.Header().Get("X-Shared") != "yes" {
			t.Fatalf("response %d = %q headers=%v", i, rec.Body.String(), rec.Header())
		}
	}
}

func TestCacheMiddlewareVaryAndAcceptEncoding(t *testing.T) {
	backend := cache.NewLocMemCache("")
	var calls int32
	handler := CacheMiddleware{Backend: backend, Timeout: -1}.Process(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		w.Header().Set("Vary", "Accept-Encoding")
		_, _ = w.Write([]byte(r.Header.Get("Accept-Encoding")))
	}))
	get := func(encoding string) string {
		req := httptest.NewRequest(http.MethodGet, "http://example.com/page", nil)
		req.Header.Set("Accept-Encoding", encoding)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec.Body.String()
	}
	if first := get("gzip"); first != "gzip" {
		t.Fatalf("gzip response = %q", first)
	}
	if second := get("identity"); second != "identity" {
		t.Fatalf("identity response = %q", second)
	}
	if again := get("gzip"); again != "gzip" {
		t.Fatalf("gzip cache hit = %q", again)
	}
	if got := atomic.LoadInt32(&calls); got != 2 {
		t.Fatalf("handler calls = %d, want 2", got)
	}

	// Other Vary dimensions are not cached because the key only models AE.
	other := CacheMiddleware{Backend: cache.NewLocMemCache(""), Timeout: -1}.Process(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		w.Header().Set("Vary", "Accept-Language")
		_, _ = w.Write([]byte("lang"))
	}))
	for i := 0; i < 2; i++ {
		rec := httptest.NewRecorder()
		other.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "http://example.com/lang", nil))
	}
	if got := atomic.LoadInt32(&calls); got != 4 {
		t.Fatalf("Vary Accept-Language cached: calls = %d, want 4", got)
	}
}

func TestCacheMiddlewareCachesAnonymousCSRFPage(t *testing.T) {
	backend := cache.NewLocMemCache("")
	var counter int
	handler := CacheMiddleware{Backend: backend, Timeout: -1}.Process(CSRF{}.Process(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		counter++
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte("public catalog"))
	})))
	for i := 0; i < 2; i++ {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "http://example.com/catalog/", nil))
		if rec.Code != http.StatusOK || rec.Body.String() != "public catalog" {
			t.Fatalf("response %d = %d %q", i, rec.Code, rec.Body.String())
		}
		if rec.Header().Get("Set-Cookie") != "" || strings.Contains(rec.Header().Get("Vary"), "Cookie") {
			t.Fatalf("anonymous page headers = %v", rec.Header())
		}
	}
	if counter != 1 {
		t.Fatalf("anonymous CSRF page handler calls = %d, want 1", counter)
	}

	forms := CacheMiddleware{Backend: backend, Timeout: -1}.Process(CSRF{}.Process(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		counter++
		_, _ = w.Write([]byte(csrf.Token(r)))
	})))
	first := httptest.NewRecorder()
	forms.ServeHTTP(first, httptest.NewRequest(http.MethodGet, "http://example.com/form/", nil))
	if first.Header().Get("Set-Cookie") == "" {
		t.Fatal("form page missed CSRF cookie")
	}
	second := httptest.NewRecorder()
	forms.ServeHTTP(second, httptest.NewRequest(http.MethodGet, "http://example.com/form/", nil))
	if second.Header().Get("Set-Cookie") == "" || counter != 3 {
		t.Fatalf("form page was cached or missed token: calls=%d cookies=%q", counter, second.Header().Get("Set-Cookie"))
	}
}
