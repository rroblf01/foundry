package admin

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v2/contrib/auth"
	"github.com/rroblf01/foundry/v2/orm"
	"github.com/rroblf01/foundry/v2/sessions"
	"github.com/rroblf01/foundry/v2/web"
)

type negativeActionItem struct {
	orm.Model
	Name string `foundry:"CharField,max_length=50"`
}

func (negativeActionItem) Meta() orm.Meta {
	return orm.Meta{TableName: "negative_action_items"}
}

func init() { _ = orm.TryRegister[negativeActionItem]() }

func TestNegativeModelViewPermissions(t *testing.T) {
	handler, _, ctx := newAdmin(t)
	item := createItem(t, ctx, "Secret", true)
	staff, err := auth.CreateUser(ctx, "noperm", "", "pw")
	if err != nil {
		t.Fatal(err)
	}
	staff.IsStaff = true
	if err := orm.Save(ctx, staff); err != nil {
		t.Fatal(err)
	}
	cookie := login(t, handler, "noperm", "pw")

	schema, err := orm.SchemaFor[adminItem]()
	if err != nil {
		t.Fatal(err)
	}
	base := "/admin/" + schema.AppLabel + "/" + strings.ToLower(schema.Name) + "/"
	id := strconv.FormatInt(item.ID, 10)
	cases := []struct {
		name   string
		method string
		target string
		form   url.Values
	}{
		{"changelist", http.MethodGet, base, nil},
		{"add", http.MethodGet, base + "add/", nil},
		{"change", http.MethodGet, base + id + "/change/", nil},
		{"delete", http.MethodGet, base + id + "/delete/", nil},
		{"history", http.MethodGet, base + id + "/history/", nil},
		{"autocomplete", http.MethodGet, "/admin/autocomplete/?app=admin&model=adminitem&field=Name", nil},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			response := do(handler, test.method, test.target, cookie, test.form)
			if response.Code != http.StatusForbidden {
				t.Fatalf("%s = %d, want 403: %s", test.target, response.Code, response.Body.String())
			}
		})
	}

	changePerm := &auth.Permission{AppLabel: "admin", Codename: "change_adminitem", Name: "Can change item"}
	if err := orm.Create(ctx, changePerm); err != nil {
		t.Fatal(err)
	}
	if err := staff.UserPermissions.Add(ctx, changePerm); err != nil {
		t.Fatal(err)
	}
	if err := orm.Create(ctx, &adminNote{Item: orm.FK[adminItem]{Value: item, ID: item.ID}, Body: "inline-note-body"}); err != nil {
		t.Fatal(err)
	}
	page := do(handler, http.MethodGet, base+id+"/change/", cookie, nil)
	if page.Code != http.StatusOK {
		t.Fatalf("change with permission = %d", page.Code)
	}
	if strings.Contains(page.Body.String(), "inline-note-body") {
		t.Fatal("inline rendered without its permission")
	}
}

func TestNegativeActionPermission(t *testing.T) {
	_, _, ctx := newAdmin(t)
	connection, err := orm.Connection(ctx, "default")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := connection.Exec(ctx,
		`CREATE TABLE negative_action_items (id INTEGER PRIMARY KEY, name TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	site := NewSite("Negative")
	site.BasePath = "/negative/"
	actionRuns := 0
	if err := RegisterOn[negativeActionItem](site, Options{
		VerboseName: "Negative actions",
		ListDisplay: []string{"Name"},
		Actions: []Action{{
			Name:       "purge",
			Label:      "Purge",
			Permission: "delete_negativeactionitem",
			Run: func(context.Context, []int64) error {
				actionRuns++
				return nil
			},
		}},
	}); err != nil {
		t.Fatal(err)
	}
	item := &negativeActionItem{Name: "Target"}
	if err := orm.Create(ctx, item); err != nil {
		t.Fatal(err)
	}
	staff, err := auth.CreateUser(ctx, "action-noperm", "", "pw")
	if err != nil {
		t.Fatal(err)
	}
	staff.IsStaff = true
	if err := orm.Save(ctx, staff); err != nil {
		t.Fatal(err)
	}
	viewPermission := &auth.Permission{AppLabel: "admin", Codename: "view_negativeactionitem", Name: "Can view"}
	if err := orm.Create(ctx, viewPermission); err != nil {
		t.Fatal(err)
	}
	if err := staff.UserPermissions.Add(ctx, viewPermission); err != nil {
		t.Fatal(err)
	}
	store, err := sessions.NewDBStore(ctx, connection)
	if err != nil {
		t.Fatal(err)
	}
	manager := sessions.NewManager(store)
	router := web.Include("negative/", site.URLs())
	handler := manager.Middleware(auth.Middleware(router))
	cookie := loginAt(t, handler, "/negative/login/", "action-noperm", "pw")
	target := "/negative/admin/negativeactionitem/"
	form := url.Values{"action": {"purge"}, "_selected": {strconv.FormatInt(item.ID, 10)}}
	if page := do(handler, http.MethodPost, target, cookie, form); page.Code != http.StatusForbidden {
		t.Fatalf("action without permission = %d, want 403", page.Code)
	}
	if actionRuns != 0 {
		t.Fatalf("action ran %d times without permission", actionRuns)
	}
	permission := &auth.Permission{AppLabel: "admin", Codename: "delete_negativeactionitem", Name: "Can purge"}
	if err := orm.Create(ctx, permission); err != nil {
		t.Fatal(err)
	}
	if err := staff.UserPermissions.Add(ctx, permission); err != nil {
		t.Fatal(err)
	}
	if page := do(handler, http.MethodPost, target, cookie, form); page.Code != http.StatusFound {
		t.Fatalf("action with permission = %d, want 302: %s", page.Code, page.Body.String())
	}
	if actionRuns != 1 {
		t.Fatalf("action ran %d times, want 1", actionRuns)
	}
}
