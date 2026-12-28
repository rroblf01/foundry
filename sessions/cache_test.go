package sessions

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v3/cache"
)

func TestCacheStoreRoundTrip(t *testing.T) {
	ctx := context.Background()
	store := NewCacheStore(cache.NewLocMemCache(""))
	values := map[string]any{"name": "alice", "count": float64(3), "active": true, "list": []any{"a", "b"}}
	if err := store.Save(ctx, "key", values); err != nil {
		t.Fatal(err)
	}
	loaded, found, err := store.Load(ctx, "key")
	if err != nil || !found {
		t.Fatalf("load = %v, %v, %v", loaded, found, err)
	}
	if loaded["name"] != "alice" || loaded["count"] != float64(3) || loaded["active"] != true {
		t.Fatalf("loaded = %v", loaded)
	}
	list, ok := loaded["list"].([]any)
	if !ok || len(list) != 2 || list[1] != "b" {
		t.Fatalf("list = %v", loaded["list"])
	}
	if err := store.Delete(ctx, "key"); err != nil {
		t.Fatal(err)
	}
	if _, found, err := store.Load(ctx, "key"); err != nil || found {
		t.Fatalf("after delete = %v, %v", found, err)
	}
}

func TestCacheStoreCorruptAndExpired(t *testing.T) {
	ctx := context.Background()
	backend := cache.NewLocMemCache("")
	store := NewCacheStore(backend)
	if err := backend.Set(ctx, store.sessionKey(ctx, "bad"), "not json", -1); err != nil {
		t.Fatal(err)
	}
	if values, found, err := store.Load(ctx, "bad"); err != nil || found || len(values) != 0 {
		t.Fatalf("corrupt = %v, %v, %v", values, found, err)
	}
	if backend.Has(ctx, store.sessionKey(ctx, "bad")) {
		t.Fatal("corrupt entry was not removed")
	}

	store.MaxAge = 5 * time.Millisecond
	if err := store.Save(ctx, "short", map[string]any{"a": "b"}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(20 * time.Millisecond)
	if _, found, err := store.Load(ctx, "short"); err != nil || found {
		t.Fatalf("expired = %v, %v", found, err)
	}
}

func TestCacheStorePrefixes(t *testing.T) {
	ctx := context.Background()
	backend := cache.NewLocMemCache("")
	first := NewCacheStore(backend)
	second := NewCacheStore(backend)
	second.Prefix = "other"
	if err := first.Save(ctx, "same", map[string]any{"value": "first"}); err != nil {
		t.Fatal(err)
	}
	if _, found, err := second.Load(ctx, "same"); err != nil || found {
		t.Fatalf("second prefix saw first store: %v, %v", found, err)
	}
	if err := second.Save(ctx, "same", map[string]any{"value": "second"}); err != nil {
		t.Fatal(err)
	}
	firstValues, _, _ := first.Load(ctx, "same")
	secondValues, _, _ := second.Load(ctx, "same")
	if firstValues["value"] != "first" || secondValues["value"] != "second" {
		t.Fatalf("values = %v / %v", firstValues, secondValues)
	}
}

func TestCacheStoreManager(t *testing.T) {
	store := NewCacheStore(cache.NewLocMemCache(""))
	manager := NewManager(store)
	handler := manager.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		session := FromContext(r)
		switch r.URL.Path {
		case "/set":
			session.Set("user", "alice")
			w.Write([]byte("set"))
		case "/get":
			value, ok := session.Get("user")
			if !ok {
				w.Write([]byte("none"))
				return
			}
			fmt.Fprintf(w, "user:%v", value)
		case "/delete":
			session.Delete("user")
			w.Write([]byte("deleted"))
		}
	}))
	first := serve(handler, http.MethodGet, "/set")
	cookie := sessionCookie(first)
	if cookie == nil {
		t.Fatal("no session cookie")
	}
	if second := serve(handler, http.MethodGet, "/get", cookie); second.Body.String() != "user:alice" {
		t.Fatalf("get = %q", second.Body.String())
	}
	if deleted := serve(handler, http.MethodGet, "/delete", cookie); deleted.Body.String() != "deleted" {
		t.Fatalf("delete = %q", deleted.Body.String())
	}
	if after := serve(handler, http.MethodGet, "/get", cookie); after.Body.String() != "none" {
		t.Fatalf("after delete = %q", after.Body.String())
	}
}

