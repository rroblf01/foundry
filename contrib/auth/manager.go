package auth

import (
	"context"
	"errors"
	"strings"

	"github.com/rroblf01/foundry/orm"
)

// UserManager provides Django-style user creation helpers.
type UserManager struct{}

// Users is the default user manager.
var Users UserManager

// NormalizeUsername trims surrounding whitespace from a username.
func NormalizeUsername(username string) string { return strings.TrimSpace(username) }

// NormalizeEmail trims and lowercases an email address.
func NormalizeEmail(email string) string { return strings.ToLower(strings.TrimSpace(email)) }

// CreateUser creates an active user with normalized username/email and a hashed
// password.
func (UserManager) CreateUser(ctx context.Context, username, email, password string) (*User, error) {
	username = NormalizeUsername(username)
	email = NormalizeEmail(email)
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

// CreateUserValidated creates a user after running the password validators.
func (m UserManager) CreateUserValidated(ctx context.Context, username, email, password string) (*User, error) {
	candidate := &User{Username: NormalizeUsername(username), Email: NormalizeEmail(email)}
	if err := ValidatePassword(password, candidate); err != nil {
		return nil, err
	}
	return m.CreateUser(ctx, username, email, password)
}

// CreateSuperuser creates a staff superuser.
func (m UserManager) CreateSuperuser(ctx context.Context, username, email, password string) (*User, error) {
	user, err := m.CreateUser(ctx, username, email, password)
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

// GetByUsername finds a user by normalized username.
func (UserManager) GetByUsername(ctx context.Context, username string) (*User, error) {
	return orm.Objects[User]().Filter("Username", NormalizeUsername(username)).First(ctx)
}

// GetByEmail finds a user by normalized email.
func (UserManager) GetByEmail(ctx context.Context, email string) (*User, error) {
	return orm.Objects[User]().Filter("Email", NormalizeEmail(email)).First(ctx)
}
