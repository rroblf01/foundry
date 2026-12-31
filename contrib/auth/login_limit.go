package auth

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

var (
	loginRateMu       sync.Mutex
	loginRateAttempts = make(map[string][]time.Time)
	loginNow          = time.Now

	rateLimitCacheMu sync.RWMutex
	rateLimitCache   cache.Cache
)

// SetRateLimitCache makes the login and password-reset limiters use a shared
// cache (for example Redis, Memcached or the database cache) so limits apply
// across every application instance. Passing nil restores the per-process
// in-memory limiters. Cache errors fall back to the in-memory limiter.
func SetRateLimitCache(backend cache.Cache) {
	rateLimitCacheMu.Lock()
	rateLimitCache = backend
	rateLimitCacheMu.Unlock()
}

func currentRateLimitCache() cache.Cache {
	rateLimitCacheMu.RLock()
	defer rateLimitCacheMu.RUnlock()
	return rateLimitCache
}

func cacheGeneration(ctx context.Context, c cache.Cache, namespace string) string {
	value, ok := c.Get(ctx, "auth:"+namespace+":gen")
	if !ok {
		return "0"
	}
	switch typed := value.(type) {
	case int:
		return strconv.Itoa(typed)
	case int64:
		return strconv.FormatInt(typed, 10)
	case string:
		return typed
	default:
		return "0"
	}
}

func bumpCacheGeneration(c cache.Cache, namespace string) {
	ctx := context.Background()
	key := "auth:" + namespace + ":gen"
	if _, err := c.Add(ctx, key, int64(0), 0); err != nil {
		return
	}
	_, _ = c.Incr(ctx, key, 1)
}

func cacheCounter(ctx context.Context, c cache.Cache, key string) (int64, error) {
	value, ok := c.Get(ctx, key)
	if !ok {
		return 0, nil
	}
	switch typed := value.(type) {
	case int:
		return int64(typed), nil
	case int64:
		return typed, nil
	case int32:
		return int64(typed), nil
	default:
		return 0, cache.ErrNotInteger
	}
}

func loginRateConfig() (int, time.Duration) {
	if settings, ok := conf.Lookup(); ok {
		window := settings.LoginRateWindow
		if window <= 0 {
			window = time.Minute
		}
		return settings.LoginRateLimit, window
	}
	return 0, time.Minute
}

func loginAttemptKey(r *http.Request, username string) string {
	host := ""
	if r != nil {
		host, _, _ = net.SplitHostPort(r.RemoteAddr)
		if host == "" {
			host = r.RemoteAddr
		}
	}
	// Backends that accept addresses ignore case, so the limit must too.
	return strings.ToLower(username) + "\x1f" + host
}

func loginCacheKey(ctx context.Context, c cache.Cache, key string) string {
	return "auth:login:" + cacheGeneration(ctx, c, "login") + ":" + key
}

// allowLoginAttempt reports whether the user/IP may try to log in. Zero or a
// negative limit disables the limiter.
func allowLoginAttempt(r *http.Request, username string) bool {
	limit, window := loginRateConfig()
	if limit <= 0 {
		return true
	}
	key := loginAttemptKey(r, username)
	ctx := context.Background()
	if r != nil {
		ctx = r.Context()
	}
	now := loginNow()
	if c := currentRateLimitCache(); c != nil {
		count, err := cacheCounter(ctx, c, loginCacheKey(ctx, c, key))
		if err == nil {
			return count < int64(limit)
		}
	}
	loginRateMu.Lock()
	defer loginRateMu.Unlock()
	attempts := loginRateAttempts[key]
	kept := attempts[:0]
	for _, attempt := range attempts {
		if now.Sub(attempt) < window {
			kept = append(kept, attempt)
		}
	}
	if len(kept) >= limit {
		loginRateAttempts[key] = kept
		return false
	}
	loginRateAttempts[key] = kept
	return true
}

func recordLoginFailure(r *http.Request, username string) {
	limit, window := loginRateConfig()
	if limit <= 0 {
		return
	}
	key := loginAttemptKey(r, username)
	ctx := context.Background()
	if r != nil {
		ctx = r.Context()
	}
	if c := currentRateLimitCache(); c != nil {
		cacheKey := loginCacheKey(ctx, c, key)
		if _, err := cache.IncrementWindow(ctx, c, cacheKey, 1, window); err == nil {
			return
		}
	}
	loginRateMu.Lock()
	loginRateAttempts[key] = append(loginRateAttempts[key], loginNow())
	loginRateMu.Unlock()
}

func resetLoginAttempts(r *http.Request, username string) {
	key := loginAttemptKey(r, username)
	ctx := context.Background()
	if r != nil {
		ctx = r.Context()
	}
	if c := currentRateLimitCache(); c != nil {
		_ = c.Delete(ctx, loginCacheKey(ctx, c, key))
	}
	loginRateMu.Lock()
	delete(loginRateAttempts, key)
	loginRateMu.Unlock()
}

// ResetLoginLimiter clears the login limiter. It is intended for tests and
// embedding. With a shared cache configured it bumps a generation counter so
// every instance sees the reset.
func ResetLoginLimiter() {
	loginRateMu.Lock()
	loginRateAttempts = make(map[string][]time.Time)
	loginRateMu.Unlock()
	if c := currentRateLimitCache(); c != nil {
		bumpCacheGeneration(c, "login")
	}
}

// ConfirmPassword checks the password of an authenticated user again before a
// sensitive change, under the login rate limit. limited reports that the limit
// was reached and the password was not checked.
func ConfirmPassword(r *http.Request, user *User, password string) (ok, limited bool) {
	if !allowLoginAttempt(r, user.Username) {
		return false, true
	}
	if !user.CheckPassword(password) {
		recordLoginFailure(r, user.Username)
		return false, false
	}
	resetLoginAttempts(r, user.Username)
	return true, false
}
