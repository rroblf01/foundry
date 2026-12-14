package admin

import (
	"context"
	"net/http"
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

func TestPermissionHooks(t *testing.T) {
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "permissions.db"))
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
	staff, err := auth.CreateUser(ctx, "staff", "staff@example.com", "pw")
	if err != nil {
		t.Fatal(err)
	}
	staff.IsStaff = true
	if err := orm.Save(ctx, staff); err != nil {
		t.Fatal(err)
	}
	allowed := adminOptionItem{Name: "Allowed"}
	denied := adminOptionItem{Name: "Denied"}
	if err := orm.Create(ctx, &allowed); err != nil {
		t.Fatal(err)
	}
	if err := orm.Create(ctx, &denied); err != nil {
		t.Fatal(err)
	}

	site := NewSite("Permissions")
	site.BasePath = "/perm/"
	if err := RegisterOn[adminOptionItem](site, Options{
		VerboseName: "Option items",
		ListDisplay: []string{"Name"},
		HasViewPermission: func(context.Context, *auth.User, any) bool {
			return true
		},
		HasChangePermission: func(_ context.Context, _ *auth.User, object any) bool {
			item, ok := object.(*adminOptionItem)
			return ok && item.Name == "Allowed"
		},
	}); err != nil {
		t.Fatal(err)
	}
	store, err := sessions.NewDBStore(ctx, connection)
	if err != nil {
		t.Fatal(err)
	}
	manager := sessions.NewManager(store)
	router := web.Include("perm/", site.URLs())
	handler := manager.Middleware(auth.Middleware(router))
	cookie := loginAt(t, handler, "/perm/login/", "staff", "pw")

	schema, err := orm.SchemaFor[adminOptionItem]()
	if err != nil {
		t.Fatal(err)
	}
	base := "/perm/" + schema.AppLabel + "/" + strings.ToLower(schema.Name) + "/"
	if page := request(handler, http.MethodGet, base, cookie); page.Code != http.StatusOK {
		t.Fatalf("changelist = %d", page.Code)
	}
	if page := request(handler, http.MethodGet, base+strconv.FormatInt(allowed.ID, 10)+"/change/", cookie); page.Code != http.StatusOK {
		t.Fatalf("allowed change = %d", page.Code)
	}
	if page := request(handler, http.MethodGet, base+strconv.FormatInt(denied.ID, 10)+"/change/", cookie); page.Code != http.StatusForbidden {
		t.Fatalf("denied change = %d", page.Code)
	}
}

func TestPermissionHookUnit(t *testing.T) {
	site := NewSite("Unit")
	if err := RegisterOn[adminOptionItem](site, Options{
		HasViewPermission: func(_ context.Context, _ *auth.User, object any) bool {
			return object != nil
		},
	}); err != nil {
		t.Fatal(err)
	}
	admin, _ := site.Lookup("admin", "adminoptionitem")
	user := &auth.User{}
	if allowed, _ := admin.permissionAllowed(context.Background(), user, "view", nil); allowed {
		t.Fatal("hook accepted a nil object")
	}
	if allowed, _ := admin.permissionAllowed(context.Background(), user, "view", &adminOptionItem{}); !allowed {
		t.Fatal("hook rejected an object")
	}
	user.IsSuperuser = true
	if allowed, _ := admin.permissionAllowed(context.Background(), user, "view", nil); !allowed {
		t.Fatal("superuser did not bypass the hook")
	}
}
