package flatpagesadmin_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3/contrib/admin"
	"github.com/rroblf01/foundry/v3/contrib/auth"
	"github.com/rroblf01/foundry/v3/contrib/flatpages"
	"github.com/rroblf01/foundry/v3/contrib/flatpages/flatpagesadmin"
	"github.com/rroblf01/foundry/v3/contrib/redirects"
	"github.com/rroblf01/foundry/v3/contrib/redirects/redirectsadmin"
	"github.com/rroblf01/foundry/v3/contrib/sites"
	"github.com/rroblf01/foundry/v3/contrib/sites/sitesadmin"
	"github.com/rroblf01/foundry/v3/db/sqlite"
	"github.com/rroblf01/foundry/v3/migrations"
	"github.com/rroblf01/foundry/v3/orm"
	"github.com/rroblf01/foundry/v3/sessions"
	"github.com/rroblf01/foundry/v3/web"
)

// The three ready-made registrations are exercised together through one site.
func TestContribAdminRegistrations(t *testing.T) {
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "contrib.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	defer orm.SetDatabase(connection)()
	ctx := context.Background()
	if err := auth.Install(ctx, connection); err != nil {
		t.Fatal(err)
	}
	if err := admin.Install(ctx, connection); err != nil {
		t.Fatal(err)
	}
	var schemas []orm.SchemaModel
	for _, lookup := range []func() (orm.SchemaModel, error){orm.SchemaFor[flatpages.FlatPage], orm.SchemaFor[redirects.Redirect], orm.SchemaFor[sites.Site]} {
		schema, err := lookup()
		if err != nil {
			t.Fatal(err)
		}
		schemas = append(schemas, schema)
	}
	if err := migrations.CreateModelTables(ctx, connection, schemas...); err != nil {
		t.Fatal(err)
	}
	if _, err := auth.CreateSuperuser(ctx, "root", "root@example.com", "pw"); err != nil {
		t.Fatal(err)
	}
	site := admin.NewSite("Contrib")
	site.BasePath = "/admin/"
	for _, register := range []func(*admin.AdminSite) error{flatpagesadmin.Register, redirectsadmin.Register, sitesadmin.Register} {
		for range 2 { // registering twice is harmless
			if err := register(site); err != nil {
				t.Fatal(err)
			}
		}
	}
	if len(site.Registered()) != 3 {
		t.Fatalf("registered = %d", len(site.Registered()))
	}
	store, err := sessions.NewDBStore(ctx, connection)
	if err != nil {
		t.Fatal(err)
	}
	handler := sessions.NewManager(store).Middleware(auth.Middleware(web.Include("admin/", site.URLs())))
	var cookie *http.Cookie
	do := func(method, target string, form url.Values) *httptest.ResponseRecorder {
		request := httptest.NewRequest(method, target, strings.NewReader(form.Encode()))
		if form != nil {
			request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		if cookie != nil {
			request.AddCookie(cookie)
		}
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, request)
		return recorder
	}
	login := do(http.MethodPost, "/admin/login/", url.Values{"username": {"root"}, "password": {"pw"}})
	if len(login.Result().Cookies()) == 0 {
		t.Fatalf("login = %d", login.Code)
	}
	cookie = login.Result().Cookies()[0]

	path := func(app, model string) string { return "/admin/" + app + "/" + model + "/" }
	pathFor := func(model string) string {
		for _, registered := range site.Registered() {
			if strings.EqualFold(registered.Name, model) {
				return path(registered.AppLabel, strings.ToLower(registered.Name))
			}
		}
		t.Fatalf("%s is not registered", model)
		return ""
	}
	cases := []struct {
		model   string
		invalid url.Values
		message string
		valid   url.Values
	}{
		{"FlatPage", url.Values{"URL": {"about us"}, "Title": {"About"}}, "Enter a path starting with a slash",
			url.Values{"URL": {"/about/"}, "Title": {"About"}, "TemplateName": {""}}},
		{"Redirect", url.Values{"OldPath": {"old"}, "NewPath": {"/new/"}}, "must start with a slash",
			url.Values{"OldPath": {"/old/"}, "NewPath": {""}}},
		{"Site", url.Values{"Domain": {"a b"}, "Name": {"A"}}, "without spaces",
			url.Values{"Domain": {"Example.com"}, "Name": {"Example"}}},
	}
	for _, test := range cases {
		base := pathFor(test.model)
		if response := do(http.MethodPost, base+"add/", test.invalid); response.Code != http.StatusOK || !strings.Contains(response.Body.String(), test.message) {
			t.Fatalf("%s invalid = %d %s", test.model, response.Code, response.Body)
		}
		if response := do(http.MethodPost, base+"add/", test.valid); response.Code != http.StatusFound {
			t.Fatalf("%s valid = %d %s", test.model, response.Code, response.Body)
		}
		if response := do(http.MethodGet, base, nil); response.Code != http.StatusOK {
			t.Fatalf("%s changelist = %d", test.model, response.Code)
		}
	}
	// Duplicate domains are reported, not stored.
	response := do(http.MethodPost, pathFor("Site")+"add/", url.Values{"Domain": {"example.com"}, "Name": {"Again"}})
	if !strings.Contains(response.Body.String(), "already exists") {
		t.Fatalf("duplicate site = %d %s", response.Code, response.Body)
	}
	page, err := orm.Objects[flatpages.FlatPage]().First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	change := do(http.MethodGet, pathFor("FlatPage")+strconv.FormatInt(page.ID, 10)+"/change/", nil)
	if change.Code != http.StatusOK || !strings.Contains(change.Body.String(), `href="/about/"`) {
		t.Fatalf("flat page change = %d", change.Code)
	}

	gone := httptest.NewRecorder()
	redirects.Middleware(nil)(http.NotFoundHandler()).ServeHTTP(gone, httptest.NewRequest(http.MethodGet, "/old/", nil))
	if gone.Code != http.StatusGone {
		t.Fatalf("empty NewPath = %d, want 410", gone.Code)
	}
}
