package auth

import "context"

// externalBackend restores the sessions of logins that check identity outside
// the password chain (social and SAML).
type externalBackend struct{}

// Authenticate implements Backend. There are no credentials to check here.
func (externalBackend) Authenticate(context.Context, Credentials) (*User, error) { return nil, nil }

// GetUser implements UserLoader.
func (externalBackend) GetUser(ctx context.Context, id int64) (*User, error) {
	return findActiveUser(ctx, id)
}

func init() {
	RegisterBackend("auth.social", func() Backend { return externalBackend{} })
	RegisterBackend("auth.saml", func() Backend { return externalBackend{} })
}
