package sessions

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v3/conf"
	"github.com/rroblf01/foundry/v3/db/postgres"
	"github.com/rroblf01/foundry/v3/db/sqlite"
	"github.com/rroblf01/foundry/v3/internal/testenv"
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

func assertUserSessionsDeleted(t *testing.T, store *DBStore, ctx context.Context) {
	t.Helper()
	values := map[string]any{"_auth_user_id": "7", "extra": "one"}
	if err := store.Save(ctx, "alice-one", values); err != nil {
		t.Fatal(err)
	}
	if err := store.Save(ctx, "alice-two", map[string]any{"_auth_user_id": float64(7)}); err != nil {
		t.Fatal(err)
	}
	if err := store.Save(ctx, "bob", map[string]any{"_auth_user_id": "8"}); err != nil {
		t.Fatal(err)
	}
	if err := store.DeleteUserSessions(ctx, "7"); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"alice-one", "alice-two"} {
		if _, found, err := store.Load(ctx, key); err != nil || found {
			t.Errorf("%s survived: %v, %v", key, found, err)
		}
	}
	if _, found, err := store.Load(ctx, "bob"); err != nil || !found {
		t.Errorf("unrelated session was removed: %v, %v", found, err)
	}
}

func TestDBStoreDeleteUserSessionsSQLite(t *testing.T) {
	ctx := context.Background()
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "user-sessions.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	store, err := NewDBStore(ctx, connection)
	if err != nil {
		t.Fatal(err)
	}
	assertUserSessionsDeleted(t, store, ctx)
}

func TestDBStoreDeleteUserSessionsPostgres(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		testenv.Skip(t, "TEST_DATABASE_URL", "set TEST_DATABASE_URL to run PostgreSQL session tests")
	}
	ctx := context.Background()
	pool, err := postgres.OpenDSN(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	store, err := NewDBStore(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "DELETE FROM foundry_session"); err != nil {
		t.Fatal(err)
	}
	assertUserSessionsDeleted(t, store, ctx)
}

func TestDBStoreDeleteExpired(t *testing.T) {
	ctx := context.Background()
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "expired.db"))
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
	store.MaxAge = time.Hour
	if err := store.Save(ctx, "valid", map[string]any{"a": 2}); err != nil {
		t.Fatal(err)
	}
	count, err := store.DeleteExpired(ctx)
	if err != nil || count != 1 {
		t.Fatalf("deleted = %d, %v", count, err)
	}
	if _, found, err := store.Load(ctx, "expired"); err != nil || found {
		t.Fatalf("expired survived: %v, %v", found, err)
	}
	if _, found, err := store.Load(ctx, "valid"); err != nil || !found {
		t.Fatalf("valid removed: %v, %v", found, err)
	}
}

func TestStreamingSessionMiddleware(t *testing.T) {
	manager := NewCookieManager("super-secret")
	handler := manager.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		session := FromContext(r)
		if session == nil {
			t.Fatal("session missing from context")
		}
		session.Set("stream", "yes")
		flusher, ok := w.(http.Flusher)
		if !ok {
			t.Error("streaming handler has no Flusher")
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.Write([]byte("one"))
		flusher.Flush()
		w.Write([]byte("two"))
	}))
	request := httptest.NewRequest(http.MethodGet, "/", nil)
	request.Header.Set("Accept", "text/event-stream")
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Body.String() != "onetwo" {
		t.Fatalf("body = %q", recorder.Body.String())
	}
	if !recorder.Flushed {
		t.Fatal("flush was not forwarded")
	}
	if cookie := sessionCookie(recorder); cookie == nil {
		t.Fatal("streaming response did not set a session cookie")
	}
}

type streamingCapabilityWriter struct {
	http.ResponseWriter
	hijacked bool
	pushed   string
	readFrom bool
}

func (w *streamingCapabilityWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	w.hijacked = true
	return nil, nil, errors.New("hijack test")
}

func (w *streamingCapabilityWriter) Push(target string, _ *http.PushOptions) error {
	w.pushed = target
	return nil
}

func (w *streamingCapabilityWriter) ReadFrom(reader io.Reader) (int64, error) {
	w.readFrom = true
	return io.Copy(w.ResponseWriter, reader)
}

