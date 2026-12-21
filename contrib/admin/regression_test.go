package admin

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3/contrib/auth"
	"github.com/rroblf01/foundry/v3/db/sqlite"
	"github.com/rroblf01/foundry/v3/orm"
	"github.com/rroblf01/foundry/v3/sessions"
	"github.com/rroblf01/foundry/v3/web"
)

type regressionOwner struct {
	orm.Model
	Name string `foundry:"CharField,max_length=100"`
}

func (regressionOwner) Meta() orm.Meta { return orm.Meta{TableName: "regression_owners"} }

type regressionItem struct {
	orm.Model
	Code  string                  `foundry:"CharField,max_length=40,unique"`
	Title string                  `foundry:"CharField,max_length=100"`
	Owner orm.FK[regressionOwner] `foundry:"ForeignKey,on_delete=CASCADE"`
}

func (regressionItem) Meta() orm.Meta { return orm.Meta{TableName: "regression_items"} }

func regressionAdminHandler(t *testing.T) (http.Handler, *http.Cookie, context.Context, *AdminSite) {
	t.Helper()
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "regression.db"))
	if err != nil {
		t.Fatal(err)
	}
	restore := orm.SetDatabase(connection)
	t.Cleanup(func() {
		_ = connection.Close()
		restore()
	})
	ctx := context.Background()
	for _, statement := range []string{
		`CREATE TABLE regression_owners (id INTEGER PRIMARY KEY, name TEXT NOT NULL)`,
		`CREATE TABLE regression_items (id INTEGER PRIMARY KEY, code TEXT NOT NULL, title TEXT NOT NULL, owner_id INTEGER NOT NULL)`,
	} {
		if _, err := connection.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	if err := orm.TryRegister[regressionOwner](); err != nil {
		t.Fatal(err)
	}
	if err := orm.TryRegister[regressionItem](); err != nil {
		t.Fatal(err)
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
	site := NewSite("Regression")
	site.BasePath = "/reg/"
	if err := RegisterOn[regressionOwner](site, Options{
		VerboseName:      "Owners",
		ListDisplay:      []string{"ID", "Name"},
		ListDisplayLinks: []string{"Name"},
	}); err != nil {
		t.Fatal(err)
	}
	if err := RegisterOn[regressionItem](site, Options{
		VerboseName: "Items",
		ListDisplay: []string{"ID", "Title", "Owner"},
		ListFilter:  []string{"Owner"},
	}); err != nil {
		t.Fatal(err)
	}
	store, err := sessions.NewDBStore(ctx, connection)
	if err != nil {
		t.Fatal(err)
	}
	manager := sessions.NewManager(store)
	router := web.Include("reg/", site.URLs())
	handler := manager.Middleware(auth.Middleware(router))
	cookie := loginAt(t, handler, "/reg/login/", "root", "pw")
	return handler, cookie, ctx, site
}

func TestAdminDuplicateUniqueRendersValidationError(t *testing.T) {
	handler, cookie, ctx, _ := regressionAdminHandler(t)
	owner := &regressionOwner{Name: "Owner"}
	if err := orm.Create(ctx, owner); err != nil {
		t.Fatal(err)
	}
	existing := &regressionItem{Code: "DUP", Title: "Existing"}
	if err := existing.Owner.Set(owner); err != nil {
		t.Fatal(err)
	}
	if err := orm.Create(ctx, existing); err != nil {
		t.Fatal(err)
	}
	form := url.Values{
		"Code":  {"DUP"},
		"Title": {"Duplicate"},
		"Owner": {"1"},
	}
	request := httptest.NewRequest(http.MethodPost, "/reg/admin/regressionitem/add/", strings.NewReader(form.Encode()))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	request.AddCookie(cookie)
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("duplicate add status = %d: %s", recorder.Code, recorder.Body.String())
	}
	if !strings.Contains(recorder.Body.String(), "A record with these unique values already exists.") {
		t.Fatalf("duplicate add did not render a validation message:\n%s", recorder.Body.String())
	}
	count, err := orm.Objects[regressionItem]().Count(ctx)
	if err != nil || count != 1 {
		t.Fatalf("items after duplicate add = %d, %v", count, err)
	}
}

func TestAdminForeignKeyFilterUsesRelatedLabel(t *testing.T) {
	handler, cookie, ctx, site := regressionAdminHandler(t)
	for _, name := range []string{"Alpha libros", "Beta libros"} {
		if err := orm.Create(ctx, &regressionOwner{Name: name}); err != nil {
			t.Fatal(err)
		}
	}
	item, ok := site.Lookup("admin", "regressionitem")
	if !ok {
		t.Fatal("regression item not registered")
	}
	choices := item.filterChoices(ctx, "Owner")
	if len(choices) != 3 || choices[1].Label != "Alpha libros" || choices[2].Label != "Beta libros" {
		t.Fatalf("owner filter choices = %+v", choices)
	}
	page := request(handler, http.MethodGet, "/reg/admin/regressionitem/", cookie)
	if page.Code != http.StatusOK {
		t.Fatalf("changelist = %d", page.Code)
	}
	body := page.Body.String()
	for _, want := range []string{
		`<option value="1">Alpha libros</option>`,
		`<option value="2">Beta libros</option>`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("changelist filter missing %q", want)
		}
	}
	if strings.Contains(body, `<option value="1">1</option>`) {
		t.Error("changelist filter rendered raw owner IDs instead of labels")
	}
}
