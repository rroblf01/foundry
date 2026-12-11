package auth

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/rroblf01/foundry/errs"
	"github.com/rroblf01/foundry/orm"
)

// Built-in backend names.
const (
	AllowAllUsersModelBackendName      = "foundry.auth.AllowAllUsersModelBackend"
	RemoteUserBackendName              = "foundry.auth.RemoteUserBackend"
	AllowAllUsersRemoteUserBackendName = "foundry.auth.AllowAllUsersRemoteUserBackend"
)

// RemoteUserHeader is the request header read by RemoteUserBackend. The
// X-Remote-User header is also accepted when this one is empty.
var RemoteUserHeader = "Remote-User"

// AllowAllUsersModelBackend authenticates against the User table but, unlike
// ModelBackend, also accepts inactive users.
type AllowAllUsersModelBackend struct{}

// BackendName implements NamedBackend.
func (AllowAllUsersModelBackend) BackendName() string { return AllowAllUsersModelBackendName }

// Authenticate implements Backend.
func (AllowAllUsersModelBackend) Authenticate(ctx context.Context, credentials Credentials) (*User, error) {
	user, err := orm.Objects[User]().Filter("Username", credentials.Username).First(ctx)
	if err != nil {
		if errors.Is(err, errs.ErrDoesNotExist) {
			return nil, nil
		}
		return nil, err
	}
	if !user.CheckPassword(credentials.Password) {
		return nil, nil
	}
	if err := user.UpdateLastLogin(ctx); err != nil {
		return nil, err
	}
	return user, nil
}

// GetUser implements UserLoader and does not filter inactive users.
func (AllowAllUsersModelBackend) GetUser(ctx context.Context, id int64) (*User, error) {
	return ormUserByID(ctx, id)
}

// RemoteUserBackend authenticates a user from a trusted request header. It
// creates unknown users by default when obtained from the registry.
type RemoteUserBackend struct {
	// CreateUnknownUser creates a user with an unusable password when the
	// header names a user that does not exist.
	CreateUnknownUser bool
}

// NewRemoteUserBackend returns a backend with Django's default behaviour of
// creating unknown users.
func NewRemoteUserBackend() RemoteUserBackend {
	return RemoteUserBackend{CreateUnknownUser: true}
}

// BackendName implements NamedBackend.
func (RemoteUserBackend) BackendName() string { return RemoteUserBackendName }

// Authenticate implements Backend.
func (b RemoteUserBackend) Authenticate(ctx context.Context, credentials Credentials) (*User, error) {
	return b.authenticate(ctx, credentials, false)
}

// GetUser implements UserLoader and rejects inactive users.
func (RemoteUserBackend) GetUser(ctx context.Context, id int64) (*User, error) {
	return findActiveUser(ctx, id)
}

func (b RemoteUserBackend) authenticate(ctx context.Context, credentials Credentials, allowInactive bool) (*User, error) {
	username := remoteUsername(credentials.Request)
	if username == "" {
		return nil, nil
	}
	user, err := orm.Objects[User]().Filter("Username", username).First(ctx)
	if err != nil {
		if !errors.Is(err, errs.ErrDoesNotExist) {
			return nil, err
		}
		if !b.CreateUnknownUser {
			return nil, nil
		}
		user = &User{Username: username, IsActive: true}
		user.SetUnusablePassword()
		if err := orm.Create(ctx, user); err != nil {
			return nil, err
		}
	} else if !allowInactive && !user.IsActive {
		return nil, nil
	}
	if err := user.UpdateLastLogin(ctx); err != nil {
		return nil, err
	}
	return user, nil
}

// AllowAllUsersRemoteUserBackend authenticates from a request header and
// accepts inactive users.
type AllowAllUsersRemoteUserBackend struct {
	RemoteUserBackend
}

// NewAllowAllUsersRemoteUserBackend returns a backend that creates unknown
// users and accepts inactive accounts.
func NewAllowAllUsersRemoteUserBackend() AllowAllUsersRemoteUserBackend {
	return AllowAllUsersRemoteUserBackend{RemoteUserBackend: NewRemoteUserBackend()}
}

// BackendName implements NamedBackend.
func (AllowAllUsersRemoteUserBackend) BackendName() string {
	return AllowAllUsersRemoteUserBackendName
}

// Authenticate implements Backend.
func (b AllowAllUsersRemoteUserBackend) Authenticate(ctx context.Context, credentials Credentials) (*User, error) {
	return b.authenticate(ctx, credentials, true)
}

// GetUser implements UserLoader and does not filter inactive users.
func (AllowAllUsersRemoteUserBackend) GetUser(ctx context.Context, id int64) (*User, error) {
	return ormUserByID(ctx, id)
}

func remoteUsername(request *http.Request) string {
	if request == nil {
		return ""
	}
	value := ""
	if RemoteUserHeader != "" {
		value = request.Header.Get(RemoteUserHeader)
	}
	if strings.TrimSpace(value) == "" {
		value = request.Header.Get("X-Remote-User")
	}
	return strings.TrimSpace(value)
}

func init() {
	RegisterBackend(AllowAllUsersModelBackendName, func() Backend { return AllowAllUsersModelBackend{} })
	RegisterBackend(RemoteUserBackendName, func() Backend { return NewRemoteUserBackend() })
	RegisterBackend(AllowAllUsersRemoteUserBackendName, func() Backend { return NewAllowAllUsersRemoteUserBackend() })
}
