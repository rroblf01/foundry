package audit

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v3/db/sqlite"
)

func testLog(t *testing.T) *Log {
	t.Helper()
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "audit.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = connection.Close() })
	log := NewLog(connection)
	if err := log.Install(context.Background()); err != nil {
		t.Fatal(err)
	}
	return log
}

func TestRecordAndList(t *testing.T) {
	log := testLog(t)
	ctx := context.Background()
	now := time.Now().UTC()
	entries := []Entry{
		{ActorID: 1, Actor: "ada", Action: "create", ObjectType: "post", ObjectID: "1", Changes: `{"title":"a"}`, IP: "127.0.0.1", CreatedAt: now.Add(-2 * time.Hour)},
		{ActorID: 1, Actor: "ada", Action: "update", ObjectType: "post", ObjectID: "1", CreatedAt: now.Add(-time.Hour)},
		{ActorID: 2, Actor: "bob", Action: "delete", ObjectType: "post", ObjectID: "2", CreatedAt: now},
	}
	for _, entry := range entries {
		if _, err := log.Record(ctx, entry); err != nil {
			t.Fatal(err)
		}
	}
	items, err := log.List(ctx, Filter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 3 || items[0].Actor != "bob" || items[1].Action != "update" {
		t.Fatalf("items = %+v", items)
	}
	items, err = log.List(ctx, Filter{ActorID: 1})
	if err != nil || len(items) != 2 {
		t.Fatalf("actor filter = %+v, %v", items, err)
	}
	items, err = log.List(ctx, Filter{Action: "delete", ObjectType: "post", ObjectID: "2"})
	if err != nil || len(items) != 1 || items[0].Actor != "bob" {
		t.Fatalf("object filter = %+v, %v", items, err)
	}
	items, err = log.List(ctx, Filter{Since: now.Add(-30 * time.Minute)})
	if err != nil || len(items) != 1 {
		t.Fatalf("since = %+v, %v", items, err)
	}
	items, err = log.List(ctx, Filter{Limit: 1, Offset: 1})
	if err != nil || len(items) != 1 || items[0].Action != "update" {
		t.Fatalf("page = %+v, %v", items, err)
	}
	if _, err := log.Record(ctx, Entry{}); err == nil {
		t.Fatal("empty action accepted")
	}
}

func TestMiddleware(t *testing.T) {
	log := testLog(t)
	options := MiddlewareOptions{
		TrustForwardedFor: true,
		Actor: func(r *http.Request) (int64, string) {
			return 7, r.Header.Get("X-Actor")
		},
		Action: func(r *http.Request) string {
			return r.Method + " " + r.URL.Path
		},
	}
	handler := Middleware(log, options)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusCreated)
	}))
	post := httptest.NewRequest(http.MethodPost, "/posts/42/", nil)
	post.Header.Set("X-Actor", "ada")
	post.Header.Set("X-Forwarded-For", "203.0.113.9, 10.0.0.1")
	post.RemoteAddr = "127.0.0.1:9999"
	handler.ServeHTTP(httptest.NewRecorder(), post)

	get := httptest.NewRequest(http.MethodGet, "/posts/42/", nil)
	handler.ServeHTTP(httptest.NewRecorder(), get)

	items, err := log.List(context.Background(), Filter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 {
		t.Fatalf("items = %+v", items)
	}
	entry := items[0]
	if entry.ActorID != 7 || entry.Actor != "ada" || entry.IP != "203.0.113.9" {
		t.Fatalf("entry = %+v", entry)
	}
	if entry.Action != "POST /posts/42/" || entry.ObjectType != "posts" || entry.ObjectID != "42" {
		t.Fatalf("entry = %+v", entry)
	}
}
