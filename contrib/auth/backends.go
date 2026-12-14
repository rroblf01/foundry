package auth

import (
	"context"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"sync"

	"github.com/rroblf01/foundry/v3/conf"
)

// SessionBackendKey stores the backend that authenticated the session.
const SessionBackendKey = "_auth_user_backend"

// ModelBackendName is the registry name of the default database backend.
const ModelBackendName = "foundry.auth.ModelBackend"

// Credentials carries the values offered to authentication backends.
type Credentials struct {
	Username string
	Password string
	// Request is available to backends that inspect headers, tokens or
	// remote addresses. It may be nil for programmatic authentication.
	Request *http.Request
}

// Backend authenticates credentials. Returning (nil, nil) lets the next
// backend run; an error stops the chain.
type Backend interface {
	Authenticate(ctx context.Context, credentials Credentials) (*User, error)
}

// UserLoader is implemented by backends that can restore a user from a
// session id. When absent, Foundry falls back to the database user table.
type UserLoader interface {
	GetUser(ctx context.Context, id int64) (*User, error)
}

// NamedBackend lets a backend report the name used in sessions. Without it the
// registration name is used.
type NamedBackend interface {
	BackendName() string
}

// ModelBackend authenticates against the foundry User table.
type ModelBackend struct{}

// BackendName implements NamedBackend.
func (ModelBackend) BackendName() string { return ModelBackendName }

// Authenticate implements Backend.
func (ModelBackend) Authenticate(ctx context.Context, credentials Credentials) (*User, error) {
	return authenticateModel(ctx, credentials.Username, credentials.Password)
}

// GetUser implements UserLoader.
func (ModelBackend) GetUser(ctx context.Context, id int64) (*User, error) {
	return findActiveUser(ctx, id)
}

var (
	backendsMu        sync.RWMutex
	backendRegistry   = map[string]func() Backend{}
	backendOverride   []string
	backendOverridden bool
)

func init() {
	backendRegistry[ModelBackendName] = func() Backend { return ModelBackend{} }
}

// RegisterBackend adds or replaces a named authentication backend factory.
func RegisterBackend(name string, factory func() Backend) {
	name = strings.TrimSpace(name)
	if name == "" || factory == nil {
		return
	}
	backendsMu.Lock()
	backendRegistry[name] = factory
	backendsMu.Unlock()
}

// UnregisterBackend removes a backend registration.
func UnregisterBackend(name string) {
	backendsMu.Lock()
	delete(backendRegistry, name)
	backendsMu.Unlock()
}

// BackendByName instantiates a registered backend.
func BackendByName(name string) (Backend, bool) {
	backendsMu.RLock()
	factory, ok := backendRegistry[name]
	backendsMu.RUnlock()
	if !ok || factory == nil {
		return nil, false
	}
	return factory(), true
}

// BackendName returns the name a backend uses in sessions.
func BackendName(backend Backend) string {
	if named, ok := backend.(NamedBackend); ok && named.BackendName() != "" {
		return named.BackendName()
	}
	value := reflect.TypeOf(backend)
	if value == nil {
		return ""
	}
	return value.String()
}

// BackendNames returns the configured backend names, defaulting to
// ModelBackend.
func BackendNames() []string {
	backendsMu.RLock()
	if backendOverridden {
		out := append([]string(nil), backendOverride...)
		backendsMu.RUnlock()
		return out
	}
	backendsMu.RUnlock()
	if settings, ok := conf.Lookup(); ok && len(settings.AuthenticationBackends) > 0 {
		return append([]string(nil), settings.AuthenticationBackends...)
	}
	return []string{ModelBackendName}
}

// SetBackends overrides the configured backend chain and returns a function
// that restores the previous configuration. It is meant for tests and for
// embedding Foundry without conf configuration.
func SetBackends(names ...string) func() {
	backendsMu.Lock()
	previous := append([]string(nil), backendOverride...)
	previousSet := backendOverridden
	backendOverride = append([]string(nil), names...)
	backendOverridden = true
	backendsMu.Unlock()
	return func() {
		backendsMu.Lock()
		backendOverride = previous
		backendOverridden = previousSet
		backendsMu.Unlock()
	}
}

// DefaultBackendName returns the first configured backend or ModelBackend.
func DefaultBackendName() string {
	names := BackendNames()
	if len(names) > 0 && strings.TrimSpace(names[0]) != "" {
		return names[0]
	}
	return ModelBackendName
}

// AuthenticateCredentials runs the configured backend chain. It returns the
// first user and the name of the backend that accepted it.
func AuthenticateCredentials(ctx context.Context, credentials Credentials) (*User, string, error) {
	names := BackendNames()
	if len(names) == 0 {
		names = []string{ModelBackendName}
	}
	for _, name := range names {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		backend, ok := BackendByName(name)
		if !ok {
			return nil, "", fmt.Errorf("auth: unknown authentication backend %q", name)
		}
		user, err := backend.Authenticate(ctx, credentials)
		if err != nil {
			return nil, "", err
		}
		if user != nil {
			return user, name, nil
		}
	}
	return nil, "", nil
}

// LoadUser restores the user for a stored backend name and id.
func LoadUser(ctx context.Context, backendName string, id int64) (*User, error) {
	backendName = strings.TrimSpace(backendName)
	if backendName != "" {
		backend, ok := BackendByName(backendName)
		if !ok {
			return nil, nil
		}
		if loader, ok := backend.(UserLoader); ok {
			return loader.GetUser(ctx, id)
		}
	}
	return findActiveUser(ctx, id)
}

func findActiveUser(ctx context.Context, id int64) (*User, error) {
	user, err := findUserByID(ctx, id)
	if err != nil || user == nil {
		return nil, err
	}
	if !user.IsActive {
		return nil, nil
	}
	return user, nil
}
