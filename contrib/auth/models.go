// Package auth implements users, groups, permissions and authentication, the
// counterpart of django.contrib.auth.
package auth

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/rroblf01/foundry/v3/orm"
)

// User is Foundry's authentication user model (table auth_user).
type User struct {
	orm.Model
	Username    string     `foundry:"CharField,max_length=150,unique,column=username"`
	Password    string     `foundry:"CharField,max_length=256,column=password"`
	Email       string     `foundry:"EmailField,max_length=254,blank,column=email"`
	FirstName   string     `foundry:"CharField,max_length=150,blank,column=first_name"`
	LastName    string     `foundry:"CharField,max_length=150,blank,column=last_name"`
	IsStaff     bool       `foundry:"BooleanField,default=false,column=is_staff"`
	IsActive    bool       `foundry:"BooleanField,default=true,column=is_active"`
	IsSuperuser bool       `foundry:"BooleanField,default=false,column=is_superuser"`
	DateJoined  time.Time  `foundry:"DateTimeField,auto_now_add,column=date_joined"`
	LastLogin   *time.Time `foundry:"DateTimeField,null,column=last_login"`

	Groups          orm.M2M[Group]      `foundry:"ManyToMany,related_name=user_set"`
	UserPermissions orm.M2M[Permission] `foundry:"ManyToMany,related_name=user_set"`
}

// Meta sets the Django-compatible table name.
func (User) Meta() orm.Meta { return orm.Meta{TableName: "auth_user", Ordering: []string{"id"}} }

// Group is a named set of permissions (table auth_group).
type Group struct {
	orm.Model
	Name string `foundry:"CharField,max_length=150,unique,column=name"`

	Permissions orm.M2M[Permission] `foundry:"ManyToMany,related_name=group_set"`
}

// Meta sets the Django-compatible table name.
func (Group) Meta() orm.Meta { return orm.Meta{TableName: "auth_group"} }

// Permission is one permission codename (table auth_permission).
type Permission struct {
	orm.Model
	AppLabel string `foundry:"CharField,max_length=100,column=app_label"`
	Codename string `foundry:"CharField,max_length=100,column=codename"`
	Name     string `foundry:"CharField,max_length=255,column=name"`
}

// Meta sets the Django-compatible table name.
func (Permission) Meta() orm.Meta {
	return orm.Meta{TableName: "auth_permission", Ordering: []string{"id"}}
}

func init() {
	_ = orm.TryRegister[User]()
	_ = orm.TryRegister[Group]()
	_ = orm.TryRegister[Permission]()
}

// SetPassword stores a hashed password.
func (u *User) SetPassword(password string) error {
	encoded, err := HashPassword(password)
	if err != nil {
		return err
	}
	u.Password = encoded
	return nil
}

// CheckPassword verifies a plain password against the stored hash.
func (u *User) CheckPassword(password string) bool {
	return CheckPassword(u.Password, password)
}

// SetUnusablePassword marks the account as unable to authenticate with a
// password, mirroring Django's set_unusable_password.
func (u *User) SetUnusablePassword() {
	u.Password = "!"
}

// HasUsablePassword reports whether the user has a usable password hash.
func (u *User) HasUsablePassword() bool {
	return IsPasswordHash(u.Password)
}

// UpdateLastLogin stores the current UTC time and persists the user.
func (u *User) UpdateLastLogin(ctx context.Context) error {
	if u == nil || u.ID == 0 {
		return errors.New("auth: UpdateLastLogin needs a saved user")
	}
	now := time.Now().UTC()
	u.LastLogin = &now
	return saveUserRecord(ctx, u)
}

// HasPerm reports whether the user has the permission, either directly,
// through a group, or because they are a superuser. It is named by codename,
// "publish_post", or as in Django by app and codename, "blog.publish_post".
func (u *User) HasPerm(ctx context.Context, codename string) (bool, error) {
	// As in Django, a deactivated account holds no permissions.
	if !u.IsActive {
		return false, nil
	}
	if u.IsSuperuser {
		return true, nil
	}
	direct, err := u.UserPermissions.All(ctx)
	if err != nil {
		return false, err
	}
	for _, permission := range direct {
		if permission.named(codename) {
			return true, nil
		}
	}
	groups, err := u.Groups.All(ctx)
	if err != nil {
		return false, err
	}
	for i := range groups {
		permissions, err := groups[i].Permissions.All(ctx)
		if err != nil {
			return false, err
		}
		for _, permission := range permissions {
			if permission.named(codename) {
				return true, nil
			}
		}
	}
	return false, nil
}

// named reports whether name refers to the permission.
func (p Permission) named(name string) bool {
	if app, codename, ok := strings.Cut(name, "."); ok {
		return p.AppLabel == app && p.Codename == codename
	}
	return p.Codename == name
}

// CreateUser creates an active user with a hashed password.
func CreateUser(ctx context.Context, username, email, password string) (*User, error) {
	return Users.CreateUser(ctx, username, email, password)
}

// CreateUserValidated is CreateUser after running the password validators.
func CreateUserValidated(ctx context.Context, username, email, password string) (*User, error) {
	return Users.CreateUserValidated(ctx, username, email, password)
}

// CreateSuperuser creates a user with staff and superuser flags.
func CreateSuperuser(ctx context.Context, username, email, password string) (*User, error) {
	return Users.CreateSuperuser(ctx, username, email, password)
}

// Authenticate checks credentials and updates LastLogin.
func Authenticate(ctx context.Context, username, password string) (*User, error) {
	user, _, err := AuthenticateCredentials(ctx, Credentials{Username: username, Password: password})
	return user, err
}

// authenticateModel is the database backend implementation.
func authenticateModel(ctx context.Context, username, password string) (*User, error) {
	user, err := findUserByUsername(ctx, username)
	if err != nil {
		return nil, err
	}
	if user == nil {
		return nil, nil
	}
	if !user.IsActive || !user.CheckPassword(password) {
		return nil, nil
	}
	if err := user.UpdateLastLogin(ctx); err != nil {
		return nil, err
	}
	return user, nil
}

// PermissionCodename builds a Django-style codename such as add_post.
func PermissionCodename(action, model string) string {
	return action + "_" + model
}

// UserIDString formats a user id for the session.
func UserIDString(id int64) string { return strconv.FormatInt(id, 10) }
