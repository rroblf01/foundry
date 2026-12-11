package auth

import (
	"context"
	"errors"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"

	"github.com/rroblf01/foundry/csrf"
	"github.com/rroblf01/foundry/errs"
	"github.com/rroblf01/foundry/orm"
	"github.com/rroblf01/foundry/web"
)

func csrfField(r *web.Request) string {
	token := csrf.Token(r.Request)
	if token == "" {
		return ""
	}
	return `<input type="hidden" name="csrfmiddlewaretoken" value="` + html.EscapeString(token) + `">`
}

func groupListPath(r *web.Request) string {
	if index := strings.Index(r.URL.Path, "/groups/"); index >= 0 {
		return r.URL.Path[:index+len("/groups/")]
	}
	return "/accounts/groups/"
}

// GroupListView lists groups and links to their edit forms.
func GroupListView(w http.ResponseWriter, r *web.Request) {
	user, ok := groupPermission(w, r, "view_group")
	if !ok {
		return
	}
	groups, err := orm.Objects[Group]().OrderBy("Name").All(r.Context())
	if err != nil {
		web.ServerError(w, r, err)
		return
	}
	var builder strings.Builder
	builder.WriteString(`<p><a class="button" href="add/">Add group</a></p><table><thead><tr><th>Group</th></tr></thead><tbody>`)
	for _, group := range groups {
		fmt.Fprintf(&builder, `<tr><td><a href="%d/change/">%s</a></td></tr>`, group.ID, html.EscapeString(group.Name))
	}
	builder.WriteString(`</tbody></table>`)
	renderGroupPage(w, r, user, "Groups", builder.String())
}

// GroupChangeView creates or edits a group and its permissions.
func GroupChangeView(w http.ResponseWriter, r *web.Request) {
	creating := strings.HasSuffix(r.URL.Path, "/add/")
	codename := "change_group"
	if creating {
		codename = "add_group"
	}
	user, ok := groupPermission(w, r, codename)
	if !ok {
		return
	}
	var group *Group
	if !creating {
		id, err := r.ParamInt("id")
		if err != nil {
			web.NotFound(w, r)
			return
		}
		group, err = orm.Objects[Group]().Get(r.Context(), "ID", id)
		if err != nil {
			if errorsIsNotFound(err) {
				web.NotFound(w, r)
				return
			}
			web.ServerError(w, r, err)
			return
		}
	}
	if r.Method == http.MethodPost {
		if err := r.ParseForm(); err != nil {
			web.BadRequest(w, r, "Could not read the form.")
			return
		}
		name := strings.TrimSpace(r.PostFormValue("name"))
		if name == "" {
			renderGroupForm(w, r, user, group, "Group name is required.")
			return
		}
		if group == nil {
			group = &Group{Name: name}
			if err := orm.Create(r.Context(), group); err != nil {
				web.ServerError(w, r, err)
				return
			}
		} else {
			group.Name = name
			if err := orm.Save(r.Context(), group); err != nil {
				web.ServerError(w, r, err)
				return
			}
		}
		if err := setGroupPermissions(r.Context(), group, r.PostForm["permissions"]); err != nil {
			web.ServerError(w, r, err)
			return
		}
		http.Redirect(w, r.Request, groupListPath(r), http.StatusFound)
		return
	}
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET, POST")
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	renderGroupForm(w, r, user, group, "")
}

// PermissionListView lists available permissions.
func PermissionListView(w http.ResponseWriter, r *web.Request) {
	user, ok := groupPermission(w, r, "view_permission")
	if !ok {
		return
	}
	permissions, err := allPermissions(r.Context())
	if err != nil {
		web.ServerError(w, r, err)
		return
	}
	var builder strings.Builder
	builder.WriteString(`<table><thead><tr><th>App</th><th>Codename</th><th>Name</th></tr></thead><tbody>`)
	for _, permission := range permissions {
		fmt.Fprintf(&builder, `<tr><td>%s</td><td>%s</td><td>%s</td></tr>`,
			html.EscapeString(permission.AppLabel), html.EscapeString(permission.Codename), html.EscapeString(permission.Name))
	}
	builder.WriteString(`</tbody></table>`)
	renderGroupPage(w, r, user, "Permissions", builder.String())
}

