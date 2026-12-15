package admin

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3/contrib/auth"
	"github.com/rroblf01/foundry/v3/orm"
	"github.com/rroblf01/foundry/v3/sessions"
	"github.com/rroblf01/foundry/v3/web"
)

func boolPointer(value bool) *bool { return &value }

func customAdminHandler(t *testing.T, site *AdminSite, ctx context.Context) (http.Handler, *http.Cookie) {
	t.Helper()
	connection, err := orm.Connection(ctx, "default")
	if err != nil {
		t.Fatal(err)
	}
	store, err := sessions.NewDBStore(ctx, connection)
	if err != nil {
		t.Fatal(err)
	}
	manager := sessions.NewManager(store)
	prefix := strings.TrimPrefix(site.Prefix(), "/")
	handler := manager.Middleware(auth.Middleware(web.Include(prefix, site.URLs())))
	cookie := loginAt(t, handler, site.Prefix()+"login/", "root", "pw")
	return handler, cookie
}

func TestShowActionButtonsAndRedirects(t *testing.T) {
	handler, cookie, ctx := newAdmin(t)
	base := "/admin/admin/adminitem/"
	addPage := do(handler, http.MethodGet, base+"add/", cookie, nil)
	if addPage.Code != http.StatusOK {
		t.Fatalf("add page = %d", addPage.Code)
	}
	for _, want := range []string{`name="_continue"`, `name="_addanother"`, `>Cancel</a>`, "Save and continue", "Save and add another"} {
		if !strings.Contains(addPage.Body.String(), want) {
			t.Errorf("add page missing %q", want)
		}
	}

	continued := do(handler, http.MethodPost, base+"add/", cookie, mapToValues(map[string]string{
		"Name": "Continued", "Active": "on", "_continue": "1",
	}))
	if continued.Code != http.StatusFound {
		t.Fatalf("continue add = %d: %s", continued.Code, continued.Body.String())
	}
	item, err := orm.Objects[adminItem]().Filter("Name", "Continued").First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	changePath := base + strconv.FormatInt(item.ID, 10) + "/change/"
	if location := continued.Header().Get("Location"); location != changePath {
		t.Fatalf("continue add location = %q, want %q", location, changePath)
	}
	again := do(handler, http.MethodPost, base+"add/", cookie, mapToValues(map[string]string{
		"Name": "Another", "Active": "on", "_addanother": "1",
	}))
	if again.Code != http.StatusFound || again.Header().Get("Location") != base+"add/" {
		t.Fatalf("add another = %d %q", again.Code, again.Header().Get("Location"))
	}

	changePage := do(handler, http.MethodGet, changePath, cookie, nil)
	body := changePage.Body.String()
	for _, want := range []string{`name="_continue"`, `name="_addanother"`, `/delete/`, `>Cancel</a>`} {
		if !strings.Contains(body, want) {
			t.Errorf("change page missing %q", want)
		}
	}
	continuedChange := do(handler, http.MethodPost, changePath, cookie, mapToValues(map[string]string{
		"Name": "Continued Updated", "Active": "on", "_continue": "1",
	}))
	if continuedChange.Code != http.StatusFound || continuedChange.Header().Get("Location") != changePath {
		t.Fatalf("change continue = %d %q", continuedChange.Code, continuedChange.Header().Get("Location"))
	}
	reloaded, err := orm.Objects[adminItem]().Get(ctx, "ID", item.ID)
	if err != nil || reloaded.Name != "Continued Updated" {
		t.Fatalf("reloaded = %+v, %v", reloaded, err)
	}
	changedAddAnother := do(handler, http.MethodPost, changePath, cookie, mapToValues(map[string]string{
		"Name": "Again", "Active": "on", "_addanother": "1",
	}))
	if changedAddAnother.Code != http.StatusFound || changedAddAnother.Header().Get("Location") != base+"add/" {
		t.Fatalf("change add another = %d %q", changedAddAnother.Code, changedAddAnother.Header().Get("Location"))
	}
}

