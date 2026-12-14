package middleware

import (
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/rroblf01/foundry/v2/conf"
)

// RateLimit applies a per-client fixed-window request limit.
//
// Limit is the number of requests allowed per Window. Zero disables the
// middleware. Window defaults to one minute. By default the client key is the
// request remote address; set TrustProxy to use the first X-Forwarded-For
// address when running behind a trusted reverse proxy.
type RateLimit struct {
	Limit      int
	Window     time.Duration
	TrustProxy bool
	Exempt     []string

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

		rl.mu.Lock()
		entry := rl.clients[key]
		if entry == nil || now().Sub(entry.start) >= window {
			entry = &rateWindow{start: now()}
			rl.clients[key] = entry
		}
		entry.count++
		allowed := entry.count <= rl.Limit
		retry := window - now().Sub(entry.start)
		rl.requests++
		if rl.requests%1024 == 0 {
			rl.cleanup(now(), window)
		}
		rl.mu.Unlock()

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
