package auth

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/rroblf01/foundry/errs"
	"github.com/rroblf01/foundry/orm"
)

// EmailBackendName is the registry name of the email authentication backend.
const EmailBackendName = "foundry.auth.EmailBackend"

// EmailBackend authenticates using the user's email address in the username
// credential field.
type EmailBackend struct{}

// BackendName implements NamedBackend.
func (EmailBackend) BackendName() string { return EmailBackendName }

// Authenticate implements Backend.
func (EmailBackend) Authenticate(ctx context.Context, credentials Credentials) (*User, error) {
	email := strings.TrimSpace(credentials.Username)
	if email == "" {
		return nil, nil
	}
	user, err := ormObjectsUserByEmail(ctx, email)
	if err != nil || user == nil {
		return nil, err
	}
	if !user.IsActive || !user.CheckPassword(credentials.Password) {
		return nil, nil
	}
	now := time.Now().UTC()
	user.LastLogin = &now
	if err := orm.Save(ctx, user); err != nil {
		return nil, err
	}
	return user, nil
}

// GetUser implements UserLoader.
func (EmailBackend) GetUser(ctx context.Context, id int64) (*User, error) {
	return findActiveUser(ctx, id)
}

func init() {
	RegisterBackend(EmailBackendName, func() Backend { return EmailBackend{} })
}

func ormObjectsUserByEmail(ctx context.Context, email string) (*User, error) {
	user, err := orm.Objects[User]().Filter("Email__iexact", email).First(ctx)
	if err != nil {
		if errors.Is(err, errs.ErrDoesNotExist) {
			return nil, nil
		}
		return nil, err
	}
	return user, nil
}