func TestButtonVisibilityOptions(t *testing.T) {
	_, _, ctx := newAdmin(t)
	site := NewSite("Button controls")
	site.BasePath = "/controls/"
	item := &adminItem{Name: "Controls", Active: true}
	if err := orm.Create(ctx, item); err != nil {
		t.Fatal(err)
	}
	if err := RegisterOn[adminItem](site, Options{
		VerboseName:           "Items",
		ListDisplay:           []string{"Name", "Active"},
		ShowSave:              boolPointer(false),
		ShowSaveAndContinue:   boolPointer(false),
		ShowSaveAndAddAnother: boolPointer(false),
		ShowDelete:            boolPointer(false),
		ShowClose:             boolPointer(false),
	}); err != nil {
		t.Fatal(err)
	}
	handler, cookie := customAdminHandler(t, site, ctx)
	base := "/controls/admin/adminitem/"
	add := request(handler, http.MethodGet, base+"add/", cookie).Body.String()
	for _, unwanted := range []string{`name="_continue"`, `name="_addanother"`, `>Save</button>`, `>Cancel</a>`} {
		if strings.Contains(add, unwanted) {
			t.Errorf("add page unexpectedly contains %q", unwanted)
		}
	}
	changePath := base + strconv.FormatInt(item.ID, 10) + "/change/"
	change := request(handler, http.MethodGet, changePath, cookie).Body.String()
	for _, unwanted := range []string{`name="_continue"`, `name="_addanother"`, `>Save</button>`, `>Cancel</a>`, `href="` + base + strconv.FormatInt(item.ID, 10) + `/delete/"`} {
		if strings.Contains(change, unwanted) {
			t.Errorf("change page unexpectedly contains %q", unwanted)
		}
	}
	deletePage := request(handler, http.MethodGet, base+strconv.FormatInt(item.ID, 10)+"/delete/", cookie)
	if deletePage.Code != http.StatusOK || !strings.Contains(deletePage.Body.String(), `type="submit">Delete</button>`) {
		t.Fatalf("delete page = %d: %s", deletePage.Code, deletePage.Body.String())
	}
	if strings.Contains(deletePage.Body.String(), `>Cancel</a>`) {
		t.Error("delete page rendered Cancel despite ShowClose=false")
	}
}