func TestStreamingSessionPreservesWriterCapabilities(t *testing.T) {
	manager := NewCookieManager("super-secret")
	handler := manager.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hijacker, ok := w.(http.Hijacker)
		if !ok {
			t.Error("Hijacker missing")
		}
		pusher, ok := w.(http.Pusher)
		if !ok {
			t.Error("Pusher missing")
		}
		readerFrom, ok := w.(io.ReaderFrom)
		if !ok {
			t.Error("ReaderFrom missing")
		}
		if hijacker != nil {
			if _, _, err := hijacker.Hijack(); err == nil {
				t.Error("Hijack did not forward")
			}
		}
		if pusher != nil {
			if err := pusher.Push("/app.js", nil); err != nil {
				t.Error(err)
			}
		}
		if readerFrom != nil {
			if _, err := readerFrom.ReadFrom(strings.NewReader("body")); err != nil {
				t.Error(err)
			}
		}
	}))
	writer := &streamingCapabilityWriter{ResponseWriter: httptest.NewRecorder()}
	request := httptest.NewRequest(http.MethodGet, "/", nil)
	request.Header.Set("Accept", "text/event-stream")
	handler.ServeHTTP(writer, request)
	if !writer.hijacked || writer.pushed != "/app.js" || !writer.readFrom {
		t.Fatalf("capabilities = hijack:%v push:%q readFrom:%v", writer.hijacked, writer.pushed, writer.readFrom)
	}
	if recorder, ok := writer.ResponseWriter.(*httptest.ResponseRecorder); ok && recorder.Body.String() != "body" {
		t.Fatalf("body = %q", recorder.Body.String())
	}
}

type hijackTrackingWriter struct {
	http.ResponseWriter
	hijacks int
	wrote   bool
}

func (w *hijackTrackingWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	w.hijacks++
	server, client := net.Pipe()
	_ = client.Close()
	return server, bufio.NewReadWriter(bufio.NewReader(server), bufio.NewWriter(server)), nil
}

func (w *hijackTrackingWriter) WriteHeader(status int) {
	w.wrote = true
	w.ResponseWriter.WriteHeader(status)
}

func (w *hijackTrackingWriter) Write(data []byte) (int, error) {
	w.wrote = true
	return w.ResponseWriter.Write(data)
}

func TestStreamingSessionDoesNotWriteAfterHijack(t *testing.T) {
	manager := NewCookieManager("super-secret")
	handler := manager.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hijacker, ok := w.(http.Hijacker)
		if !ok {
			t.Fatal("Hijacker missing")
		}
		connection, _, err := hijacker.Hijack()
		if err != nil {
			t.Fatalf("Hijack: %v", err)
		}
		_ = connection.Close()
	}))
	request := httptest.NewRequest(http.MethodGet, "/ws", nil)
	request.Header.Set("Connection", "Upgrade")
	request.Header.Set("Upgrade", "websocket")
	writer := &hijackTrackingWriter{ResponseWriter: httptest.NewRecorder()}
	handler.ServeHTTP(writer, request)
	if writer.hijacks != 1 {
		t.Fatalf("hijacks = %d, want 1", writer.hijacks)
	}
	if writer.wrote {
		t.Fatal("session middleware wrote a response after Hijack")
	}
}

func TestManagerReadsSecureCookieSetting(t *testing.T) {
	previous, ok := conf.Lookup()
	if ok {
		defer func() { _ = conf.Configure(*previous) }()
	} else {
		defer conf.Reset()
	}
	if err := conf.Configure(conf.Settings{
		SecretKey: strings.Repeat("a", 32), Debug: true,
		Databases:           map[string]conf.Database{"default": {Engine: conf.EngineSQLite, Path: ":memory:"}},
		SessionCookieSecure: true,
	}); err != nil {
		t.Fatal(err)
	}
	if manager := NewManager(nil); !manager.Secure {
		t.Fatal("NewManager ignored SessionCookieSecure")
	}
	if manager := NewCookieManager("secret"); !manager.Secure {
		t.Fatal("NewCookieManager ignored SessionCookieSecure")
	}
}
