package redirects

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3/db/sqlite"
	"github.com/rroblf01/foundry/v3/orm"
)

func redirectsDB(t *testing.T) {
	t.Helper()
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "redirects.db"))
	if err != nil {
		t.Fatal(err)
	}
	restore := orm.SetDatabase(connection)
	t.Cleanup(func() {
		_ = connection.Close()
		restore()
	})
	if _, err := connection.Exec(context.Background(), `CREATE TABLE django_redirect (id INTEGER PRIMARY KEY, old_path TEXT NOT NULL UNIQUE, new_path TEXT NOT NULL, permanent INTEGER NOT NULL DEFAULT 1, created TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
}

func TestMiddlewareRedirects(t *testing.T) {
	redirectsDB(t)
	ctx := context.Background()
	for _, redirect := range []*Redirect{
		{OldPath: "/old/", NewPath: "/new/", Permanent: true},
		{OldPath: "/temp", NewPath: "/target", Permanent: true},
		{OldPath: "/loop", NewPath: "/loop", Permanent: true},
	} {
		if err := orm.Create(ctx, redirect); err != nil {
			t.Fatal(err)
		}
	}
	temp, err := orm.Objects[Redirect]().Get(ctx, "OldPath", "/temp")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := orm.Objects[Redirect]().Filter("ID", temp.ID).Update(ctx, "Permanent", false); err != nil {
		t.Fatal(err)
	}
	handler := Middleware(nil)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	cases := []struct {
		path     string
		status   int
		location string
	}{
		{"/old/?a=1", http.StatusMovedPermanently, "/new/?a=1"},
		{"/old", http.StatusMovedPermanently, "/new/"},
		{"/temp/", http.StatusFound, "/target"},
		{"/loop", http.StatusNoContent, ""},
		{"/missing", http.StatusNoContent, ""},
	}
	for _, test := range cases {
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, test.path, nil))
		if recorder.Code != test.status {
			t.Errorf("%s status = %d, want %d", test.path, recorder.Code, test.status)
		}
		if test.location != "" && recorder.Header().Get("Location") != test.location {
			t.Errorf("%s location = %q, want %q", test.path, recorder.Header().Get("Location"), test.location)
		}
	}
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/old/", nil))
	if recorder.Code != http.StatusNoContent {
		t.Errorf("POST status = %d", recorder.Code)
	}
	handler = Middleware(func(context.Context, string) (*Redirect, error) {
		return nil, context.Canceled
	})(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	recorder = httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/x", nil))
	if recorder.Code != http.StatusInternalServerError || !strings.Contains(recorder.Body.String(), "failed") {
		t.Fatalf("lookup error = %d %q", recorder.Code, recorder.Body.String())
	}
}