func TestDisplayOrderFields(t *testing.T) {
	_, _, ctx := newAdmin(t)
	for _, name := range []string{"Zed", "Alpha", "mid"} {
		item := &adminItem{Name: name, Active: true}
		if err := orm.Create(ctx, item); err != nil {
			t.Fatal(err)
		}
	}
	site := NewSite("Ordering")
	site.BasePath = "/ordering/"
	if err := RegisterOn[adminItem](site, Options{
		VerboseName: "Items",
		ListDisplay: []string{"Name", "Upper"},
		DisplayFuncs: map[string]func(context.Context, any) string{
			"Upper": func(context.Context, any) string { return "displayed" },
		},
		SortableBy:         []string{"Upper"},
		DisplayOrderFields: map[string]string{"Upper": "Name"},
		Ordering:           []string{"ID"},
	}); err != nil {
		t.Fatal(err)
	}
	handler, cookie := customAdminHandler(t, site, ctx)
	base := "/ordering/admin/adminitem/"
	ascending := request(handler, http.MethodGet, base+"?o=2", cookie).Body.String()
	if !strings.Contains(ascending, `?o=-2">Upper</a>`) || !strings.Contains(ascending, ">displayed</td>") {
		t.Fatalf("ordering headers/values missing: %s", ascending)
	}
	alpha := strings.Index(ascending, ">Alpha</a>")
	zed := strings.Index(ascending, ">Zed</a>")
	mid := strings.Index(ascending, ">mid</a>")
	if !(alpha >= 0 && alpha < zed && zed < mid) {
		t.Fatalf("ascending order = alpha %d zed %d mid %d", alpha, zed, mid)
	}
	descending := request(handler, http.MethodGet, base+"?o=-2", cookie).Body.String()
	alpha = strings.Index(descending, ">Alpha</a>")
	zed = strings.Index(descending, ">Zed</a>")
	mid = strings.Index(descending, ">mid</a>")
	if !(mid >= 0 && mid < zed && zed < alpha) {
		t.Fatalf("descending order = alpha %d zed %d mid %d", alpha, zed, mid)
	}

	for _, test := range []struct {
		name string
		opts Options
		want string
	}{
		{"column not displayed", Options{
			ListDisplay:        []string{"Name"},
			DisplayOrderFields: map[string]string{"Upper": "Name"},
		}, "must also be in ListDisplay"},
		{"unknown ordering field", Options{
			ListDisplay:        []string{"Name", "Upper"},
			DisplayFuncs:       map[string]func(context.Context, any) string{"Upper": func(context.Context, any) string { return "" }},
			DisplayOrderFields: map[string]string{"Upper": "Missing"},
		}, "unknown field"},
		{"sortable non-field without mapping", Options{
			ListDisplay:  []string{"Name", "Upper"},
			DisplayFuncs: map[string]func(context.Context, any) string{"Upper": func(context.Context, any) string { return "" }},
			SortableBy:   []string{"Upper"},
		}, "SortableBy references unknown field"},
	} {
		t.Run(test.name, func(t *testing.T) {
			err := RegisterOn[adminItem](NewSite("Validation"), test.opts)
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("error = %v, want %q", err, test.want)
			}
		})
	}
}

func TestFieldsetTabsAndLayoutClasses(t *testing.T) {
	_, _, ctx := newAdmin(t)
	site := NewSite("Fieldset tabs")
	site.BasePath = "/tabs/"
	if err := RegisterOn[adminItem](site, Options{
		VerboseName: "Items",
		ListDisplay: []string{"Name"},
		Fieldsets: []Fieldset{
			{Name: "Wide", Classes: "wide extrapretty", Fields: []Field{{Name: "Name"}}},
			{Name: "Tab One", Classes: "tab", Description: "First tab", Fields: []Field{{Name: "Active"}}},
			{Name: "Tab Two", Classes: "tab", Description: "Second tab", Fields: []Field{{Name: "Created"}}},
		},
	}); err != nil {
		t.Fatal(err)
	}
	handler, cookie := customAdminHandler(t, site, ctx)
	page := request(handler, http.MethodGet, "/tabs/admin/adminitem/add/", cookie)
	if page.Code != http.StatusOK {
		t.Fatalf("add page = %d: %s", page.Code, page.Body.String())
	}
	body := page.Body.String()
	for _, want := range []string{
		`<fieldset class="module aligned wide extrapretty">`,
		`<div class="admin-tabs" data-admin-tabs="1">`,
		`role="tablist"`,
		`role="tab"`,
		`aria-selected="true" tabindex="0">Tab One</button>`,
		`aria-selected="false" tabindex="-1">Tab Two</button>`,
		`role="tabpanel"`,
		`<div class="description">First tab</div>`,
		`<div class="description">Second tab</div>`,
		".module.extrapretty",
		".admin-tabs .tab-nav",
		"data-admin-tabs",
		"event.key==='ArrowRight'",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("tabbed add page missing %q", want)
		}
	}
	if strings.Contains(body, `class="tab-panel" role="tabpanel" id="admin-tabs-admin-adminitem-1-panel-1" aria-labelledby="admin-tabs-admin-adminitem-1-tab-1" tabindex="0" hidden`) {
		t.Error("tab panels should remain visible without JavaScript")
	}
}

func mapToValues(input map[string]string) map[string][]string {
	out := make(map[string][]string, len(input))
	for key, value := range input {
		out[key] = []string{value}
	}
	return out
}
