package admin

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v2/contrib/auth"
	"github.com/rroblf01/foundry/v2/orm"
)

func TestRecentActionsDashboard(t *testing.T) {
	handler, cookie, ctx := newAdmin(t)
	add := do(handler, http.MethodPost, "/admin/admin/adminitem/add/", cookie,
		url.Values{"Name": {"Dashboard item"}, "Active": {"on"}})
	if add.Code != http.StatusFound {
		t.Fatalf("add = %d", add.Code)
	}
	dashboard := do(handler, http.MethodGet, "/admin/", cookie, nil)
	if dashboard.Code != http.StatusOK {
		t.Fatalf("dashboard = %d", dashboard.Code)
	}
	body := dashboard.Body.String()
	for _, want := range []string{"Recent actions", "Items", "root", "add"} {
		if !strings.Contains(body, want) {
			t.Errorf("dashboard missing %q", want)
		}
	}

	itemSchema, err := orm.SchemaFor[adminItem]()
	if err != nil {
		t.Fatal(err)
	}
	noteSchema, err := orm.SchemaFor[adminNote]()
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range []*LogEntry{
		{Actor: "root", AppLabel: itemSchema.AppLabel, ModelName: itemSchema.Name, ObjectID: 1, ObjectRepr: "ITEM-ONLY", Action: "change"},
		{Actor: "root", AppLabel: noteSchema.AppLabel, ModelName: noteSchema.Name, ObjectID: 1, ObjectRepr: "NOTE-ONLY", Action: "change"},
	} {
		if err := orm.Create(ctx, entry); err != nil {
			t.Fatal(err)
		}
	}
	staff, err := auth.CreateUser(ctx, "dashboard-staff", "", "pw")
	if err != nil {
		t.Fatal(err)
	}
	staff.IsStaff = true
	if err := orm.Save(ctx, staff); err != nil {
		t.Fatal(err)
	}
	permission := &auth.Permission{AppLabel: itemSchema.AppLabel, Codename: "view_adminitem", Name: "Can view item"}
	if err := orm.Create(ctx, permission); err != nil {
		t.Fatal(err)
	}
	if err := staff.UserPermissions.Add(ctx, permission); err != nil {
		t.Fatal(err)
	}
	staffCookie := login(t, handler, "dashboard-staff", "pw")
	staffDashboard := do(handler, http.MethodGet, "/admin/", staffCookie, nil)
	body = staffDashboard.Body.String()
	if !strings.Contains(body, "ITEM-ONLY") {
		t.Error("permitted recent action is missing")
	}
	if strings.Contains(body, "NOTE-ONLY") {
		t.Error("unpermitted recent action leaked into the dashboard")
	}
}
