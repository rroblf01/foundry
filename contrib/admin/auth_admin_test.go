package admin

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3/contrib/auth"
	"github.com/rroblf01/foundry/v3/orm"
)

func TestRegisterAuthManagesUsers(t *testing.T) {
	handler, cookie, ctx := newAdmin(t)
	if err := RegisterAuth(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		UnregisterModel[auth.User]()
		UnregisterModel[auth.Group]()
	})
	if err := RegisterAuth(); err != nil {
		t.Fatalf("second registration: %v", err)
	}

	add := do(handler, http.MethodGet, "/admin/auth/user/add/", cookie, nil).Body.String()
	for _, want := range []string{`name="Username"`, `name="password1"`, `name="password2"`} {
		if !strings.Contains(add, want) {
			t.Errorf("add form misses %s", want)
		}
	}
	if strings.Contains(add, `name="Password"`) {
		t.Error("add form exposes the password hash field")
	}

	mismatch := do(handler, http.MethodPost, "/admin/auth/user/add/", cookie, url.Values{
		"Username": {"ana"}, "password1": {"Kx9!vbnm-long"}, "password2": {"other"},
	})
	if mismatch.Code != http.StatusOK || !strings.Contains(mismatch.Body.String(), "match") {
		t.Fatalf("mismatch = %d", mismatch.Code)
	}
	created := do(handler, http.MethodPost, "/admin/auth/user/add/", cookie, url.Values{
		"Username": {"ana"}, "password1": {"Kx9!vbnm-long"}, "password2": {"Kx9!vbnm-long"},
	})
	if created.Code != http.StatusFound {
		t.Fatalf("create = %d: %s", created.Code, created.Body.String())
	}
	user, err := orm.Objects[auth.User]().Filter("Username", "ana").First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !user.IsActive || user.IsStaff || !user.CheckPassword("Kx9!vbnm-long") {
		t.Fatalf("created user = %+v", user)
	}

	group := &auth.Group{Name: "editors"}
	if err := orm.Create(ctx, group); err != nil {
		t.Fatal(err)
	}
	permission := &auth.Permission{AppLabel: "blog", Codename: "add_post", Name: "Can add post"}
	if err := orm.Create(ctx, permission); err != nil {
		t.Fatal(err)
	}
	groupPage := do(handler, http.MethodGet, "/admin/auth/group/add/", cookie, nil).Body.String()
	if !strings.Contains(groupPage, "blog | Can add post") {
		t.Error("group form does not label permissions with their app")
	}
	change := "/admin/auth/user/" + strconv.FormatInt(user.ID, 10) + "/change/"
	page := do(handler, http.MethodGet, change, cookie, nil).Body.String()
	if strings.Contains(page, user.Password) {
		t.Error("change form leaks the password hash")
	}
	saved := do(handler, http.MethodPost, change, cookie, url.Values{
		"Username": {"ana"}, "Email": {"ana@example.com"}, "IsActive": {"on"}, "IsStaff": {"on"},
		"Groups": {strconv.FormatInt(group.ID, 10)},
	})
	if saved.Code != http.StatusFound {
		t.Fatalf("change = %d: %s", saved.Code, saved.Body.String())
	}
	if err := user.RefreshFromDB(ctx); err != nil {
		t.Fatal(err)
	}
	if !user.IsStaff || !user.CheckPassword("Kx9!vbnm-long") {
		t.Fatalf("changed user = %+v", user)
	}
	groups, err := user.Groups.All(ctx)
	if err != nil || len(groups) != 1 {
		t.Fatalf("groups = %v, %v", groups, err)
	}

	// Changing your own password keeps the session.
	root, err := orm.Objects[auth.User]().Filter("Username", "root").First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	own := "/admin/auth/user/" + strconv.FormatInt(root.ID, 10) + "/change/"
	response := do(handler, http.MethodPost, own, cookie, url.Values{
		"Username": {"root"}, "IsActive": {"on"}, "IsStaff": {"on"}, "IsSuperuser": {"on"},
		"password1": {"Kx9!vbnm-long"}, "password2": {"Kx9!vbnm-long"},
	})
	if response.Code != http.StatusFound {
		t.Fatalf("own password = %d: %s", response.Code, response.Body.String())
	}
	if after := do(handler, http.MethodGet, "/admin/", cookie, nil); after.Code != http.StatusOK {
		t.Fatalf("session lost after own password change: %d", after.Code)
	}
}

func TestUserFormHidesPrivilegesFromStaff(t *testing.T) {
	form, err := newUserForm(&auth.User{IsStaff: true}, &auth.User{})
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range form.Fields() {
		switch field.Name {
		case "IsStaff", "IsSuperuser", "Groups", "UserPermissions":
			t.Errorf("staff editor can change %s", field.Name)
		}
	}
}
