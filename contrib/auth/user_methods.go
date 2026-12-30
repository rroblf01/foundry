package auth

import "context"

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
