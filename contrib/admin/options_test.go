package admin

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v2/contrib/auth"
	"github.com/rroblf01/foundry/v2/db/sqlite"
	"github.com/rroblf01/foundry/v2/orm"
	"github.com/rroblf01/foundry/v2/sessions"
	"github.com/rroblf01/foundry/v2/web"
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
		DisplayLabels:     map[string]string{"Name": "Title"},
		DisplayFuncs: map[string]func(context.Context, any) string{
			"Name": func(_ context.Context, value any) string {
				return strings.ToUpper(fmt.Sprint(value))
			},
		},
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
	if !strings.Contains(body, `<a href="/options/admin/adminoptionitem/1/change/">ALPHA</a>`) {
		t.Errorf("linked first column missing:\n%s", body)
	}
	if !strings.Contains(body, `<a href="/options/admin/adminoptionitem/2/change/">BETA</a>`) {
		t.Errorf("linked first column missing for the second row:\n%s", body)
	}
	if !strings.Contains(body, `?o=1">Title</a>`) {
		t.Errorf("display label missing:\n%s", body)
	}
	if strings.Contains(body, `<a href="/options/admin/adminoptionitem/1/change/">—</a>`) {
		t.Errorf("non-linked Note column is a link:\n%s", body)
	}
	if !strings.Contains(body, "—") {
		t.Errorf("empty value display missing:\n%s", body)
	}
	if !strings.Contains(body, `>Note</th>`) || strings.Contains(body, `?o=2">Note</a>`) {
		t.Errorf("SortableBy was not applied:\n%s", body)
	}
	if !strings.Contains(body, `<th scope="col">`) || !strings.Contains(body, `aria-label="Search"`) ||
		!strings.Contains(body, `aria-label="Select row 1"`) {
		t.Errorf("accessibility attributes missing")
	}
	if strings.Count(body, `name="action"`) != 1 {
		t.Errorf("action control count = %d", strings.Count(body, `name="action"`))
	}
	if strings.Index(body, `name="action"`) > strings.Index(body, `<table>`) {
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

func TestRadioFieldsAndPrepopulated(t *testing.T) {
	site := NewSite("Widgets")
	if err := RegisterOn[adminFilterItem](site, Options{
		ListDisplay: []string{"Name", "Status"},
		RadioFields: []string{"Status"},
		PrepopulatedFields: map[string][]string{
			"Name": {"Status"},
		},
	}); err != nil {
		t.Fatal(err)
	}
	admin, ok := site.Lookup("admin", "adminfilteritem")
	if !ok {
		t.Fatal("model not registered")
	}
	form, err := admin.newForm()
	if err != nil {
		t.Fatal(err)
	}
	rendered, ok := form.FieldDiv("Status")
	if !ok || !strings.Contains(rendered, `type="radio"`) || !strings.Contains(rendered, `value="draft"`) {
		t.Fatalf("radio widget = %s", rendered)
	}
	script := prepopulatedScript(admin.Options.PrepopulatedFields)
	if !strings.Contains(script, `form.elements["Name"]`) || !strings.Contains(script, `var sources=["Status"]`) {
		t.Fatalf("prepopulated script = %s", script)
	}
}

func TestSaveAsAndSaveOnTop(t *testing.T) {
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "saveas.db"))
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
	item := adminOptionItem{Name: "Original"}
	if err := orm.Create(ctx, &item); err != nil {
		t.Fatal(err)
	}
	site := NewSite("Save as")
	site.BasePath = "/saveas/"
	if err := RegisterOn[adminOptionItem](site, Options{
		VerboseName: "Option items",
		ListDisplay: []string{"Name"},
		SaveAs:      true,
		SaveOnTop:   true,
	}); err != nil {
		t.Fatal(err)
	}
	store, err := sessions.NewDBStore(ctx, connection)
	if err != nil {
		t.Fatal(err)
	}
	manager := sessions.NewManager(store)
	router := web.Include("saveas/", site.URLs())
	handler := manager.Middleware(auth.Middleware(router))
	cookie := loginAt(t, handler, "/saveas/login/", "root", "pw")
	change := request(handler, http.MethodGet, "/saveas/admin/adminoptionitem/1/change/", cookie)
	if change.Code != http.StatusOK {
		t.Fatalf("change page = %d: %s", change.Code, change.Body.String())
	}
	body := change.Body.String()
	if !strings.Contains(body, `name="_saveasnew"`) || !strings.Contains(body, "Save as new") {
		t.Errorf("save-as-new button missing:\n%s", body)
	}
	if strings.Count(body, `class="form-buttons"`) != 2 {
		t.Errorf("SaveOnTop rendered %d button groups", strings.Count(body, `class="form-buttons"`))
	}
	form := "Name=Copy&Note=&_saveasnew=1"
	post := requestWithForm(handler, "/saveas/admin/adminoptionitem/1/change/", cookie, form)
	if post.Code != http.StatusFound {
		t.Fatalf("save-as-new status = %d: %s", post.Code, post.Body.String())
	}
	items, err := orm.Objects[adminOptionItem]().OrderBy("ID").All(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 || items[1].Name != "Copy" {
		t.Fatalf("items = %+v", items)
	}
}

