package sessions

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/rroblf01/foundry/db/sqlite"
)

func serve(handler http.Handler, method, target string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, target, nil)
	for _, cookie := range cookies {
		request.AddCookie(cookie)
	}
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	return recorder
}

func sessionCookie(recorder *httptest.ResponseRecorder) *http.Cookie {
	for _, cookie := range recorder.Result().Cookies() {
		if cookie.Name == "sessionid" && cookie.Value != "" {
			return cookie
		}
	}
	return nil
}

func TestCookieManager(t *testing.T) {
	manager := NewCookieManager("super-secret")
	handler := manager.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		session := FromContext(r)
		if session == nil {
			t.Fatal("session missing from context")
		}
		if value, ok := session.Get("user"); ok {
			fmt.Fprintf(w, "user:%v", value)
			return
		}
		session.Set("user", 42)
		w.Write([]byte("set"))
	}))

	first := serve(handler, http.MethodGet, "/")
	if first.Body.String() != "set" {
		t.Fatalf("first = %q", first.Body.String())
	}
	cookie := sessionCookie(first)
	if cookie == nil {
		t.Fatal("no session cookie")
	}
	second := serve(handler, http.MethodGet, "/", cookie)
	if second.Body.String() != "user:42" {
		t.Errorf("second = %q", second.Body.String())
	}

	tampered := &http.Cookie{Name: cookie.Name, Value: cookie.Value + "x"}
	third := serve(handler, http.MethodGet, "/", tampered)
	if third.Body.String() != "set" {
		t.Errorf("tampered cookie = %q", third.Body.String())
	}
}

func TestDBManager(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "sessions.db")
	connection, err := sqlite.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	store, err := NewDBStore(ctx, connection)
	if err != nil {
		t.Fatalf("store: %v", err)
	}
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
	second := serve(handler, http.MethodGet, "/get", cookie)
	if second.Body.String() != "user:alice" {
		t.Fatalf("get = %q", second.Body.String())
	}
	deleted := serve(handler, http.MethodGet, "/delete", cookie)
	if deleted.Body.String() != "deleted" {
		t.Fatalf("delete = %q", deleted.Body.String())
	}
	after := serve(handler, http.MethodGet, "/get", cookie)
	if after.Body.String() != "none" {
		t.Errorf("after delete = %q", after.Body.String())
	}
	if values, found, err := store.Load(ctx, cookie.Value); err != nil || found || len(values) != 0 {
		t.Errorf("store after delete = %v, %v, %v", values, found, err)
	}
}

func TestDBStoreExpiry(t *testing.T) {
	ctx := context.Background()
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "expiry.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	store, err := NewDBStore(ctx, connection)
	if err != nil {
		t.Fatal(err)
	}
	store.MaxAge = -time.Hour
	if err := store.Save(ctx, "expired", map[string]any{"a": 1}); err != nil {
		t.Fatal(err)
	}
	values, found, err := store.Load(ctx, "expired")
	if err != nil {
		t.Fatal(err)
	}
	if found || len(values) != 0 {
		t.Errorf("expired session was loaded: %v", values)
	}
}

func TestDBStoreRoundTrip(t *testing.T) {
	ctx := context.Background()
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "roundtrip.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	store, err := NewDBStore(ctx, connection)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Save(ctx, "key", map[string]any{"name": "alice", "n": "1"}); err != nil {
		t.Fatal(err)
	}
	values, found, err := store.Load(ctx, "key")
	if err != nil || !found {
		t.Fatalf("load = %v, %v, %v", values, found, err)
	}
	if values["name"] != "alice" {
		t.Errorf("values = %v", values)
	}
	if err := store.Save(ctx, "key", map[string]any{"name": "bob"}); err != nil {
		t.Fatal(err)
	}
	values, found, err = store.Load(ctx, "key")
	if _, exists := values["n"]; err != nil || !found || values["name"] != "bob" || exists {
		t.Errorf("updated values = %v, %v, %v", values, found, err)
	}
}
