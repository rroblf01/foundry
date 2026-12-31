package debugtoolbar

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3/conf"
	"github.com/rroblf01/foundry/v3/db/sqlite"
	"github.com/rroblf01/foundry/v3/orm"
	"github.com/rroblf01/foundry/v3/templates"
)

type note struct {
	orm.Model
	Title string `foundry:"CharField,max_length=20"`
}

func (note) Meta() orm.Meta { return orm.Meta{TableName: "toolbar_note"} }

func TestToolbar(t *testing.T) {
	if err := conf.Configure(conf.Settings{Debug: true, SecretKey: strings.Repeat("k", 32), Databases: map[string]conf.Database{"default": {Engine: conf.EngineSQLite, Path: ":memory:"}}}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(conf.Reset)
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = connection.Close() })

	restoreDB := orm.SetDatabase(connection)
	t.Cleanup(restoreDB)
	orm.Register[note]()
	if _, err := connection.Exec(context.Background(), "CREATE TABLE toolbar_note (id INTEGER PRIMARY KEY, title TEXT NOT NULL)"); err != nil {
		t.Fatal(err)
	}

	engine := templates.New()
	app := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/json" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"body":"</body>"}`)
			return
		}
		for i := range repeated {
			if _, err := orm.Objects[note]().Filter("ID", i).All(r.Context()); err != nil {
				t.Error(err)
				return
			}
		}
		w.WriteHeader(http.StatusAccepted)
		_ = engine.RenderRequest(w, "missing", nil, r)
		_, _ = io.WriteString(w, "<html><body><p>page</p></body></html>")
	})
	handler := Middleware{}.Process(app)
	get := func(path, remote string) *httptest.ResponseRecorder {
		request := httptest.NewRequest(http.MethodGet, path, nil)
		request.RemoteAddr = remote
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, request)
		return recorder
	}

	page := get("/", "127.0.0.1:5000")
	body := page.Body.String()
	for _, want := range []string{"<p>page</p><details id=\"foundry-toolbar\">", "4 queries in", "4 similar queries", "toolbar_note"} {
		if !strings.Contains(body, want) {
			t.Errorf("no %q in %s", want, body)
		}
	}
	if page.Code != http.StatusAccepted || page.Header().Get("Content-Length") != strconv.Itoa(len(body)) {
		t.Errorf("status = %d, length = %s of %d", page.Code, page.Header().Get("Content-Length"), len(body))
	}
	for name, response := range map[string]*httptest.ResponseRecorder{
		"remote client": get("/", "203.0.113.9:5000"),
		"JSON":          get("/json", "127.0.0.1:5000"),
	} {
		if strings.Contains(response.Body.String(), "foundry-toolbar") {
			t.Errorf("%s got the toolbar", name)
		}
	}
}