// UserPermissionsView edits a user's groups and direct permissions.
func UserPermissionsView(w http.ResponseWriter, r *web.Request) {
	user, ok := groupPermission(w, r, "change_user")
	if !ok {
		return
	}
	id, err := r.ParamInt("id")
	if err != nil {
		web.NotFound(w, r)
		return
	}
	target, err := orm.Objects[User]().Get(r.Context(), "ID", id)
	if err != nil {
		if errorsIsNotFound(err) {
			web.NotFound(w, r)
			return
		}
		web.ServerError(w, r, err)
		return
	}
	if r.Method == http.MethodPost {
		if err := r.ParseForm(); err != nil {
			web.BadRequest(w, r, "Could not read the form.")
			return
		}
		if err := setUserGroups(r.Context(), target, r.PostForm["groups"]); err != nil {
			web.ServerError(w, r, err)
			return
		}
		if err := setUserPermissions(r.Context(), target, r.PostForm["permissions"]); err != nil {
			web.ServerError(w, r, err)
			return
		}
		http.Redirect(w, r.Request, r.URL.Path, http.StatusFound)
		return
	}
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET, POST")
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	groups, err := orm.Objects[Group]().OrderBy("Name").All(r.Context())
	if err != nil {
		web.ServerError(w, r, err)
		return
	}
	permissions, err := allPermissions(r.Context())
	if err != nil {
		web.ServerError(w, r, err)
		return
	}
	selectedGroups, err := target.Groups.All(r.Context())
	if err != nil {
		web.ServerError(w, r, err)
		return
	}
	selectedPermissions, err := target.UserPermissions.All(r.Context())
	if err != nil {
		web.ServerError(w, r, err)
		return
	}
	groupIDs := make(map[int64]bool)
	for _, group := range selectedGroups {
		groupIDs[group.ID] = true
	}
	permissionIDs := make(map[int64]bool)
	for _, permission := range selectedPermissions {
		permissionIDs[permission.ID] = true
	}
	var builder strings.Builder
	fmt.Fprintf(&builder, `<form method="post">%s`, csrfField(r))
	builder.WriteString(`<h2>Groups</h2>`)
	for _, group := range groups {
		checked := ""
		if groupIDs[group.ID] {
			checked = " checked"
		}
		fmt.Fprintf(&builder, `<label><input type="checkbox" name="groups" value="%d"%s> %s</label><br>`,
			group.ID, checked, html.EscapeString(group.Name))
	}
	builder.WriteString(`<h2>Direct permissions</h2>`)
	for _, permission := range permissions {
		checked := ""
		if permissionIDs[permission.ID] {
			checked = " checked"
		}
		fmt.Fprintf(&builder, `<label><input type="checkbox" name="permissions" value="%d"%s> %s.%s</label><br>`,
			permission.ID, checked, html.EscapeString(permission.AppLabel), html.EscapeString(permission.Codename))
	}
	builder.WriteString(`<button class="button" type="submit">Save</button></form>`)
	renderGroupPage(w, r, user, "Permissions for "+target.Username, builder.String())
}

func groupPermission(w http.ResponseWriter, r *web.Request, codename string) (*User, bool) {
	user, ok := CurrentUser(r)
	if !ok {
		http.Redirect(w, r.Request, LoginURL+"?next="+url.QueryEscape(r.URL.RequestURI()), http.StatusFound)
		return nil, false
	}
	if user.IsSuperuser {
		return user, true
	}
	allowed, err := user.HasPerm(r.Context(), codename)
	if err != nil {
		web.ServerError(w, r, err)
		return nil, false
	}
	if !allowed {
		web.PermissionDenied(w, r)
		return nil, false
	}
	return user, true
}

