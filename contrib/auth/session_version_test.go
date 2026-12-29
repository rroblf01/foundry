package auth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/rroblf01/foundry/v3/cache"
	"github.com/rroblf01/foundry/v3/sessions"
	"github.com/rroblf01/foundry/v3/web"
)

func TestSessionVersioningRevocation(t *testing.T) {
	_, ctx := setup(t)
	user, err := CreateUser(ctx, "dora", "dora@example.com", "pw")
	if err != nil {
		t.Fatal(err)
	}
	versionStore := NewCacheSessionVersionStore(cache.NewLocMemCache(""))
	restoreVersioning := SetSessionVersioning(versionStore)
	defer restoreVersioning()

	manager := sessions.NewCookieManager("a-secret-key-long-enough-for-session-signing")
	mux := http.NewServeMux()
	mux.HandleFunc("/login", func(w http.ResponseWriter, r *http.Request) {
		if err := Login(w, &web.Request{Request: r}, user); err != nil {
			t.Errorf("login: %v", err)
			return
		}
		w.Write([]byte("logged"))
	})
	mux.HandleFunc("/whoami", func(w http.ResponseWriter, r *http.Request) {
		if current, ok := CurrentUser(&web.Request{Request: r}); ok {
			w.Write([]byte(current.Username))
			return
		}
		w.Write([]byte("anon"))
	})
	handler := manager.Middleware(Middleware(mux))

	loginAs := func() *http.Cookie {
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/login", nil))
		for _, cookie := range recorder.Result().Cookies() {
			if cookie.Name == "sessionid" && cookie.Value != "" {
				return cookie
			}
		}
		t.Fatal("missing session cookie")
		return nil
	}
	whoami := func(cookie *http.Cookie) string {
		request := httptest.NewRequest(http.MethodGet, "/whoami", nil)
		request.AddCookie(cookie)
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, request)
		return recorder.Body.String()
	}

	first := loginAs()
	second := loginAs()
	if got := whoami(first); got != "dora" {
		t.Fatalf("first session = %q", got)
	}
	if got := whoami(second); got != "dora" {
		t.Fatalf("second session = %q", got)
	}
	if err := RevokeUserSessions(ctx, user.ID); err != nil {
		t.Fatal(err)
	}
	if got := whoami(first); got != "anon" {
		t.Fatalf("first session after revoke = %q", got)
	}
	if got := whoami(second); got != "anon" {
		t.Fatalf("second session after revoke = %q", got)
	}
	version, err := versionStore.SessionVersion(ctx, user.ID)
	if err != nil || version != 1 {
		t.Fatalf("version = %d, err=%v", version, err)
	}
	fresh := loginAs()
	if got := whoami(fresh); got != "dora" {
		t.Fatalf("fresh session = %q", got)
	}
	if err := RevokeSession(ctx, sessions.NewCacheStore(cache.NewLocMemCache("")), "missing"); err != nil {
		t.Fatalf("RevokeSession delete missing key: %v", err)
	}
	if _, err := versionStore.IncrementSessionVersion(ctx, 0); err != nil {
		t.Fatalf("increment zero user: %v", err)
	}
}

func TestSessionVersionStoreTieredUsesL2AndInvalidValues(t *testing.T) {
	l1 := cache.NewLocMemCache("")
	l2 := cache.NewLocMemCache("")
	tiered := cache.NewTieredCache(l1, l2)
	store := NewCacheSessionVersionStore(tiered)
	ctx := context.Background()
	if version, err := store.SessionVersion(ctx, 42); err != nil || version != 0 {
		t.Fatalf("initial = %d, %v", version, err)
	}
	if version, err := store.IncrementSessionVersion(ctx, 42); err != nil || version != 1 {
		t.Fatalf("increment = %d, %v", version, err)
	}
	if err := l1.Set(ctx, store.key(42), "bad", 0); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SessionVersion(ctx, 42); err != nil {
		// The tiered cache prefers L2, so the corrupted L1 value is ignored.
		t.Fatalf("L2 version lookup failed: %v", err)
	}
	plain := NewCacheSessionVersionStore(cache.NewLocMemCache(""))
	_ = plain.Cache.Set(ctx, plain.key(7), "not-a-number", 0)
	if _, err := plain.SessionVersion(ctx, 7); err == nil {
		t.Fatal("invalid cached version accepted")
	}
	if _, err := (*CacheSessionVersionStore)(nil).SessionVersion(ctx, 1); err == nil {
		t.Fatal("nil store accepted")
	}
	if err := RevokeSession(ctx, nil, "id"); err == nil {
		t.Fatal("nil store accepted")
	}
	if err := RevokeSession(ctx, sessions.NewCacheStore(cache.NewLocMemCache("")), ""); err == nil {
		t.Fatal("empty session id accepted")
	}
	if err := RevokeUserSessions(ctx, 0); err == nil {
		t.Fatal("zero user id accepted")
	}
}
