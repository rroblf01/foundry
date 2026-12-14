package sites

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/rroblf01/foundry/v3/db/sqlite"
	"github.com/rroblf01/foundry/v3/orm"
)

func sitesDB(t *testing.T) {
	t.Helper()
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "sites.db"))
	if err != nil {
		t.Fatal(err)
	}
	restore := orm.SetDatabase(connection)
	t.Cleanup(func() {
		_ = connection.Close()
		restore()
	})
	if _, err := connection.Exec(context.Background(), `CREATE TABLE django_site (id INTEGER PRIMARY KEY, domain TEXT NOT NULL, name TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
}

func TestMiddlewareResolvesSite(t *testing.T) {
	sitesDB(t)
	ctx := context.Background()
	if err := orm.Create(ctx, &Site{Domain: "example.com", Name: "Example"}); err != nil {
		t.Fatal(err)
	}
	handler := Middleware(MiddlewareOptions{Required: true})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		site, ok := FromContext(r.Context())
		if !ok {
			t.Fatal("site missing")
		}
		_, _ = w.Write([]byte(site.Name))
	}))
	request := httptest.NewRequest(http.MethodGet, "/", nil)
	request.Host = "example.com:8080"
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Body.String() != "Example" {
		t.Fatalf("body = %q", recorder.Body.String())
	}
	missingRequest := httptest.NewRequest(http.MethodGet, "/", nil)
	missingRequest.Host = "unknown.test"
	missing := httptest.NewRecorder()
	handler.ServeHTTP(missing, missingRequest)
	if missing.Code != http.StatusBadRequest {
		t.Fatalf("missing status = %d", missing.Code)
	}
	explicit := WithSite(context.Background(), &Site{Name: "Explicit"})
	request = httptest.NewRequest(http.MethodGet, "/", nil).WithContext(explicit)
	recorder = httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Body.String() != "Explicit" {
		t.Fatalf("explicit body = %q", recorder.Body.String())
	}
	if Host(httptest.NewRequest(http.MethodGet, "http://EXAMPLE.com:80/", nil)) != "example.com" {
		t.Fatal("Host did not normalize")
	}
}