func TestCacheStoreInvalidateAll(t *testing.T) {
	ctx := context.Background()
	backend := cache.NewLocMemCache("")
	store := NewCacheStore(backend)
	if err := store.Save(ctx, "session-1", map[string]any{"user": "alice"}); err != nil {
		t.Fatal(err)
	}
	if values, found, err := store.Load(ctx, "session-1"); err != nil || !found || values["user"] != "alice" {
		t.Fatalf("before invalidation = %v, %v, %v", values, found, err)
	}
	if err := store.InvalidateAll(ctx); err != nil {
		t.Fatal(err)
	}
	if _, found, err := store.Load(ctx, "session-1"); err != nil || found {
		t.Fatalf("after invalidation = %v, %v", found, err)
	}
	if err := store.Save(ctx, "session-2", map[string]any{"user": "bob"}); err != nil {
		t.Fatal(err)
	}
	if values, found, err := store.Load(ctx, "session-2"); err != nil || !found || values["user"] != "bob" {
		t.Fatalf("new session = %v, %v, %v", values, found, err)
	}
	if err := store.InvalidateAll(ctx); err != nil {
		t.Fatal(err)
	}
	if _, found, err := store.Load(ctx, "session-2"); err != nil || found {
		t.Fatalf("second invalidation = %v, %v", found, err)
	}
}

func TestCookieSessionDecodesLazily(t *testing.T) {
	manager := NewCookieManager("lazy-cookie-secret")
	cookieValue, err := manager.codec.encode(map[string]any{"_auth_user_id": "42", "name": "ana"})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.AddCookie(&http.Cookie{Name: manager.CookieName, Value: cookieValue})
	session, err := manager.load(req)
	if err != nil {
		t.Fatal(err)
	}
	if session.loaded {
		t.Fatal("cookie session decoded before any access")
	}
	if value, ok := session.Get("name"); !ok || value != "ana" {
		t.Fatalf("lazy Get = %#v, %v", value, ok)
	}
	if !session.loaded {
		t.Fatal("cookie session did not load after Get")
	}
	if session.ID() != cookieValue {
		t.Fatalf("session ID = %q, want cookie", session.ID())
	}

	// Invalid cookies still behave like a fresh anonymous session on access.
	bad := httptest.NewRequest(http.MethodGet, "/", nil)
	bad.AddCookie(&http.Cookie{Name: manager.CookieName, Value: "broken.cookie"})
	invalid, err := manager.load(bad)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := invalid.Get("name"); ok || !invalid.Empty() || invalid.ID() != "" {
		t.Fatalf("invalid cookie did not reset: id=%q", invalid.ID())
	}

	// Mutating a lazy session preserves the existing values in the new cookie.
	lazy, err := manager.load(req)
	if err != nil {
		t.Fatal(err)
	}
	lazy.Set("theme", "dark")
	header := make(http.Header)
	if err := manager.save(header, req, lazy); err != nil {
		t.Fatal(err)
	}
	cookies := header.Values("Set-Cookie")
	if len(cookies) != 1 {
		t.Fatalf("Set-Cookie = %v", cookies)
	}
	parts := strings.SplitN(cookies[0], ";", 2)
	encoded, err := manager.codec.decode(strings.TrimPrefix(parts[0], manager.CookieName+"="))
	if err != nil || encoded["name"] != "ana" || encoded["theme"] != "dark" {
		t.Fatalf("saved session = %#v, %v", encoded, err)
	}
}
