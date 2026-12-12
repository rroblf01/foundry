package admin

import (
	"context"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/contrib/auth"
	"github.com/rroblf01/foundry/db/sqlite"
	"github.com/rroblf01/foundry/orm"
	"github.com/rroblf01/foundry/sessions"
	"github.com/rroblf01/foundry/web"
)

type adminOptionItem struct {
	orm.Model
	Name string  `foundry:"CharField,max_length=100"`
	Note *string `foundry:"CharField,max_length=50,null"`
}

func (adminOptionItem) Meta() orm.Meta { return orm.Meta{TableName: "admin_option_items"} }

func init() { _ = orm.TryRegister[adminOptionItem]() }

func TestListDisplayLinksAndEmptyValueDisplay(t *testing.T) {
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "options.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	restore := orm.SetDatabase(connection)
	defer restore()
	ctx := context.Background()
	if _, err := connection.Exec(ctx, `CREATE TABLE admin_option_items (id INTEGER PRIMARY KEY, name TEXT NOT NULL, note TEXT)`); err != nil {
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
	for _, name := range []string{"Alpha", "Beta"} {
		item := adminOptionItem{Name: name}
		if err := orm.Create(ctx, &item); err != nil {
			t.Fatal(err)
		}
	}

	site := NewSite("Options")
	site.BasePath = "/options/"
	if err := RegisterOn[adminOptionItem](site, Options{
		VerboseName:       "Option items",
		ListDisplay:       []string{"Name", "Note"},
		ListDisplayLinks:  []string{"Name"},
		EmptyValueDisplay: "—",
		ActionsOnTop:      true,
		SortableBy:        []string{"Name"},
	}); err != nil {
		t.Fatal(err)
	}
	admin, ok := site.Lookup("admin", "adminoptionitem")
	if !ok {
		t.Fatal("model not registered")
	}
	if len(admin.Options.ListDisplayLinks) != 1 || admin.Options.ListDisplayLinks[0] != "Name" {
		t.Fatalf("links = %v", admin.Options.ListDisplayLinks)
	}
	if admin.displayValue(nil) != "—" {
		t.Fatalf("empty display = %q", admin.displayValue(nil))
	}

	store, err := sessions.NewDBStore(ctx, connection)
	if err != nil {
		t.Fatal(err)
	}
	manager := sessions.NewManager(store)
	router := web.Include("options/", site.URLs())
	handler := manager.Middleware(auth.Middleware(router))
	cookie := loginAt(t, handler, "/options/login/", "root", "pw")
	list := request(handler, http.MethodGet, "/options/admin/adminoptionitem/", cookie)
	if list.Code != http.StatusOK {
		t.Fatalf("changelist = %d: %s", list.Code, list.Body.String())
	}
	body := list.Body.String()
	if !strings.Contains(body, `<a href="/options/admin/adminoptionitem/1/change/">Alpha</a>`) {
		t.Errorf("linked first column missing:\n%s", body)
	}
	if !strings.Contains(body, `<a href="/options/admin/adminoptionitem/2/change/">Beta</a>`) {
		t.Errorf("linked first column missing for the second row:\n%s", body)
	}
	if strings.Contains(body, `<a href="/options/admin/adminoptionitem/1/change/">—</a>`) {
		t.Errorf("non-linked Note column is a link:\n%s", body)
	}
	if !strings.Contains(body, "—") {
		t.Errorf("empty value display missing:\n%s", body)
	}
	if !strings.Contains(body, `<th>Note</th>`) || strings.Contains(body, `?o=2">Note</a>`) {
		t.Errorf("SortableBy was not applied:\n%s", body)
	}
	if strings.Count(body, `<select name="action">`) != 1 {
		t.Errorf("action control count = %d", strings.Count(body, `<select name="action">`))
	}
	if strings.Index(body, `<select name="action">`) > strings.Index(body, `<table>`) {
		t.Errorf("actions are not rendered above the table")
	}
}

func TestListDisplayLinksValidation(t *testing.T) {
	site := NewSite("Validation")
	err := RegisterOn[adminOptionItem](site, Options{
		ListDisplay:      []string{"Name"},
		ListDisplayLinks: []string{"Note"},
	})
	if err == nil || !strings.Contains(err.Error(), "ListDisplayLinks") {
		t.Fatalf("validation error = %v", err)
	}
}

func TestChangelistShowAll(t *testing.T) {
	handler, cookie, ctx := newAdmin(t)
	for _, name := range []string{"One", "Two", "Three"} {
		createItem(t, ctx, name, true)
	}
	page := do(handler, http.MethodGet, "/admin/admin/adminitem/?all=1", cookie, nil)
	if page.Code != http.StatusOK {
		t.Fatalf("status = %d", page.Code)
	}
	body := page.Body.String()
	if !strings.Contains(body, "Showing all 3 object(s)") {
		t.Errorf("show-all summary missing:\n%s", body)
	}
	for _, name := range []string{"One", "Two", "Three"} {
		if !strings.Contains(body, ">"+name+"</a>") {
			t.Errorf("row %s missing from show-all page", name)
		}
	}
	if !strings.Contains(body, "Paginate") {
		t.Errorf("paginate link missing")
	}
}