func requestWithForm(handler http.Handler, target string, cookie *http.Cookie, form string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(http.MethodPost, target, strings.NewReader(form))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if cookie != nil {
		request.AddCookie(cookie)
	}
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	return recorder
}

func TestCollapsibleFieldsetsAndReadonlyDisplay(t *testing.T) {
	site := NewSite("Fieldsets")
	if err := RegisterOn[adminOptionItem](site, Options{
		EmptyValueDisplay: "—",
		Fieldsets: []Fieldset{{
			Name:    "Extra",
			Classes: "collapse",
			Fields:  []Field{{Name: "Name"}, {Name: "Note"}},
		}},
		ReadOnlyFields: []string{"Note"},
	}); err != nil {
		t.Fatal(err)
	}
	admin, ok := site.Lookup("admin", "adminoptionitem")
	if !ok {
		t.Fatal("model not registered")
	}
	form, err := admin.newForm()
	if err != nil {
		t.Fatal(err)
	}
	rendered, err := admin.renderFields(context.Background(), form, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(rendered, "<details") || !strings.Contains(rendered, "<summary>Extra</summary>") {
		t.Fatalf("collapsible fieldset = %s", rendered)
	}
	readonly := admin.readonlyField(Field{Name: "Note"}, nil)
	if !strings.Contains(readonly, "—") {
		t.Fatalf("readonly empty display = %s", readonly)
	}
}

func TestFilterHorizontalWidget(t *testing.T) {
	_, _, ctx := newAdmin(t)
	tag := adminTag{Name: "go"}
	if err := orm.Create(ctx, &tag); err != nil {
		t.Fatal(err)
	}
	site := NewSite("Filters UI")
	if err := RegisterOn[adminPost](site, Options{
		ListDisplay:      []string{"Title"},
		FilterHorizontal: []string{"Tags"},
	}); err != nil {
		t.Fatal(err)
	}
	admin, ok := site.Lookup("admin", "adminpost")
	if !ok {
		t.Fatal("model not registered")
	}
	form, err := admin.newForm()
	if err != nil {
		t.Fatal(err)
	}
	rendered, ok := form.FieldDiv("Tags")
	if !ok || !strings.Contains(rendered, `multiple`) || !strings.Contains(rendered, `filter-horizontal`) ||
		!strings.Contains(rendered, `value="`+strconv.FormatInt(tag.ID, 10)+`"`) {
		t.Fatalf("filter widget = %s", rendered)
	}
}

func TestSearchFieldOperators(t *testing.T) {
	_, _, ctx := newAdmin(t)
	for _, name := range []string{"Alpha", "Alpine", "Beta"} {
		createItem(t, ctx, name, true)
	}
	site := NewSite("Search")
	if err := RegisterOn[adminItem](site, Options{
		ListDisplay:  []string{"Name"},
		SearchFields: []string{"^Name"},
	}); err != nil {
		t.Fatal(err)
	}
	admin, ok := site.Lookup("admin", "adminitem")
	if !ok {
		t.Fatal("model not registered")
	}
	rows, total, err := admin.listRows(ctx, listQuery{Search: "Al", Limit: 10, Columns: []string{"Name"}})
	if err != nil {
		t.Fatal(err)
	}
	if total != 2 || len(rows) != 2 {
		t.Fatalf("startswith search = %d rows, %d total", len(rows), total)
	}
	if rows, total, err := admin.listRows(ctx, listQuery{Search: "Alpha", Limit: 10, Columns: []string{"Name"}}); err != nil || total != 1 || len(rows) != 1 {
		t.Fatalf("exact startswith = %d, %d, %v", len(rows), total, err)
	}
	if _, total, err := admin.listRows(ctx, listQuery{Search: "=Al", Limit: 10, Columns: []string{"Name"}}); err != nil || total != 0 {
		t.Fatalf("literal search with prefix = %d, %v", total, err)
	}
}

func TestInlineStylesAndDisplayHelpers(t *testing.T) {
	if inline := TabularInlineFor[editableNote]("Item", "Body"); inline.Style != "tabular" {
		t.Fatalf("tabular style = %q", inline.Style)
	}
	if inline := StackedInlineFor[editableNote]("Item", "Body"); inline.Style != "stacked" {
		t.Fatalf("stacked style = %q", inline.Style)
	}
	site := NewSite("Display helpers")
	if err := RegisterOn[adminOptionItem](site, Options{
		ListDisplay:       []string{"Name"},
		EmptyValueDisplay: "empty",
		DisplayLabels:     map[string]string{"Name": "Label"},
		DisplayFuncs: map[string]func(context.Context, any) string{
			"Name": func(_ context.Context, value any) string { return "fn:" + fmt.Sprint(value) },
		},
	}); err != nil {
		t.Fatal(err)
	}
	admin, _ := site.Lookup("admin", "adminoptionitem")
	if got := admin.LabelForField("Name"); got != "Name" {
		t.Fatalf("label = %q", got)
	}
	if got := admin.DisplayForField("Name", "x"); got != "fn:x" {
		t.Fatalf("display field = %q", got)
	}
	if got := admin.DisplayForValue(nil); got != "empty" {
		t.Fatalf("display value = %q", got)
	}
}

func TestResponseViewOnSiteAndChangeMessageHooks(t *testing.T) {
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "responsehooks.db"))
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
	item := adminOptionItem{Name: "Original"}
	if err := orm.Create(ctx, &item); err != nil {
		t.Fatal(err)
	}
	site := NewSite("Hooks")
	site.BasePath = "/hooks/"
	var notices []string
	if err := RegisterOn[adminOptionItem](site, Options{
		VerboseName: "Option items",
		ListDisplay: []string{"Name"},
		ViewOnSite: func(object any) string {
			return "/site/" + object.(*adminOptionItem).Name
		},
		ResponseAdd: func(context.Context, any) (string, bool, error) {
			return "/added/", true, nil
		},
		ResponseChange: func(context.Context, any) (string, bool, error) {
			return "/changed/", true, nil
		},
		ChangeMessage: func(map[string]any, map[string]any) string {
			return "custom diff"
		},
		MessageUser: func(_ *web.Request, _ *auth.User, _, text string) {
			notices = append(notices, text)
		},
	}); err != nil {
		t.Fatal(err)
	}
	store, err := sessions.NewDBStore(ctx, connection)
	if err != nil {
		t.Fatal(err)
	}
	manager := sessions.NewManager(store)
	router := web.Include("hooks/", site.URLs())
	handler := manager.Middleware(auth.Middleware(router))
	cookie := loginAt(t, handler, "/hooks/login/", "root", "pw")
	schema, _ := orm.SchemaFor[adminOptionItem]()
	base := "/hooks/" + schema.AppLabel + "/" + strings.ToLower(schema.Name) + "/"
	change := request(handler, http.MethodGet, base+strconv.FormatInt(item.ID, 10)+"/change/", cookie)
	if change.Code != http.StatusOK || !strings.Contains(change.Body.String(), `href="/site/Original"`) ||
		!strings.Contains(change.Body.String(), "/delete/") {
		t.Fatalf("change page = %d: %s", change.Code, change.Body.String())
	}
	added := requestWithForm(handler, base+"add/", cookie, "Name=New&Note=")
	if added.Code != http.StatusFound || added.Header().Get("Location") != "/added/" {
		t.Fatalf("response add = %d %q", added.Code, added.Header().Get("Location"))
	}
	if len(notices) != 1 || !strings.Contains(notices[0], "added") {
		t.Fatalf("add notices = %v", notices)
	}
	changed := requestWithForm(handler, base+strconv.FormatInt(item.ID, 10)+"/change/", cookie, "Name=Updated&Note=")
	if changed.Code != http.StatusFound || changed.Header().Get("Location") != "/changed/" {
		t.Fatalf("response change = %d %q", changed.Code, changed.Header().Get("Location"))
	}
	if len(notices) != 2 || !strings.Contains(notices[1], "changed") {
		t.Fatalf("change notices = %v", notices)
	}
	entry, err := orm.Objects[LogEntry]().Filter("ObjectID", item.ID).Filter("Action", "change").OrderBy("-ActionTime").First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if entry.ChangeMessage != "custom diff" {
		t.Fatalf("change message = %q", entry.ChangeMessage)
	}
}

