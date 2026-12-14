package flatpages

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3/db/sqlite"
	"github.com/rroblf01/foundry/v3/orm"
	"github.com/rroblf01/foundry/v3/templates"
	"github.com/rroblf01/foundry/v3/views"
	"github.com/rroblf01/foundry/v3/web"
)

func flatDB(t *testing.T) {
	t.Helper()
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "flat.db"))
	if err != nil {
		t.Fatal(err)
	}
	restore := orm.SetDatabase(connection)
	t.Cleanup(func() {
		_ = connection.Close()
		restore()
	})
	if _, err := connection.Exec(context.Background(), `CREATE TABLE django_flatpage (id INTEGER PRIMARY KEY, url TEXT NOT NULL UNIQUE, title TEXT NOT NULL, content TEXT NOT NULL DEFAULT '', template_name TEXT NOT NULL DEFAULT 'flatpages/default.html', login_required INTEGER NOT NULL DEFAULT 0)`); err != nil {
		t.Fatal(err)
	}
}

func TestView(t *testing.T) {
	flatDB(t)
	if err := orm.Create(context.Background(), &FlatPage{URL: "/about/", Title: "About", Content: "<b>Hello</b>", TemplateName: "flat.html"}); err != nil {
		t.Fatal(err)
	}
	engine := templates.New()
	if _, err := engine.Parse("flat.html", `{{ flatpage.Title }}|{{ flatpage.Content }}`); err != nil {
		t.Fatal(err)
	}
	views.Engine = engine
	t.Cleanup(func() { views.Engine = nil })
	handler := View(nil)
	recorder := httptest.NewRecorder()
	handler(recorder, &web.Request{Request: httptest.NewRequest(http.MethodGet, "/about", nil), Params: map[string]string{}})
	if recorder.Code != http.StatusOK || !strings.Contains(recorder.Body.String(), "About") {
		t.Fatalf("body = %d %q", recorder.Code, recorder.Body.String())
	}
	recorder = httptest.NewRecorder()
	handler(recorder, &web.Request{Request: httptest.NewRequest(http.MethodGet, "/missing/", nil), Params: map[string]string{}})
	if recorder.Code != http.StatusNotFound {
		t.Fatalf("missing status = %d", recorder.Code)
	}
	if err := orm.Create(context.Background(), &FlatPage{URL: "/private/", Title: "Private", TemplateName: "flat.html", LoginRequired: true}); err != nil {
		t.Fatal(err)
	}
	recorder = httptest.NewRecorder()
	handler(recorder, &web.Request{Request: httptest.NewRequest(http.MethodGet, "/private/", nil), Params: map[string]string{}})
	if recorder.Code != http.StatusFound || !strings.Contains(recorder.Header().Get("Location"), "/accounts/login/") {
		t.Fatalf("login redirect = %d %q", recorder.Code, recorder.Header().Get("Location"))
	}
}
