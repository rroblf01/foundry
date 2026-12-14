package admin

import (
	"context"
	"strings"

	"github.com/rroblf01/foundry/v3/contrib/auth"
)

func (admin *ModelAdmin) permissionHook(action string) func(context.Context, *auth.User, any) bool {
	switch action {
	case "view":
		return admin.Options.HasViewPermission
	case "add":
		return admin.Options.HasAddPermission
	case "change":
		return admin.Options.HasChangePermission
	case "delete":
		return admin.Options.HasDeletePermission
	}
	return nil
}

// permissionAllowed applies the configured hook, then the auth codename
// check. Superusers always pass.
func (admin *ModelAdmin) permissionAllowed(ctx context.Context, user *auth.User, action string, object any) (bool, error) {
	if user == nil {
		return false, nil
	}
	if user.IsSuperuser {
		return true, nil
	}
	if hook := admin.permissionHook(action); hook != nil {
		return hook(ctx, user, object), nil
	}
	return user.HasPerm(ctx, action+"_"+strings.ToLower(admin.Name))
}
