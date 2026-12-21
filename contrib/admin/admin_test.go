package admin

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v3/contrib/auth"
	"github.com/rroblf01/foundry/v3/db/sqlite"
	"github.com/rroblf01/foundry/v3/orm"
	"github.com/rroblf01/foundry/v3/sessions"
	"github.com/rroblf01/foundry/v3/web"
)

type adminItem struct {
	orm.Model
	Name    string    `foundry:"CharField,max_length=100"`
	Active  bool      `foundry:"BooleanField,default=true"`
	Created time.Time `foundry:"DateTimeField,auto_now_add"`
}

func (adminItem) Meta() orm.Meta { return orm.Meta{TableName: "admin_items"} }

type adminNote struct {
	orm.Model
	Item orm.FK[adminItem] `foundry:"ForeignKey,on_delete=CASCADE"`
	Body string            `foundry:"TextField"`
}

func (adminNote) Meta() orm.Meta { return orm.Meta{TableName: "admin_notes"} }

func init() {
	_ = orm.TryRegister[adminItem]()
	_ = orm.TryRegister[adminNote]()
	noteInline := InlineFor[adminNote]("Item", "Body")
	noteInline.Permission = "change_adminnote"
	err := Register[adminItem](Options{
		VerboseName:  "Items",
		ListDisplay:  []string{"Name", "Active", "Created"},
		ListFilter:   []string{"Active"},
		SearchFields: []string{"Name"},
		Ordering:     []string{"ID"},
		ListPerPage:  2,
		Inlines:      []Inline{noteInline},
	})
	if err == nil {
		_ = Register[adminNote](Options{
			VerboseName:  "Notes",
			ListDisplay:  []string{"Item", "Body"},
			SearchFields: []string{"Body"},
		})
	}
}

