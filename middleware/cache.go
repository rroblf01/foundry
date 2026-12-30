package middleware

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/rroblf01/foundry/v3/cache"
	"github.com/rroblf01/foundry/v3/conf"
	"github.com/rroblf01/foundry/v3/csrf"
	"github.com/rroblf01/foundry/v3/web"
)

// CacheMiddleware stores successful GET/HEAD responses per URL. Responses
// with Cache-Control private/no-store/no-cache, Set-Cookie or Vary: Cookie are
// never stored so authenticated pages do not leak between visitors.
type CacheMiddleware struct {
	// Backend is the cache used for responses. Defaults to cache.Default.
	Backend cache.Cache
	// Timeout is the entry lifetime. Zero uses the backend default.
	Timeout time.Duration
	// KeyPrefix namespaces the entries.
	KeyPrefix string
}

type cachedResponse struct {
	Status int                 `json:"status"`
	Header map[string][]string `json:"header"`
	Body   []byte              `json:"body"`
}

// Process implements conf.Middleware.
func (m CacheMiddleware) Process(next http.Handler) http.Handler {
	flights := &cacheFlights{entries: make(map[string]*cacheFlight)}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if web.IsStreamingRequest(r) {
			next.ServeHTTP(w, r)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			next.ServeHTTP(w, r)
			return
		}
		if r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
			// Authenticated or personalized requests must not share cache entries.
			next.ServeHTTP(w, r)
			return
		}
		backend := m.Backend
		if backend == nil {
			backend = cache.Default
		}
		if backend == nil {
			next.ServeHTTP(w, r)
			return
		}
		key := m.key(r)
		if response, ok := loadCachedResponse(r.Context(), backend, key); ok {
			writeCachedResponse(w, r.Method, response)
			return
		}

		flight, leader := flights.acquire(key)
		if !leader {
			select {
			case <-flight.done:
			case <-r.Context().Done():
				return
			}
			if flight.response != nil {
				writeCachedResponse(w, r.Method, flight.response)
				return
			}
			// The leader produced a non-cacheable response; each waiter runs
			// the handler so dynamic or error responses are not shared.
			next.ServeHTTP(w, r)
			return
		}

		var cached *cachedResponse
		defer func() {
			flight.response = cached
			flights.release(key, flight)
		}()
		recorder := &cacheRecorder{header: make(http.Header)}
		next.ServeHTTP(recorder, r)
		// A page holding this visitor's CSRF token must not reach another.
		if cacheable(recorder) && !csrf.Used(r) {
			response := &cachedResponse{
				Status: recorder.statusCode(),
				Header: cloneHeader(recorder.header),
				Body:   append([]byte(nil), recorder.body.Bytes()...),
			}
			if encoded, err := json.Marshal(response); err == nil {
				_ = backend.Set(r.Context(), key, string(encoded), m.Timeout)
			}
			cached = response
		}
		recorder.flush(w, r.Method)
	})
}

type cacheFlight struct {
	done     chan struct{}
	response *cachedResponse
}

type cacheFlights struct {
	mu      sync.Mutex
	entries map[string]*cacheFlight
}

func (f *cacheFlights) acquire(key string) (*cacheFlight, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if flight, ok := f.entries[key]; ok {
		return flight, false
	}
	flight := &cacheFlight{done: make(chan struct{})}
	f.entries[key] = flight
	return flight, true
}

func (f *cacheFlights) release(key string, flight *cacheFlight) {
	f.mu.Lock()
	if f.entries[key] == flight {
		delete(f.entries, key)
	}
	f.mu.Unlock()
	close(flight.done)
}

func loadCachedResponse(ctx context.Context, backend cache.Cache, key string) (*cachedResponse, bool) {
	encoded, ok := backend.Get(ctx, key)
	if !ok {
		return nil, false
	}
	text, ok := encoded.(string)
	if !ok {
		return nil, false
	}
	var response cachedResponse
	if err := json.Unmarshal([]byte(text), &response); err != nil {
		_ = backend.Delete(ctx, key)
		return nil, false
	}
	return &response, true
}

func writeCachedResponse(w http.ResponseWriter, method string, response *cachedResponse) {
	for header, values := range response.Header {
		w.Header()[header] = append([]string(nil), values...)
	}
	w.WriteHeader(response.Status)
	if method != http.MethodHead {
		_, _ = w.Write(response.Body)
	}
}

func cloneHeader(header http.Header) map[string][]string {
	out := make(map[string][]string, len(header))
	for key, values := range header {
		out[key] = append([]string(nil), values...)
	}
	return out
}

func (m CacheMiddleware) key(r *http.Request) string {
	prefix := strings.TrimSpace(m.KeyPrefix)
	if prefix == "" {
		prefix = "middleware.cache"
	}
	key := prefix + ":" + r.Method + ":" + r.Host + ":" + r.URL.RequestURI()
	if encoding := strings.TrimSpace(r.Header.Get("Accept-Encoding")); encoding != "" {
		key += ":ae=" + strings.ToLower(encoding)
	}
	return key
}

// PageCache wraps next with a cache using the process-wide default backend.
// It is the Go equivalent of Django's cache_page decorator for handlers.
func PageCache(timeout time.Duration, next http.Handler) http.Handler {
	return CacheMiddleware{Timeout: timeout}.Process(next)
}

func cacheable(recorder *cacheRecorder) bool {
	if recorder.statusCode() != http.StatusOK {
		return false
	}
	if len(recorder.header.Values("Set-Cookie")) > 0 {
		return false
	}
	directives := strings.ToLower(recorder.header.Get("Cache-Control"))
	for _, directive := range []string{"private", "no-store", "no-cache"} {
		if strings.Contains(directives, directive) {
			return false
		}
	}
	for _, value := range recorder.header.Values("Vary") {
		for _, part := range strings.Split(value, ",") {
			token := strings.TrimSpace(part)
			if token == "" || strings.EqualFold(token, "Accept-Encoding") {
				continue
			}
			// Cookie and any unmodelled Vary dimension make the response
			// personal or ambiguous for a URL-only cache key.
			return false
		}
	}
	return true
}

type cacheRecorder struct {
	header http.Header
	status int
	body   bytes.Buffer
}

func (r *cacheRecorder) Header() http.Header { return r.header }

func (r *cacheRecorder) WriteHeader(status int) {
	if r.status == 0 {
		r.status = status
	}
}

func (r *cacheRecorder) Write(data []byte) (int, error) {
	if r.status == 0 {
		r.status = http.StatusOK
	}
	return r.body.Write(data)
}

func (r *cacheRecorder) statusCode() int {
	if r.status == 0 {
		return http.StatusOK
	}
	return r.status
}

func (r *cacheRecorder) flush(w http.ResponseWriter, method string) {
	for header, values := range r.header {
		w.Header()[header] = append([]string(nil), values...)
	}
	w.WriteHeader(r.statusCode())
	if method != http.MethodHead {
		_, _ = w.Write(r.body.Bytes())
	}
}

var _ conf.Middleware = CacheMiddleware{}
