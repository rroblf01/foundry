package api

import (
	"context"
	"net"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/rroblf01/foundry/v3/cache"
	"github.com/rroblf01/foundry/v3/web"
)

// Throttle limits API requests per key using a fixed window. By default the
// key is the authenticated principal subject, falling back to the client IP.
// Set Cache to share counters across application instances; otherwise counters
// live in process memory.
type Throttle struct {
	Limit  int
	Window time.Duration
	// Cache is an optional shared cache backend.
	Cache cache.Cache
	// Prefix namespaces shared cache keys. It defaults to "api:throttle".
	Prefix string
	// Scope namespaces in-memory keys and lets several throttles on the same
	// ViewSet coexist.
	Scope string
	// Key overrides the client key derivation.
	Key func(*web.Request, *Principal) string
	// Now overrides the clock for tests.
	Now func() time.Time
	// MaxEntries bounds in-memory client windows. Zero uses 100000. Expired
	// windows are removed first; if the map is still full, the oldest window
	// is evicted.
	MaxEntries int

	mu       sync.Mutex
	windows  map[string]*throttleWindow
	requests uint64
}

type throttleWindow struct {
	start time.Time
	count int
}

func (t *Throttle) now() time.Time {
	if t != nil && t.Now != nil {
		return t.Now()
	}
	return time.Now()
}

func (t *Throttle) window() time.Duration {
	if t.Window <= 0 {
		return time.Minute
	}
	return t.Window
}

func (t *Throttle) key(r *web.Request, principal *Principal) string {
	if t.Key != nil {
		return t.Key(r, principal)
	}
	if principal != nil && principal.Subject != "" {
		return "user:" + principal.Subject
	}
	remote := ""
	if r != nil {
		remote = r.RemoteAddr
		if host, _, err := net.SplitHostPort(remote); err == nil {
			remote = host
		}
	}
	if remote == "" {
		remote = "anonymous"
	}
	return "ip:" + remote
}

// Allow reports whether the request may proceed and how long to wait when it
// is limited.
func (t *Throttle) Allow(r *web.Request, principal *Principal) (bool, time.Duration) {
	if t == nil || t.Limit <= 0 {
		return true, 0
	}
	now := t.now()
	window := t.window()
	key := t.key(r, principal)
	scope := t.Scope
	if scope == "" {
		scope = "default"
	}
	if t.Cache != nil {
		allowed, retry, err := t.allowCache(r, key, scope, window, now)
		if err == nil {
			return allowed, retry
		}
	}
	return t.allowMemory(key, scope, window, now)
}

func (t *Throttle) cacheKey(key, scope string, start time.Time) string {
	prefix := t.Prefix
	if prefix == "" {
		prefix = "api:throttle"
	}
	return prefix + ":" + scope + ":" + key + ":" + strconv.FormatInt(start.UnixNano(), 10)
}

func (t *Throttle) allowCache(r *web.Request, key, scope string, window time.Duration, now time.Time) (bool, time.Duration, error) {
	start := now.Truncate(window)
	cacheKey := t.cacheKey(key, scope, start)
	ctx := context.Background()
	if r != nil {
		ctx = r.Context()
	}
	count, err := cache.IncrementWindow(ctx, t.Cache, cacheKey, 1, window+time.Second)
	if err != nil {
		return false, 0, err
	}
	retry := window - now.Sub(start)
	if retry <= 0 {
		retry = time.Second
	}
	return count <= int64(t.Limit), retry, nil
}

func (t *Throttle) allowMemory(key, scope string, window time.Duration, now time.Time) (bool, time.Duration) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.windows == nil {
		t.windows = make(map[string]*throttleWindow)
	}
	fullKey := scope + "\x1f" + key
	entry := t.windows[fullKey]
	if entry == nil || now.Sub(entry.start) >= window {
		t.requests++
		maxEntries := t.MaxEntries
		if maxEntries <= 0 {
			maxEntries = 100000
		}
		if entry == nil && len(t.windows) >= maxEntries {
			t.cleanupLocked(now, window)
			if len(t.windows) >= maxEntries {
				var oldestKey string
				var oldest time.Time
				for candidate, existing := range t.windows {
					if oldestKey == "" || existing.start.Before(oldest) {
						oldestKey, oldest = candidate, existing.start
					}
				}
				if oldestKey != "" {
					delete(t.windows, oldestKey)
				}
			}
		}
		entry = &throttleWindow{start: now}
		t.windows[fullKey] = entry
		if t.requests%1024 == 0 {
			t.cleanupLocked(now, window)
		}
	}
	entry.count++
	retry := window - now.Sub(entry.start)
	if retry <= 0 {
		retry = time.Second
	}
	return entry.count <= t.Limit, retry
}

func (v *ViewSet[T]) checkThrottle(w http.ResponseWriter, r *web.Request, principal *Principal) bool {
	if v.Throttle == nil {
		return true
	}
	allowed, retry := v.Throttle.Allow(r, principal)
	if allowed {
		return true
	}
	v.writeThrottled(w, r, retry)
	return false
}

func (v *ViewSet[T]) writeThrottled(w http.ResponseWriter, r *web.Request, retry time.Duration) {
	seconds := int(retry.Seconds())
	if seconds < 1 {
		seconds = 1
	}
	w.Header().Set("Retry-After", strconv.Itoa(seconds))
	options := v.renderOptions()
	writeViewAPI(w, r, &options, http.StatusTooManyRequests, map[string]any{
		"detail": "Request was throttled.",
	})
}

// Failed authentications are counted per client address, apart from the
// request quota, so credentials cannot be guessed without limit.

func (t *Throttle) authScope() string {
	if t.Scope == "" {
		return "default:auth"
	}
	return t.Scope + ":auth"
}

// authBlocked reports whether the client has used up its failed attempts.
func (t *Throttle) authBlocked(r *web.Request) (time.Duration, bool) {
	if t == nil || t.Limit <= 0 {
		return 0, false
	}
	now := t.now()
	window := t.window()
	key := t.key(r, nil)
	if t.Cache != nil {
		start := now.Truncate(window)
		count, err := cache.IncrementWindow(r.Context(), t.Cache, t.cacheKey(key, t.authScope(), start), 0, window+time.Second)
		if err == nil {
			return window - now.Sub(start), count >= int64(t.Limit)
		}
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	entry := t.windows[t.authScope()+"\x1f"+key]
	if entry == nil || now.Sub(entry.start) >= window {
		return 0, false
	}
	return window - now.Sub(entry.start), entry.count >= t.Limit
}

func (t *Throttle) recordAuthFailure(r *web.Request) {
	if t == nil || t.Limit <= 0 {
		return
	}
	now := t.now()
	window := t.window()
	key := t.key(r, nil)
	if t.Cache != nil {
		if _, _, err := t.allowCache(r, key, t.authScope(), window, now); err == nil {
			return
		}
	}
	t.allowMemory(key, t.authScope(), window, now)
}

// helper for tests and callers that need to clear in-memory counters.
func (t *Throttle) Reset() {
	if t == nil {
		return
	}
	t.mu.Lock()
	t.windows = make(map[string]*throttleWindow)
	t.requests = 0
	t.mu.Unlock()
}

func (t *Throttle) cleanupLocked(now time.Time, window time.Duration) {
	for key, entry := range t.windows {
		if now.Sub(entry.start) >= window {
			delete(t.windows, key)
		}
	}
}
