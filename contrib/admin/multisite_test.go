package admin

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v2/contrib/auth"
	"github.com/rroblf01/foundry/v2/db/sqlite"
	"github.com/rroblf01/foundry/v2/orm"
	"github.com/rroblf01/foundry/v2/sessions"
	"github.com/rroblf01/foundry/v2/web"
)

func TestSitesHaveIndependentRegistries(t *testing.T) {
	first := NewSite("First")
	second := NewSite("Second")
	if err := RegisterOn[adminItem](first, Options{VerboseName: "First items", ListDisplay: []string{"Name"}}); err != nil {
		t.Fatal(err)
	}
	if err := RegisterOn[adminItem](second, Options{VerboseName: "Second items", ListDisplay: []string{"Active"}}); err != nil {
		t.Fatal(err)
	}
	if admin, ok := first.Lookup("admin", "adminitem"); !ok || admin.VerboseName != "First items" {
		t.Fatalf("first lookup = %+v, %v", admin, ok)
	}
	if admin, ok := second.Lookup("admin", "adminitem"); !ok || admin.VerboseName != "Second items" {
		t.Fatalf("second lookup = %+v, %v", admin, ok)
	}
	if admin, ok := first.Lookup("admin", "adminnote"); ok || admin != nil {
		t.Fatal("first site leaked the second site's registry")
	}
	if admin, ok := second.Lookup("admin", "adminnote"); ok || admin != nil {
		t.Fatal("second site leaked the first site's registry")
	}
	if first.Unregister("admin", "adminitem") != true {
		t.Fatal("unregister failed")
	}
	if _, ok := second.Lookup("admin", "adminitem"); !ok {
		t.Fatal("unregistering in one site removed the other registration")
	}
}

func TestSitesServeDifferentDashboards(t *testing.T) {
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "multisite.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	restore := orm.SetDatabase(connection)
	defer restore()
	ctx := context.Background()
	for _, statement := range []string{
		`CREATE TABLE admin_items (id INTEGER PRIMARY KEY, name TEXT NOT NULL, active INTEGER NOT NULL, created TEXT NOT NULL)`,
	} {
		if _, err := connection.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	if err := auth.Install(ctx, connection); err != nil {
		t.Fatal(err)
	}
	if err := Install(ctx, connection); err != nil {
		t.Fatal(err)
	}
	if _, err := auth.CreateSuperuser(ctx, "root", "root@example.com", "pw"); err != nil {
		t.Fatal(err)
	}

	first := NewSite("First control")
	first.BasePath = "/one/"
	second := NewSite("Second control")
	second.BasePath = "/two/"
	if err := RegisterOn[adminItem](first, Options{VerboseName: "Alpha items", ListDisplay: []string{"Name"}}); err != nil {
		t.Fatal(err)
	}
	if err := RegisterOn[adminItem](second, Options{VerboseName: "Beta items", ListDisplay: []string{"Active"}}); err != nil {
		t.Fatal(err)
	}

	store, err := sessions.NewDBStore(ctx, connection)
	if err != nil {
		t.Fatal(err)
	}
	manager := sessions.NewManager(store)
	router := web.Patterns(
		web.Include("one/", first.URLs()),
		web.Include("two/", second.URLs()),
	)
	handler := manager.Middleware(auth.Middleware(router))
	cookie := loginAt(t, handler, "/one/login/", "root", "pw")

	one := request(handler, http.MethodGet, "/one/", cookie)
	if one.Code != http.StatusOK {
		t.Fatalf("first dashboard = %d: %s", one.Code, one.Body.String())
	}
	body := one.Body.String()
	if !strings.Contains(body, "Alpha items") || strings.Contains(body, "Beta items") {
		t.Fatalf("first dashboard leaked models:\n%s", body)
	}
	if !strings.Contains(body, `href="/one/admin/`) && !strings.Contains(body, `href="/one/`) {
		t.Errorf("first dashboard did not use its base path:\n%s", body)
	}
	if !strings.Contains(body, "First control") {
		t.Errorf("first dashboard missed its title")
	}
	if !strings.Contains(body, "prefers-color-scheme") || !strings.Contains(body, ".messages") {
		t.Errorf("dashboard missing responsive/theme styles")
	}

	two := request(handler, http.MethodGet, "/two/", cookie)
	if two.Code != http.StatusOK {
		t.Fatalf("second dashboard = %d: %s", two.Code, two.Body.String())
	}
	body = two.Body.String()
	if !strings.Contains(body, "Beta items") || strings.Contains(body, "Alpha items") {
		t.Fatalf("second dashboard leaked models:\n%s", body)
	}
	if !strings.Contains(body, "Second control") {
		t.Errorf("second dashboard missed its title")
	}
}

func loginAt(t *testing.T, handler http.Handler, target, username, password string) *http.Cookie {
	t.Helper()
	form := "username=" + username + "&password=" + password
	request := httptest.NewRequest(http.MethodPost, target, strings.NewReader(form))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusFound {
		t.Fatalf("login status = %d: %s", recorder.Code, recorder.Body.String())
	}
	for _, cookie := range recorder.Result().Cookies() {
		if cookie.Name == "sessionid" && cookie.Value != "" {
			return cookie
		}
	}
	t.Fatal("no session cookie")
	return nil
}

func request(handler http.Handler, method, target string, cookie *http.Cookie) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, target, nil)
	if cookie != nil {
		request.AddCookie(cookie)
	}
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	return recorder
}
