package middleware

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/rroblf01/foundry/v3/cache"
	"github.com/rroblf01/foundry/v3/conf"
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
		if encoded, ok := backend.Get(r.Context(), key); ok {
			if text, ok := encoded.(string); ok {
				var response cachedResponse
				if err := json.Unmarshal([]byte(text), &response); err == nil {
					for header, values := range response.Header {
						w.Header()[header] = append([]string(nil), values...)
					}
					w.WriteHeader(response.Status)
					if r.Method != http.MethodHead {
						_, _ = w.Write(response.Body)
					}
					return
				}
				_ = backend.Delete(r.Context(), key)
			}
		}

		recorder := &cacheRecorder{header: make(http.Header)}
		next.ServeHTTP(recorder, r)
		if !cacheable(recorder) {
			recorder.flush(w, r.Method)
			return
		}
		response := cachedResponse{
			Status: recorder.statusCode(),
			Header: recorder.header,
			Body:   append([]byte(nil), recorder.body.Bytes()...),
		}
		if encoded, err := json.Marshal(response); err == nil {
			_ = backend.Set(r.Context(), key, string(encoded), m.Timeout)
		}
		recorder.flush(w, r.Method)
	})
}

func (m CacheMiddleware) key(r *http.Request) string {
	prefix := strings.TrimSpace(m.KeyPrefix)
	if prefix == "" {
		prefix = "middleware.cache"
	}
	return prefix + ":" + r.Method + ":" + r.Host + r.URL.RequestURI()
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
			if strings.EqualFold(strings.TrimSpace(part), "cookie") {
				return false
			}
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
