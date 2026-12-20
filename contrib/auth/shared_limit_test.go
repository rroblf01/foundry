package auth

import (
	"context"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v3/cache"
	"github.com/rroblf01/foundry/v3/conf"
)

func configureLimitTest(t *testing.T, cacheBackend cache.Cache) {
	t.Helper()
	previous, ok := conf.Lookup()
	if ok {
		t.Cleanup(func() { _ = conf.Configure(*previous) })
	} else {
		t.Cleanup(conf.Reset)
	}
	if err := conf.Configure(conf.Settings{
		SecretKey: strings.Repeat("a", 32), Debug: true,
		Databases:               map[string]conf.Database{"default": {Engine: conf.EngineSQLite, Path: ":memory:"}},
		LoginRateLimit:          2,
		LoginRateWindow:         time.Minute,
		PasswordResetRateLimit:  2,
		PasswordResetRateWindow: time.Minute,
	}); err != nil {
		t.Fatal(err)
	}
	SetRateLimitCache(cacheBackend)
	ResetLoginLimiter()
	ResetPasswordResetLimiter()
	t.Cleanup(func() {
		SetRateLimitCache(nil)
		ResetLoginLimiter()
		ResetPasswordResetLimiter()
	})
}

func TestSharedLoginRateLimiterUsesCache(t *testing.T) {
	configureLimitTest(t, cache.NewLocMemCache("auth-test"))

	request := httptest.NewRequest("POST", "/accounts/login/", nil)
	request.RemoteAddr = "192.0.2.10:1234"
	if !allowLoginAttempt(request, "alice") {
		t.Fatal("first login attempt was rejected")
	}
	recordLoginFailure(request, "alice")
	recordLoginFailure(request, "alice")
	if allowLoginAttempt(request, "alice") {
		t.Fatal("login limiter did not block after failures in shared cache")
	}
	if !allowLoginAttempt(request, "bob") {
		t.Fatal("limiter blocked a different user")
	}
	ResetLoginLimiter()
	if !allowLoginAttempt(request, "alice") {
		t.Fatal("reset did not invalidate shared login limit")
	}

	if !allowPasswordReset("alice@example.com") || !allowPasswordReset("alice@example.com") {
		t.Fatal("password reset limit rejected requests within budget")
	}
	if allowPasswordReset("alice@example.com") {
		t.Fatal("password reset limiter did not use shared cache")
	}
	ResetPasswordResetLimiter()
	if !allowPasswordReset("alice@example.com") {
		t.Fatal("reset did not invalidate shared password-reset limit")
	}
}

func TestSharedRateLimiterFallsBackWhenCacheFails(t *testing.T) {
	configureLimitTest(t, failingCache{})
	request := httptest.NewRequest("POST", "/accounts/login/", nil)
	request.RemoteAddr = "192.0.2.11:1234"
	recordLoginFailure(request, "carol")
	recordLoginFailure(request, "carol")
	if allowLoginAttempt(request, "carol") {
		t.Fatal("in-memory fallback did not enforce the login limit")
	}
}

type failingCache struct{}

func (failingCache) Get(context.Context, string) (any, bool) { return "corrupt", true }
func (failingCache) Set(context.Context, string, any, time.Duration) error {
	return errTestCache
}
func (failingCache) Add(context.Context, string, any, time.Duration) (bool, error) {
	return false, errTestCache
}
func (failingCache) Delete(context.Context, string) error { return errTestCache }
func (failingCache) GetMany(context.Context, []string) (map[string]any, error) {
	return nil, errTestCache
}
func (failingCache) SetMany(context.Context, map[string]any, time.Duration) error {
	return errTestCache
}
func (failingCache) DeleteMany(context.Context, []string) error { return errTestCache }
func (failingCache) Has(context.Context, string) bool           { return false }
func (failingCache) Touch(context.Context, string, time.Duration) bool {
	return false
}
func (failingCache) Incr(context.Context, string, int64) (int64, error) { return 0, errTestCache }
func (failingCache) Decr(context.Context, string, int64) (int64, error) { return 0, errTestCache }
func (failingCache) Clear(context.Context) error                        { return errTestCache }

var errTestCache = errors.New("cache unavailable")
