package auth

import (
	"context"
	"slices"

	"github.com/rroblf01/foundry/v3/orm"
)

// String is the group name, like Django's Group.__str__.
func (g Group) String() string { return g.Name }

// HasPerms reports whether the user holds every codename (has_perms).
func (u *User) HasPerms(ctx context.Context, codenames ...string) (bool, error) {
	for _, codename := range codenames {
		allowed, err := u.HasPerm(ctx, codename)
		if err != nil || !allowed {
			return false, err
		}
	}
	return true, nil
}

// AllPermissions returns the sorted codenames the user holds directly or
// through groups, like Django's get_all_permissions. Superusers hold every
// permission and deactivated users none.
func (u *User) AllPermissions(ctx context.Context) ([]string, error) {
	if !u.IsActive {
		return nil, nil
	}
	var permissions []Permission
	if u.IsSuperuser {
		all, err := orm.Objects[Permission]().All(ctx)
		if err != nil {
			return nil, err
		}
		permissions = all
	} else {
		direct, err := u.UserPermissions.All(ctx)
		if err != nil {
			return nil, err
		}
		permissions = direct
		groups, err := u.Groups.All(ctx)
		if err != nil {
			return nil, err
		}
		for i := range groups {
			granted, err := groups[i].Permissions.All(ctx)
			if err != nil {
				return nil, err
			}
			permissions = append(permissions, granted...)
		}
	}
	codenames := make([]string, 0, len(permissions))
	for _, permission := range permissions {
		codenames = append(codenames, permission.Codename)
	}
	slices.Sort(codenames)
	return slices.Compact(codenames), nil
}
