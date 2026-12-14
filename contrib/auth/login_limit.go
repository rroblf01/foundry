package auth

import (
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/rroblf01/foundry/v3/conf"
)

var (
	loginRateMu       sync.Mutex
	loginRateAttempts = make(map[string][]time.Time)
	loginNow          = time.Now
)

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
	return username + "\x1f" + host
}

// allowLoginAttempt reports whether the user/IP may try to log in. Zero or a
// negative limit disables the limiter.
func allowLoginAttempt(r *http.Request, username string) bool {
	limit, window := loginRateConfig()
	if limit <= 0 {
		return true
	}
	key := loginAttemptKey(r, username)
	now := loginNow()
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
	limit, _ := loginRateConfig()
	if limit <= 0 {
		return
	}
	key := loginAttemptKey(r, username)
	loginRateMu.Lock()
	loginRateAttempts[key] = append(loginRateAttempts[key], loginNow())
	loginRateMu.Unlock()
}

func resetLoginAttempts(r *http.Request, username string) {
	key := loginAttemptKey(r, username)
	loginRateMu.Lock()
	delete(loginRateAttempts, key)
	loginRateMu.Unlock()
}

// ResetLoginLimiter clears the in-memory login limiter. It is intended for
// tests and embedding.
func ResetLoginLimiter() {
	loginRateMu.Lock()
	loginRateAttempts = make(map[string][]time.Time)
	loginRateMu.Unlock()
}
