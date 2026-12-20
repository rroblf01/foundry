package middleware

import (
	"context"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/rroblf01/foundry/v3/cache"
	"github.com/rroblf01/foundry/v3/conf"
)

// RateLimit applies a per-client fixed-window request limit.
//
// Limit is the number of requests allowed per Window. Zero disables the
// middleware. Window defaults to one minute. By default the client key is the
// request remote address; set TrustProxy to use the first X-Forwarded-For
// address when running behind a trusted reverse proxy.
//
// By default counters live in process memory. Set Cache to a shared cache
// (for example Redis, Memcached or the database cache) to enforce one limit
// across multiple application instances.
type RateLimit struct {
	Limit      int
	Window     time.Duration
	TrustProxy bool
	Exempt     []string

	// Cache stores fixed-window counters shared across processes. A nil Cache
	// keeps counters in process memory.
	Cache cache.Cache
	// CachePrefix namespaces keys in Cache. It defaults to "ratelimit".
	CachePrefix string

	// Now overrides the clock. It is intended for tests.
	Now func() time.Time

	mu       sync.Mutex
	clients  map[string]*rateWindow
	requests uint64
}

type rateWindow struct {
	start time.Time
	count int
}

// Process implements conf.Middleware.
func (rl *RateLimit) Process(next http.Handler) http.Handler {
	if rl.Limit <= 0 {
		return next
	}
	window := rl.Window
	if window <= 0 {
		window = time.Minute
	}
	rl.mu.Lock()
	if rl.clients == nil {
		rl.clients = make(map[string]*rateWindow)
	}
	rl.mu.Unlock()

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if rl.exempt(r.URL.Path) {
			next.ServeHTTP(w, r)
			return
		}
		now := time.Now
		if rl.Now != nil {
			now = rl.Now
		}
		key := rl.key(r)
		current := now()
		var allowed bool
		var retry time.Duration
		if rl.Cache != nil {
			var err error
			allowed, retry, err = rl.allowCached(r.Context(), key, window, current)
			if err != nil {
				// A shared cache outage should not take the site down. Fall
				// back to the per-process limiter for this request.
				allowed, retry = rl.allowMemory(key, window, current)
			}
		} else {
			allowed, retry = rl.allowMemory(key, window, current)
		}

		if !allowed {
			seconds := int(retry.Seconds())
			if seconds < 1 {
				seconds = 1
			}
			w.Header().Set("Retry-After", strconv.Itoa(seconds))
			http.Error(w, "Too many requests", http.StatusTooManyRequests)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (rl *RateLimit) allowMemory(key string, window time.Duration, now time.Time) (bool, time.Duration) {
	rl.mu.Lock()
	defer rl.mu.Unlock()
	if rl.clients == nil {
		rl.clients = make(map[string]*rateWindow)
	}
	entry := rl.clients[key]
	if entry == nil || now.Sub(entry.start) >= window {
		entry = &rateWindow{start: now}
		rl.clients[key] = entry
	}
	entry.count++
	allowed := entry.count <= rl.Limit
	retry := window - now.Sub(entry.start)
	rl.requests++
	if rl.requests%1024 == 0 {
		rl.cleanup(now, window)
	}
	return allowed, retry
}

func (rl *RateLimit) allowCached(ctx context.Context, key string, window time.Duration, now time.Time) (bool, time.Duration, error) {
	start := now.Truncate(window)
	slot := strconv.FormatInt(start.UnixNano(), 10)
	prefix := rl.CachePrefix
	if prefix == "" {
		prefix = "ratelimit"
	}
	cacheKey := prefix + ":" + key + ":" + slot
	ttl := window + time.Second
	if _, err := rl.Cache.Add(ctx, cacheKey, int64(0), ttl); err != nil {
		return false, 0, err
	}
	count, err := rl.Cache.Incr(ctx, cacheKey, 1)
	if err != nil {
		return false, 0, err
	}
	retry := window - now.Sub(start)
	if retry <= 0 {
		retry = time.Second
	}
	return count <= int64(rl.Limit), retry, nil
}

func (rl *RateLimit) key(r *http.Request) string {
	if rl.TrustProxy {
		if forwarded := r.Header.Get("X-Forwarded-For"); forwarded != "" {
			first := strings.TrimSpace(strings.Split(forwarded, ",")[0])
			if first != "" {
				return first
			}
		}
	}
	if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		return host
	}
	return r.RemoteAddr
}

func (rl *RateLimit) exempt(path string) bool {
	for _, prefix := range rl.Exempt {
		if prefix != "" && strings.HasPrefix(path, prefix) {
			return true
		}
	}
	return false
}

func (rl *RateLimit) cleanup(current time.Time, window time.Duration) {
	for key, entry := range rl.clients {
		if current.Sub(entry.start) >= window {
			delete(rl.clients, key)
		}
	}
}

var (
	_ conf.Middleware = (*RateLimit)(nil)
)
