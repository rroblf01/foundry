package auth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3/orm"
	"github.com/rroblf01/foundry/v3/sessions"
	"github.com/rroblf01/foundry/v3/web"
)

func groupTestHandler(t *testing.T) (http.Handler, *http.Cookie, *User) {
	t.Helper()
	connection, ctx := setup(t)
	root, err := CreateSuperuser(ctx, "group-root", "group-root@example.com", "Pass1234!")
	if err != nil {
		t.Fatal(err)
	}
	store, err := sessions.NewDBStore(ctx, connection)
	if err != nil {
		t.Fatal(err)
	}
	manager := sessions.NewManager(store)
	mux := http.NewServeMux()
	mux.Handle("/accounts/", web.Include("accounts/", URLs()))
	mux.HandleFunc("/login", func(w http.ResponseWriter, r *http.Request) {
		LoginView(w, &web.Request{Request: r})
	})
	handler := manager.Middleware(Middleware(mux))
	form := url.Values{"username": {"group-root"}, "password": {"Pass1234!"}}
	request := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader(form.Encode()))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusFound {
		t.Fatalf("login = %d", recorder.Code)
	}
	var cookie *http.Cookie
	for _, candidate := range recorder.Result().Cookies() {
		if candidate.Name == "sessionid" {
			cookie = candidate
		}
	}
	if cookie == nil {
		t.Fatal("no session cookie")
	}
	return handler, cookie, root
}

func groupRequest(handler http.Handler, method, target string, cookie *http.Cookie, values url.Values) *httptest.ResponseRecorder {
	var body *strings.Reader
	if values != nil {
		body = strings.NewReader(values.Encode())
	}
	var request *http.Request
	if body == nil {
		request = httptest.NewRequest(method, target, nil)
	} else {
		request = httptest.NewRequest(method, target, body)
		request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if cookie != nil {
		request.AddCookie(cookie)
	}
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	return recorder
}

func TestGroupAndPermissionManagement(t *testing.T) {
	handler, cookie, root := groupTestHandler(t)
	ctx := context.Background()
	permissions, err := allPermissions(ctx)
	if err != nil {
		t.Fatal(err)
	}
	ids := make(map[string]int64)
	for _, permission := range permissions {
		ids[permission.Codename] = permission.ID
	}
	if ids["view_group"] == 0 || ids["change_user"] == 0 {
		t.Fatalf("auto permissions missing: %v", ids)
	}
	create := groupRequest(handler, http.MethodPost, "/accounts/groups/add/", cookie, url.Values{
		"name":        {"Editors"},
		"permissions": {strconv.FormatInt(ids["view_group"], 10), strconv.FormatInt(ids["view_permission"], 10)},
	})
	if create.Code != http.StatusFound {
		t.Fatalf("create group = %d: %s", create.Code, create.Body.String())
	}
	group, err := orm.Objects[Group]().Filter("Name", "Editors").First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	groupPermissions, err := group.Permissions.All(ctx)
	if err != nil || len(groupPermissions) != 2 {
		t.Fatalf("group permissions = %+v, %v", groupPermissions, err)
	}
	list := groupRequest(handler, http.MethodGet, "/accounts/groups/", cookie, nil)
	if list.Code != http.StatusOK || !strings.Contains(list.Body.String(), "Editors") {
		t.Fatalf("group list = %d %q", list.Code, list.Body.String())
	}
	permissionList := groupRequest(handler, http.MethodGet, "/accounts/permissions/", cookie, nil)
	if permissionList.Code != http.StatusOK || !strings.Contains(permissionList.Body.String(), "view_group") {
		t.Fatalf("permission list = %d", permissionList.Code)
	}

	assign := groupRequest(handler, http.MethodPost, "/accounts/users/"+strconv.FormatInt(root.ID, 10)+"/permissions/", cookie, url.Values{
		"groups":      {strconv.FormatInt(group.ID, 10)},
		"permissions": {strconv.FormatInt(ids["change_user"], 10)},
	})
	if assign.Code != http.StatusFound {
		t.Fatalf("assign = %d: %s", assign.Code, assign.Body.String())
	}
	updated, err := orm.Objects[User]().Get(ctx, "ID", root.ID)
	if err != nil {
		t.Fatal(err)
	}
	groups, err := updated.Groups.All(ctx)
	if err != nil || len(groups) != 1 || groups[0].ID != group.ID {
		t.Fatalf("user groups = %+v, %v", groups, err)
	}
	direct, err := updated.UserPermissions.All(ctx)
	if err != nil || len(direct) != 1 || direct[0].Codename != "change_user" {
		t.Fatalf("user permissions = %+v, %v", direct, err)
	}
}

func TestGroupManagementPermissions(t *testing.T) {
	handler, _, _ := groupTestHandler(t)
	ctx := context.Background()
	staff, err := CreateUser(ctx, "group-staff", "", "pw")
	if err != nil {
		t.Fatal(err)
	}
	staff.IsStaff = true
	if err := orm.Save(ctx, staff); err != nil {
		t.Fatal(err)
	}
	form := url.Values{"username": {"group-staff"}, "password": {"pw"}}
	request := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader(form.Encode()))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	var cookie *http.Cookie
	for _, candidate := range recorder.Result().Cookies() {
		if candidate.Name == "sessionid" {
			cookie = candidate
		}
	}
	denied := groupRequest(handler, http.MethodGet, "/accounts/groups/", cookie, nil)
	if denied.Code != http.StatusForbidden {
		t.Fatalf("staff without permission = %d", denied.Code)
	}
}
