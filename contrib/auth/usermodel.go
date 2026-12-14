package auth

import (
	"context"
	"errors"
	"sync"

	"github.com/rroblf01/foundry/v3/errs"
	"github.com/rroblf01/foundry/v3/orm"
)

// UserModelAdapter lets auth use a project-defined user model instead of the
// built-in auth_user table. Adapters map their model to and from the canonical
// User fields used by sessions, permissions and password hashing.
//
// Find methods return (nil, nil) when the row does not exist. Create receives a
// User with Username, Email, Password and IsActive populated and must return
// the persisted representation, including ID and DateJoined. Save updates the
// core fields of an existing row.
type UserModelAdapter interface {
	Name() string
	FindByID(ctx context.Context, id int64) (*User, error)
	FindByUsername(ctx context.Context, username string) (*User, error)
	FindByEmail(ctx context.Context, email string) (*User, error)
	Create(ctx context.Context, user *User) (*User, error)
	Save(ctx context.Context, user *User) error
}

var (
	userModelMu      sync.RWMutex
	userModelAdapter UserModelAdapter
)

// RegisterUserModel installs a custom user model adapter and returns a
// function that restores the previous adapter. Registering nil restores the
// built-in User model.
func RegisterUserModel(adapter UserModelAdapter) func() {
	userModelMu.Lock()
	previous := userModelAdapter
	userModelAdapter = adapter
	userModelMu.Unlock()
	return func() {
		userModelMu.Lock()
		userModelAdapter = previous
		userModelMu.Unlock()
	}
}

// CurrentUserModel returns the active custom adapter, or nil for the built-in
// User model.
func CurrentUserModel() UserModelAdapter {
	userModelMu.RLock()
	defer userModelMu.RUnlock()
	return userModelAdapter
}

func findUserByID(ctx context.Context, id int64) (*User, error) {
	if adapter := CurrentUserModel(); adapter != nil {
		return adapter.FindByID(ctx, id)
	}
	user, err := orm.Objects[User]().Filter("ID", id).First(ctx)
	if err != nil {
		if errors.Is(err, errs.ErrDoesNotExist) {
			return nil, nil
		}
		return nil, err
	}
	return user, nil
}

func findUserByUsername(ctx context.Context, username string) (*User, error) {
	if adapter := CurrentUserModel(); adapter != nil {
		return adapter.FindByUsername(ctx, username)
	}
	user, err := orm.Objects[User]().Filter("Username", username).First(ctx)
	if err != nil {
		if errors.Is(err, errs.ErrDoesNotExist) {
			return nil, nil
		}
		return nil, err
	}
	return user, nil
}

func findUserByEmailAddress(ctx context.Context, email string) (*User, error) {
	if adapter := CurrentUserModel(); adapter != nil {
		return adapter.FindByEmail(ctx, email)
	}
	user, err := orm.Objects[User]().Filter("Email__iexact", email).First(ctx)
	if err != nil {
		if errors.Is(err, errs.ErrDoesNotExist) {
			return nil, nil
		}
		return nil, err
	}
	return user, nil
}

func createUserRecord(ctx context.Context, user *User) error {
	if adapter := CurrentUserModel(); adapter != nil {
		created, err := adapter.Create(ctx, user)
		if err != nil {
			return err
		}
		if created != nil {
			*user = *created
		}
		return nil
	}
	return orm.Create(ctx, user)
}

func saveUserRecord(ctx context.Context, user *User) error {
	if adapter := CurrentUserModel(); adapter != nil {
		return adapter.Save(ctx, user)
	}
	return orm.Save(ctx, user)
}