func newAdmin(t *testing.T) (http.Handler, *http.Cookie, context.Context) {
	t.Helper()
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "admin.db"))
	if err != nil {
		t.Fatal(err)
	}
	restore := orm.SetDatabase(connection)
	t.Cleanup(func() {
		_ = connection.Close()
		restore()
	})
	ctx := context.Background()
	if _, err := connection.Exec(ctx, `CREATE TABLE admin_items (id INTEGER PRIMARY KEY, name TEXT NOT NULL, active INTEGER NOT NULL, created TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	if _, err := connection.Exec(ctx, `CREATE TABLE admin_notes (id INTEGER PRIMARY KEY, item_id INTEGER NOT NULL, body TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	if _, err := connection.Exec(ctx, `CREATE TABLE editable_items (id INTEGER PRIMARY KEY, name TEXT NOT NULL, active INTEGER NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	if _, err := connection.Exec(ctx, `CREATE TABLE editable_notes (id INTEGER PRIMARY KEY, item_id INTEGER NOT NULL, body TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	if _, err := connection.Exec(ctx, `CREATE TABLE admin_tags (id INTEGER PRIMARY KEY, name TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	if _, err := connection.Exec(ctx, `CREATE TABLE admin_posts (id INTEGER PRIMARY KEY, title TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	if _, err := connection.Exec(ctx, `CREATE TABLE admin_posts_tags (admin_post_id INTEGER NOT NULL, admin_tag_id INTEGER NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	if _, err := connection.Exec(ctx, `CREATE TABLE fieldset_items (id INTEGER PRIMARY KEY, title TEXT NOT NULL, body TEXT NOT NULL, published INTEGER NOT NULL, secret TEXT NOT NULL, created TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	if _, err := connection.Exec(ctx, `CREATE TABLE field_order_items (id INTEGER PRIMARY KEY, title TEXT NOT NULL, body TEXT NOT NULL, secret TEXT NOT NULL, published INTEGER NOT NULL, created TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	if _, err := connection.Exec(ctx, `CREATE TABLE exclude_control_items (id INTEGER PRIMARY KEY, title TEXT NOT NULL, secret TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	if _, err := connection.Exec(ctx, `CREATE TABLE readonly_control_items (id INTEGER PRIMARY KEY, title TEXT NOT NULL, secret TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	if _, err := connection.Exec(ctx, `CREATE TABLE list_edit_items (id INTEGER PRIMARY KEY, title TEXT NOT NULL, active INTEGER NOT NULL, rank INTEGER NOT NULL, note TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	if _, err := connection.Exec(ctx, `CREATE TABLE related_authors (id INTEGER PRIMARY KEY, name TEXT NOT NULL, email TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	if _, err := connection.Exec(ctx, `CREATE TABLE related_posts (id INTEGER PRIMARY KEY, title TEXT NOT NULL, author_id INTEGER NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	if _, err := connection.Exec(ctx, `CREATE TABLE hierarchy_items (id INTEGER PRIMARY KEY, title TEXT NOT NULL, created TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	if _, err := connection.Exec(ctx, `CREATE TABLE raw_authors (id INTEGER PRIMARY KEY, name TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	if _, err := connection.Exec(ctx, `CREATE TABLE raw_posts (id INTEGER PRIMARY KEY, title TEXT NOT NULL, author_id INTEGER NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	if _, err := connection.Exec(ctx, `CREATE TABLE auto_authors (id INTEGER PRIMARY KEY, name TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	if _, err := connection.Exec(ctx, `CREATE TABLE auto_tags (id INTEGER PRIMARY KEY, name TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	if _, err := connection.Exec(ctx, `CREATE TABLE auto_posts (id INTEGER PRIMARY KEY, title TEXT NOT NULL, author_id INTEGER NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	if _, err := connection.Exec(ctx, `CREATE TABLE auto_posts_tags (auto_post_id INTEGER NOT NULL, auto_tag_id INTEGER NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	if _, err := connection.Exec(ctx, `CREATE TABLE custom_form_items (id INTEGER PRIMARY KEY, title TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	if _, err := connection.Exec(ctx, `CREATE TABLE custom_inline_parents (id INTEGER PRIMARY KEY, title TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	if _, err := connection.Exec(ctx, `CREATE TABLE palette_items (id INTEGER PRIMARY KEY, name TEXT NOT NULL, body TEXT NOT NULL)`); err != nil {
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
	store, err := sessions.NewDBStore(ctx, connection)
	if err != nil {
		t.Fatal(err)
	}
	manager := sessions.NewManager(store)
	router := web.Include("admin/", URLs())
	handler := manager.Middleware(auth.Middleware(router))
	cookie := login(t, handler, "root", "pw")
	return handler, cookie, ctx
}

func login(t *testing.T, handler http.Handler, username, password string) *http.Cookie {
	t.Helper()
	form := url.Values{"username": {username}, "password": {password}}
	request := httptest.NewRequest(http.MethodPost, "/admin/login/", strings.NewReader(form.Encode()))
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
	t.Fatal("no session cookie from login")
	return nil
}

func do(handler http.Handler, method, target string, cookie *http.Cookie, form url.Values) *httptest.ResponseRecorder {
	var body *strings.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	} else {
		body = strings.NewReader("")
	}
	request := httptest.NewRequest(method, target, body)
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

func createItem(t *testing.T, ctx context.Context, name string, active bool) *adminItem {
	t.Helper()
	item := &adminItem{Name: name, Active: active}
	if err := orm.Create(ctx, item); err != nil {
		t.Fatal(err)
	}
	return item
}

func TestAdminLoginDefaultsToAdminIndex(t *testing.T) {
	handler, _, _ := newAdmin(t)
	getPage := do(handler, http.MethodGet, "/admin/login/", nil, nil)
	if getPage.Code != http.StatusOK || !strings.Contains(getPage.Body.String(), `<input type="hidden" name="next" value="/admin/">`) {
		t.Fatalf("admin login page does not default next to /admin/: %d", getPage.Code)
	}
	response := do(handler, http.MethodPost, "/admin/login/", nil, url.Values{
		"username": {"root"}, "password": {"pw"},
	})
	if response.Code != http.StatusFound || response.Header().Get("Location") != "/admin/" {
		t.Fatalf("admin login redirect = %d %q", response.Code, response.Header().Get("Location"))
	}
}

func TestDashboardAndChangelist(t *testing.T) {
	handler, cookie, ctx := newAdmin(t)
	alpha := createItem(t, ctx, "Alpha", true)
	beta := createItem(t, ctx, "Beta", true)
	if _, err := orm.Objects[adminItem]().Filter("ID", beta.ID).Update(ctx, "Active", false); err != nil {
		t.Fatal(err)
	}
	createItem(t, ctx, "Gamma", true)

	dashboard := do(handler, http.MethodGet, "/admin/", cookie, nil)
	if dashboard.Code != http.StatusOK || !strings.Contains(dashboard.Body.String(), "Items") {
		t.Fatalf("dashboard = %d", dashboard.Code)
	}

	list := do(handler, http.MethodGet, "/admin/admin/adminitem/", cookie, nil)
	body := list.Body.String()
	if list.Code != http.StatusOK || !strings.Contains(body, "Alpha") || !strings.Contains(body, "Beta") {
		t.Fatalf("list = %d", list.Code)
	}
	if strings.Contains(body, "Gamma") {
		t.Error("pagination did not limit the first page")
	}

	search := do(handler, http.MethodGet, "/admin/admin/adminitem/?q=Gamma", cookie, nil)
	if !strings.Contains(search.Body.String(), "Gamma") || strings.Contains(search.Body.String(), "Alpha") {
		t.Errorf("search results = %s", search.Body.String())
	}

	filter := do(handler, http.MethodGet, "/admin/admin/adminitem/?Active=false", cookie, nil)
	if !strings.Contains(filter.Body.String(), "Beta") || strings.Contains(filter.Body.String(), "Alpha") {
		t.Errorf("filter results = %s", filter.Body.String())
	}

	ordered := do(handler, http.MethodGet, "/admin/admin/adminitem/?o=-1", cookie, nil)
	orderedBody := ordered.Body.String()
	if strings.Index(orderedBody, "Gamma") > strings.Index(orderedBody, "Beta") {
		t.Error("descending ordering did not apply")
	}

	second := do(handler, http.MethodGet, "/admin/admin/adminitem/?p=2", cookie, nil)
	if !strings.Contains(second.Body.String(), "Gamma") {
		t.Error("second page does not contain the third row")
	}

	note := adminNote{Body: "inline note"}
	if err := note.Item.Set(alpha); err != nil {
		t.Fatal(err)
	}
	if err := orm.Create(ctx, &note); err != nil {
		t.Fatal(err)
	}
	change := do(handler, http.MethodGet, "/admin/admin/adminitem/"+strconv.FormatInt(alpha.ID, 10)+"/change/", cookie, nil)
	if !strings.Contains(change.Body.String(), "inline note") {
		t.Error("inline rows are missing from the change page")
	}
}

func TestAddChangeDelete(t *testing.T) {
	handler, cookie, ctx := newAdmin(t)
	item := createItem(t, ctx, "Alpha", true)

	addPage := do(handler, http.MethodGet, "/admin/admin/adminitem/add/", cookie, nil)
	if addPage.Code != http.StatusOK || !strings.Contains(addPage.Body.String(), `name="Name"`) {
		t.Fatalf("add page = %d", addPage.Code)
	}
	added := do(handler, http.MethodPost, "/admin/admin/adminitem/add/", cookie, url.Values{"Name": {"Delta"}, "Active": {"on"}})
	if added.Code != http.StatusFound {
		t.Fatalf("add status = %d: %s", added.Code, added.Body.String())
	}
	delta, err := orm.Objects[adminItem]().Filter("Name", "Delta").First(ctx)
	if err != nil || !delta.Active {
		t.Fatalf("added item = %v, %v", delta, err)
	}

	changePath := "/admin/admin/adminitem/" + strconv.FormatInt(item.ID, 10) + "/change/"
	change := do(handler, http.MethodPost, changePath, cookie, url.Values{"Name": {"Alpha2"}, "Active": {"on"}})
	if change.Code != http.StatusFound {
		t.Fatalf("change status = %d", change.Code)
	}
	if err := item.RefreshFromDB(ctx); err != nil {
		t.Fatal(err)
	}
	if item.Name != "Alpha2" {
		t.Errorf("item = %+v", item)
	}

	deletePath := "/admin/admin/adminitem/" + strconv.FormatInt(item.ID, 10) + "/delete/"
	confirmation := do(handler, http.MethodGet, deletePath, cookie, nil)
	if confirmation.Code != http.StatusOK || !strings.Contains(confirmation.Body.String(), "Are you sure") {
		t.Fatalf("delete confirmation = %d", confirmation.Code)
	}
	deleted := do(handler, http.MethodPost, deletePath, cookie, url.Values{})
	if deleted.Code != http.StatusFound {
		t.Fatalf("delete status = %d", deleted.Code)
	}
	remaining, err := orm.Objects[adminItem]().Filter("ID", item.ID).Count(ctx)
	if err != nil || remaining != 0 {
		t.Errorf("item was not deleted: %d, %v", remaining, err)
	}
}

func TestActions(t *testing.T) {
	handler, cookie, ctx := newAdmin(t)
	first := createItem(t, ctx, "Alpha", true)
	second := createItem(t, ctx, "Beta", true)

	action := url.Values{
		"action":    {"delete_selected"},
		"_selected": {strconv.FormatInt(first.ID, 10), strconv.FormatInt(second.ID, 10)},
	}
	confirmation := do(handler, http.MethodPost, "/admin/admin/adminitem/", cookie, action)
	if confirmation.Code != http.StatusOK || !strings.Contains(confirmation.Body.String(), "Confirm") {
		t.Fatalf("confirmation = %d: %s", confirmation.Code, confirmation.Body.String())
	}
	if count, err := orm.Objects[adminItem]().Count(ctx); err != nil || count != 2 {
		t.Fatalf("confirmation deleted rows: %d, %v", count, err)
	}
	action.Set("confirm", "yes")
	recorder := do(handler, http.MethodPost, "/admin/admin/adminitem/", cookie, action)
	if recorder.Code != http.StatusFound {
		t.Fatalf("action status = %d: %s", recorder.Code, recorder.Body.String())
	}
	count, err := orm.Objects[adminItem]().Count(ctx)
	if err != nil || count != 0 {
		t.Errorf("count after action = %d, %v", count, err)
	}
}

func TestPermissions(t *testing.T) {
	handler, _, ctx := newAdmin(t)
	item := createItem(t, ctx, "Permission item", true)
	staff, err := auth.CreateUser(ctx, "staff", "", "pw")
	if err != nil {
		t.Fatal(err)
	}
	staff.IsStaff = true
	if err := orm.Save(ctx, staff); err != nil {
		t.Fatal(err)
	}
	staffCookie := login(t, handler, "staff", "pw")

	denied := do(handler, http.MethodGet, "/admin/admin/adminitem/", staffCookie, nil)
	if denied.Code != http.StatusForbidden {
		t.Fatalf("staff without permission = %d", denied.Code)
	}

	permission := auth.Permission{AppLabel: "admin", Codename: "view_adminitem", Name: "Can view item"}
	if err := orm.Create(ctx, &permission); err != nil {
		t.Fatal(err)
	}
	if err := staff.UserPermissions.Add(ctx, &permission); err != nil {
		t.Fatal(err)
	}
	allowed := do(handler, http.MethodGet, "/admin/admin/adminitem/", staffCookie, nil)
	if allowed.Code != http.StatusOK {
		t.Errorf("staff with permission = %d", allowed.Code)
	}
	deniedAction := do(handler, http.MethodPost, "/admin/admin/adminitem/", staffCookie, url.Values{
		"action":    {"delete_selected"},
		"confirm":   {"yes"},
		"_selected": {strconv.FormatInt(item.ID, 10)},
	})
	if deniedAction.Code != http.StatusForbidden {
		t.Fatalf("staff without delete permission = %d", deniedAction.Code)
	}
	if count, err := orm.Objects[adminItem]().Filter("ID", item.ID).Count(ctx); err != nil || count != 1 {
		t.Fatalf("unauthorized action deleted the item: %d, %v", count, err)
	}

	anonymous := do(handler, http.MethodGet, "/admin/admin/adminitem/", nil, nil)
	if anonymous.Code != http.StatusFound {
		t.Errorf("anonymous status = %d", anonymous.Code)
	}
	if !strings.Contains(anonymous.Header().Get("Location"), "/admin/login/") {
		t.Errorf("anonymous redirect = %q", anonymous.Header().Get("Location"))
	}
}

func TestChangelistJSEnhancements(t *testing.T) {
	handler, cookie, ctx := newAdmin(t)
	createItem(t, ctx, "Toggle", true)
	body := do(handler, http.MethodGet, "/admin/admin/adminitem/", cookie, nil).Body.String()
	for _, want := range []string{
		`id="action-toggle"`,
		`aria-label="Select all rows"`,
		`getElementById('action-toggle')`,
		`name="_selected"`,
		`class="action-counter"`,
		`data-total="1"`,
		`0 of 1 selected`,
		`querySelectorAll('.action-counter')`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("changelist missing %q", want)
		}
	}
}

func TestChangelistFilterInteractions(t *testing.T) {
	handler, cookie, ctx := newAdmin(t)
	createItem(t, ctx, "Alpha", true)
	body := do(handler, http.MethodGet, "/admin/admin/adminitem/?Active=true&q=Alpha", cookie, nil).Body.String()
	for _, want := range []string{
		`id="changelist-filters"`,
		`data-auto-submit="1"`,
		`class="filter-select"`,
		`Clear filters`,
		`getElementById('changelist-filters')`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("filtered changelist missing %q", want)
		}
	}
	plain := do(handler, http.MethodGet, "/admin/admin/adminitem/", cookie, nil).Body.String()
	if strings.Contains(plain, `Clear filters`) {
		t.Error("unfiltered changelist rendered a clear link")
	}
}