func TestShowFullResultCount(t *testing.T) {
	_, _, ctx := newAdmin(t)
	for _, name := range []string{"One", "Two", "Three"} {
		createItem(t, ctx, name, true)
	}
	site := NewSite("Counts")
	site.BasePath = "/counts/"
	showFull := false
	if err := RegisterOn[adminItem](site, Options{
		VerboseName:         "Items",
		ListDisplay:         []string{"Name"},
		ListPerPage:         2,
		ShowFullResultCount: &showFull,
	}); err != nil {
		t.Fatal(err)
	}
	connection, err := orm.Connection(ctx, "default")
	if err != nil {
		t.Fatal(err)
	}
	store, err := sessions.NewDBStore(ctx, connection)
	if err != nil {
		t.Fatal(err)
	}
	manager := sessions.NewManager(store)
	router := web.Include("counts/", site.URLs())
	handler := manager.Middleware(auth.Middleware(router))
	cookie := loginAt(t, handler, "/counts/login/", "root", "pw")
	schema, _ := orm.SchemaFor[adminItem]()
	base := "/counts/" + schema.AppLabel + "/" + strings.ToLower(schema.Name) + "/"
	first := request(handler, http.MethodGet, base, cookie)
	if first.Code != http.StatusOK {
		t.Fatalf("page 1 = %d", first.Code)
	}
	body := first.Body.String()
	if !strings.Contains(body, "2+ object(s)") || !strings.Contains(body, "Page 1") ||
		strings.Contains(body, "Page 1 of") || !strings.Contains(body, "Next") {
		t.Fatalf("page 1 body = %s", body)
	}
	second := request(handler, http.MethodGet, base+"?p=2", cookie)
	if second.Code != http.StatusOK {
		t.Fatalf("page 2 = %d", second.Code)
	}
	body = second.Body.String()
	if !strings.Contains(body, "3+ object(s)") || !strings.Contains(body, "Previous") || strings.Contains(body, "Next") {
		t.Fatalf("page 2 body = %s", body)
	}
}
