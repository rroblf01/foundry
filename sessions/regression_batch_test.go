package sessions

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v3/cache"
	"github.com/rroblf01/foundry/v3/db/sqlite"
)

func TestSessionCycleKeyRotatesCookieAndDeletesOldKey(t *testing.T) {
	ctx := context.Background()
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "cycle.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	store, err := NewDBStore(ctx, connection)
	if err != nil {
		t.Fatal(err)
	}
	manager := NewManager(store)
	handler := manager.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		session := FromContext(r)
		if session == nil {
			t.Fatal("session missing")
		}
		if r.URL.Path == "/init" {
			session.Set("anon", "one")
		} else {
			if err := session.CycleKey(); err != nil {
				t.Fatal(err)
			}
			session.Set("user", "alice")
		}
		_, _ = w.Write([]byte("ok"))
	}))
	first := serve(handler, http.MethodGet, "/init")
	cookie1 := sessionCookie(first)
	if cookie1 == nil {
		t.Fatal("first session cookie missing")
	}
	second := serve(handler, http.MethodGet, "/rotate", cookie1)
	cookie2 := sessionCookie(second)
	if cookie2 == nil || cookie2.Value == cookie1.Value {
		t.Fatalf("session key was not rotated: %v -> %v", cookie1, cookie2)
	}
	if _, found, err := store.Load(ctx, cookie1.Value); err != nil || found {
		t.Fatalf("old session key still present: found=%v err=%v", found, err)
	}
	if values, found, err := store.Load(ctx, cookie2.Value); err != nil || !found || values["user"] != "alice" {
		t.Fatalf("new session = %v, %v, %v", values, found, err)
	}
}

func TestCacheStoreInvalidateAllGenerationPersists(t *testing.T) {
	backend := cache.NewLocMemCache("")
	backend.DefaultTimeout = 2 * time.Millisecond
	store := NewCacheStore(backend)
	store.MaxAge = time.Hour
	ctx := context.Background()
	if err := store.Save(ctx, "old", map[string]any{"user": "alice"}); err != nil {
		t.Fatal(err)
	}
	if err := store.InvalidateAll(ctx); err != nil {
		t.Fatal(err)
	}
	time.Sleep(10 * time.Millisecond)
	if _, found, err := store.Load(ctx, "old"); err != nil || found {
		t.Fatalf("invalidated session resurrected after generation TTL: found=%v err=%v", found, err)
	}
}

func TestSessionMiddlewareSetsVaryCookie(t *testing.T) {
	manager := NewCookieManager("secret")
	handler := manager.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/write" {
			FromContext(r).Set("user", 1)
		}
		_, _ = w.Write([]byte("ok"))
	}))
	anonymous := httptest.NewRecorder()
	handler.ServeHTTP(anonymous, httptest.NewRequest(http.MethodGet, "/", nil))
	if strings.Contains(anonymous.Header().Get("Vary"), "Cookie") {
		t.Fatalf("anonymous Vary = %q", anonymous.Header().Get("Vary"))
	}
	written := httptest.NewRecorder()
	handler.ServeHTTP(written, httptest.NewRequest(http.MethodGet, "/write", nil))
	if !strings.Contains(written.Header().Get("Vary"), "Cookie") {
		t.Fatalf("modified Vary = %q", written.Header().Get("Vary"))
	}
	cookie := sessionCookie(written)
	if cookie == nil {
		t.Fatal("modified response did not set session cookie")
	}
	withCookie := httptest.NewRequest(http.MethodGet, "/", nil)
	withCookie.AddCookie(cookie)
	returning := httptest.NewRecorder()
	handler.ServeHTTP(returning, withCookie)
	if !strings.Contains(returning.Header().Get("Vary"), "Cookie") {
		t.Fatalf("returning Vary = %q", returning.Header().Get("Vary"))
	}
}
