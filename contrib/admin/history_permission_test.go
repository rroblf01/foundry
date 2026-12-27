package admin

import (
	"net/http"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3/contrib/auth"
	"github.com/rroblf01/foundry/v3/orm"
)

func TestAdminGlobalHistoryHonorsModelViewPermissions(t *testing.T) {
	handler, rootCookie, ctx := newAdmin(t)
	item := createItem(t, ctx, "Visible item", true)
	root, err := orm.Objects[auth.User]().Filter("Username", "root").First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	admin, ok := Lookup("admin", "adminitem")
	if !ok {
		t.Fatal("admin model missing")
	}
	if err := recordLog(ctx, root, admin, "add", item.ID, "Secret history object", ""); err != nil {
		t.Fatal(err)
	}
	staff, err := auth.CreateUser(ctx, "history-staff", "staff@example.com", "pw")
	if err != nil {
		t.Fatal(err)
	}
	staff.IsStaff = true
	if err := orm.Save(ctx, staff); err != nil {
		t.Fatal(err)
	}
	staffCookie := login(t, handler, "history-staff", "pw")
	page := do(handler, http.MethodGet, "/admin/history/", staffCookie, nil)
	if page.Code != http.StatusOK {
		t.Fatalf("staff history status = %d", page.Code)
	}
	if strings.Contains(page.Body.String(), "Secret history object") {
		t.Fatalf("staff without view permission saw restricted history:\n%s", page.Body.String())
	}
	rootPage := do(handler, http.MethodGet, "/admin/history/", rootCookie, nil)
	if rootPage.Code != http.StatusOK || !strings.Contains(rootPage.Body.String(), "Secret history object") {
		t.Fatalf("superuser history missing entry: %d\n%s", rootPage.Code, rootPage.Body.String())
	}
}
