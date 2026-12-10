// Package auth implements users, groups, permissions and authentication, the
// counterpart of django.contrib.auth.
package auth

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/rroblf01/foundry/errs"
	"github.com/rroblf01/foundry/orm"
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

// HasPerm reports whether the user has the permission codename, either
// directly, through a group, or because they are a superuser.
func (u *User) HasPerm(ctx context.Context, codename string) (bool, error) {
	if u.IsSuperuser {
		return true, nil
	}
	direct, err := u.UserPermissions.All(ctx)
	if err != nil {
		return false, err
	}
	for _, permission := range direct {
		if permission.Codename == codename {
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
			if permission.Codename == codename {
				return true, nil
			}
		}
	}
	return false, nil
}

// CreateUser creates an active user with a hashed password.
func CreateUser(ctx context.Context, username, email, password string) (*User, error) {
	if username == "" {
		return nil, errors.New("auth: username is required")
	}
	exists, err := orm.Objects[User]().Filter("Username", username).Exists(ctx)
	if err != nil {
		return nil, err
	}
	if exists {
		return nil, errors.New("auth: username already exists")
	}
	user := &User{Username: username, Email: email, IsActive: true}
	if err := user.SetPassword(password); err != nil {
		return nil, err
	}
	if err := orm.Save(ctx, user); err != nil {
		return nil, err
	}
	return user, nil
}

// CreateUserValidated is CreateUser after running the password validators.
func CreateUserValidated(ctx context.Context, username, email, password string) (*User, error) {
	candidate := &User{Username: username, Email: email}
	if err := ValidatePassword(password, candidate); err != nil {
		return nil, err
	}
	return CreateUser(ctx, username, email, password)
}

// CreateSuperuser creates a user with staff and superuser flags.
func CreateSuperuser(ctx context.Context, username, email, password string) (*User, error) {
	user, err := CreateUser(ctx, username, email, password)
	if err != nil {
		return nil, err
	}
	user.IsStaff = true
	user.IsSuperuser = true
	if err := orm.Save(ctx, user); err != nil {
		return nil, err
	}
	return user, nil
}

// Authenticate checks credentials and updates LastLogin.
func Authenticate(ctx context.Context, username, password string) (*User, error) {
	user, _, err := AuthenticateCredentials(ctx, Credentials{Username: username, Password: password})
	return user, err
}

// authenticateModel is the database backend implementation.
func authenticateModel(ctx context.Context, username, password string) (*User, error) {
	user, err := orm.Objects[User]().Filter("Username", username).First(ctx)
	if err != nil {
		if errors.Is(err, errs.ErrDoesNotExist) {
			return nil, nil
		}
		return nil, err
	}
	if !user.IsActive || !user.CheckPassword(password) {
		return nil, nil
	}
	now := time.Now().UTC()
	user.LastLogin = &now
	if err := orm.Save(ctx, user); err != nil {
		return nil, err
	}
	return user, nil
}

func ormUserByID(ctx context.Context, id int64) (*User, error) {
	user, err := orm.Objects[User]().Filter("ID", id).First(ctx)
	if err != nil {
		if errors.Is(err, errs.ErrDoesNotExist) {
			return nil, nil
		}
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
