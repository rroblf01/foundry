package admin

import (
	"context"
	"strings"

	"github.com/rroblf01/foundry/v3/contrib/auth"
)

// modelAccess is what one staff user may do with a registered model, as far as
// the dashboard and sidebar are concerned.
type modelAccess struct {
	admin *ModelAdmin
	view  bool
	add   bool
}

// visibleModels returns the models the user has any permission on, like
// Django's get_app_list. Options.HasModulePermission can hide a model.
func (s *AdminSite) visibleModels(ctx context.Context, user *auth.User) ([]modelAccess, error) {
	if user == nil {
		return nil, nil
	}
	// The codenames are read once instead of once per model and action.
	codenames := map[string]bool{}
	if !user.IsSuperuser {
		list, err := user.AllPermissions(ctx)
		if err != nil {
			return nil, err
		}
		for _, codename := range list {
			codenames[codename] = true
		}
	}
	var out []modelAccess
	for _, admin := range s.Registered() {
		if hook := admin.Options.HasModulePermission; hook != nil && !user.IsSuperuser && !hook(ctx, user) {
			continue
		}
		allowed := func(action string) bool {
			if user.IsSuperuser {
				return true
			}
			if hook := admin.permissionHook(action); hook != nil {
				return hook(ctx, user, nil)
			}
			return codenames[action+"_"+strings.ToLower(admin.Name)]
		}
		access := modelAccess{admin: admin, view: allowed("view"), add: allowed("add")}
		if access.view || access.add || allowed("change") || allowed("delete") {
			out = append(out, access)
		}
	}
	return out, nil
}