func renderGroupForm(w http.ResponseWriter, r *web.Request, user *User, group *Group, message string) {
	permissions, err := allPermissions(r.Context())
	if err != nil {
		web.ServerError(w, r, err)
		return
	}
	selected := make(map[int64]bool)
	name := ""
	if group != nil {
		name = group.Name
		current, err := group.Permissions.All(r.Context())
		if err != nil {
			web.ServerError(w, r, err)
			return
		}
		for _, permission := range current {
			selected[permission.ID] = true
		}
	}
	var builder strings.Builder
	if message != "" {
		fmt.Fprintf(&builder, `<p class="error">%s</p>`, html.EscapeString(message))
	}
	fmt.Fprintf(&builder, `<form method="post">%s<label for="id_name">Name</label><input id="id_name" name="name" value="%s">`,
		csrfField(r), html.EscapeString(name))
	builder.WriteString(`<h2>Permissions</h2>`)
	for _, permission := range permissions {
		checked := ""
		if selected[permission.ID] {
			checked = " checked"
		}
		fmt.Fprintf(&builder, `<label><input type="checkbox" name="permissions" value="%d"%s> %s.%s</label><br>`,
			permission.ID, checked, html.EscapeString(permission.AppLabel), html.EscapeString(permission.Codename))
	}
	builder.WriteString(`<button class="button" type="submit">Save</button></form>`)
	renderGroupPage(w, r, user, "Group", builder.String())
}

func renderGroupPage(w http.ResponseWriter, r *web.Request, user *User, title, body string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	fmt.Fprintf(w, `<!DOCTYPE html><html><head><meta charset="utf-8"><title>%s</title></head><body><h1>%s</h1>%s</body></html>`,
		html.EscapeString(title), html.EscapeString(title), body)
}

func allPermissions(ctx context.Context) ([]Permission, error) {
	permissions, err := orm.Objects[Permission]().All(ctx)
	if err != nil {
		return nil, err
	}
	sort.Slice(permissions, func(i, j int) bool {
		if permissions[i].AppLabel != permissions[j].AppLabel {
			return permissions[i].AppLabel < permissions[j].AppLabel
		}
		return permissions[i].Codename < permissions[j].Codename
	})
	return permissions, nil
}

func parseIDs(values []string) ([]int64, error) {
	ids := make([]int64, 0, len(values))
	for _, raw := range values {
		id, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || id <= 0 {
			return nil, errs.ImproperlyConfigured("invalid id %q", raw)
		}
		ids = append(ids, id)
	}
	return ids, nil
}

func setGroupPermissions(ctx context.Context, group *Group, values []string) error {
	ids, err := parseIDs(values)
	if err != nil {
		return err
	}
	if err := group.Permissions.Clear(ctx); err != nil {
		return err
	}
	for _, id := range ids {
		permission, err := orm.Objects[Permission]().Get(ctx, "ID", id)
		if err != nil {
			return err
		}
		if err := group.Permissions.Add(ctx, permission); err != nil {
			return err
		}
	}
	return nil
}

func setUserGroups(ctx context.Context, user *User, values []string) error {
	ids, err := parseIDs(values)
	if err != nil {
		return err
	}
	if err := user.Groups.Clear(ctx); err != nil {
		return err
	}
	for _, id := range ids {
		group, err := orm.Objects[Group]().Get(ctx, "ID", id)
		if err != nil {
			return err
		}
		if err := user.Groups.Add(ctx, group); err != nil {
			return err
		}
	}
	return nil
}

func setUserPermissions(ctx context.Context, user *User, values []string) error {
	ids, err := parseIDs(values)
	if err != nil {
		return err
	}
	if err := user.UserPermissions.Clear(ctx); err != nil {
		return err
	}
	for _, id := range ids {
		permission, err := orm.Objects[Permission]().Get(ctx, "ID", id)
		if err != nil {
			return err
		}
		if err := user.UserPermissions.Add(ctx, permission); err != nil {
			return err
		}
	}
	return nil
}

func errorsIsNotFound(err error) bool {
	return errors.Is(err, errs.ErrDoesNotExist)
}
