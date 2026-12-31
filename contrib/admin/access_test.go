package admin

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3/contrib/auth"
	"github.com/rroblf01/foundry/v3/orm"
)

func TestDashboardShowsOnlyPermittedModels(t *testing.T) {
	handler, _, ctx := newAdmin(t)
	staff, err := auth.CreateUser(ctx, "clerk", "", "pw")
	if err != nil {
		t.Fatal(err)
	}
	staff.IsStaff = true
	if err := orm.Save(ctx, staff); err != nil {
		t.Fatal(err)
	}
	cookie := login(t, handler, "clerk", "pw")
	body := do(handler, http.MethodGet, "/admin/", cookie, nil).Body.String()
	if strings.Contains(body, `href="/admin/admin/adminitem/"`) || !strings.Contains(body, "have permission to view or edit anything") {
		t.Fatalf("a staff user without permissions sees models: %s", body)
	}

	permission := &auth.Permission{Codename: "view_adminitem", Name: "Can view item", AppLabel: "admin"}
	existing, err := orm.Objects[auth.Permission]().Filter("Codename", "view_adminitem").First(ctx)
	if err == nil {
		permission = existing
	} else if err := orm.Create(ctx, permission); err != nil {
		t.Fatal(err)
	}
	if err := staff.UserPermissions.Add(ctx, permission); err != nil {
		t.Fatal(err)
	}
	codenames, err := staff.AllPermissions(ctx)
	if err != nil || !slices.Equal(codenames, []string{"view_adminitem"}) {
		t.Fatalf("AllPermissions = %v, %v", codenames, err)
	}
	body = do(handler, http.MethodGet, "/admin/", cookie, nil).Body.String()
	if !strings.Contains(body, `href="/admin/admin/adminitem/"`) || strings.Contains(body, `adminitem/add/`) {
		t.Fatalf("view-only dashboard: %s", body)
	}
	list := do(handler, http.MethodGet, "/admin/admin/adminitem/", cookie, nil).Body.String()
	if strings.Contains(list, `adminitem/add/`) || strings.Contains(list, "delete_selected") {
		t.Fatalf("view-only changelist offers add or delete: %s", list)
	}

	admin, _ := Lookup("admin", "adminitem")
	admin.Options.HasModulePermission = func(context.Context, *auth.User) bool { return false }
	defer func() { admin.Options.HasModulePermission = nil }()
	body = do(handler, http.MethodGet, "/admin/", cookie, nil).Body.String()
	if strings.Contains(body, `href="/admin/admin/adminitem/"`) {
		t.Fatal("HasModulePermission=false must hide the model")
	}
}
