package auth

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/rroblf01/foundry/v3/cache"
	"github.com/rroblf01/foundry/v3/sessions"
)

// SessionVersionKey stores the user's session version in authenticated
// sessions when SessionVersioning is configured.
const SessionVersionKey = "_auth_session_version"

// SessionVersionStore persists per-user session versions. Incrementing the
// version invalidates every existing session for that user on all replicas
// sharing the backend, including stateless signed-cookie sessions.
type SessionVersionStore interface {
	SessionVersion(ctx context.Context, userID int64) (int64, error)
	IncrementSessionVersion(ctx context.Context, userID int64) (int64, error)
}

// CacheSessionVersionStore stores session versions in a Foundry cache. Use a
// shared Redis/Memcached/database cache for multi-instance deployments.
type CacheSessionVersionStore struct {
	Cache  cache.Cache
	Prefix string
}

// NewCacheSessionVersionStore returns a cache-backed version store.
func NewCacheSessionVersionStore(backend cache.Cache) *CacheSessionVersionStore {
	return &CacheSessionVersionStore{Cache: backend}
}

func (s *CacheSessionVersionStore) backend() cache.Cache {
	if s == nil {
		return nil
	}
	if tiered, ok := s.Cache.(*cache.TieredCache); ok && tiered.L2 != nil {
		// Read and increment the authoritative shared layer so other replicas
		// never observe a stale local version.
		return tiered.L2
	}
	return s.Cache
}

func (s *CacheSessionVersionStore) key(userID int64) string {
	prefix := "foundry:auth:session-version"
	if s != nil && strings.TrimSpace(s.Prefix) != "" {
		prefix = strings.TrimSpace(s.Prefix)
	}
	return prefix + ":" + strconv.FormatInt(userID, 10)
}

// SessionVersion implements SessionVersionStore.
func (s *CacheSessionVersionStore) SessionVersion(ctx context.Context, userID int64) (int64, error) {
	backend := s.backend()
	if backend == nil {
		return 0, errors.New("auth: session version store needs a cache")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	value, ok := backend.Get(ctx, s.key(userID))
	if !ok {
		return 0, nil
	}
	switch typed := value.(type) {
	case int64:
		return typed, nil
	case int:
		return int64(typed), nil
	case float64:
		return int64(typed), nil
	case string:
		parsed, err := strconv.ParseInt(strings.TrimSpace(typed), 10, 64)
		if err != nil {
			return 0, fmt.Errorf("auth: invalid cached session version %q", typed)
		}
		return parsed, nil
	}
	return 0, fmt.Errorf("auth: invalid cached session version type %T", value)
}

// IncrementSessionVersion implements SessionVersionStore.
func (s *CacheSessionVersionStore) IncrementSessionVersion(ctx context.Context, userID int64) (int64, error) {
	backend := s.backend()
	if backend == nil {
		return 0, errors.New("auth: session version store needs a cache")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	return cache.IncrementWindow(ctx, backend, s.key(userID), 1, 0)
}

// SessionVersioning optionally enables global per-user session revocation.
// Nil disables the version check and preserves existing behavior.
var SessionVersioning SessionVersionStore

// SetSessionVersioning installs a version store and returns a function that
// restores the previous store. It is useful in tests and application setup.
func SetSessionVersioning(store SessionVersionStore) func() {
	previous := SessionVersioning
	SessionVersioning = store
	return func() { SessionVersioning = previous }
}

// RevokeUserSessions increments the user's session version when versioning is
// configured and asks the configured SessionStore to delete stored sessions.
func RevokeUserSessions(ctx context.Context, userID int64) error {
	if userID <= 0 {
		return errors.New("auth: RevokeUserSessions needs a user id")
	}
	return invalidateUserSessions(ctx, userID)
}

// RevokeSession removes one stored server-side session by its session ID.
func RevokeSession(ctx context.Context, store sessions.Store, sessionID string) error {
	if store == nil {
		return errors.New("auth: RevokeSession needs a session store")
	}
	if strings.TrimSpace(sessionID) == "" {
		return errors.New("auth: session id is empty")
	}
	return store.Delete(ctx, sessionID)
}

func sessionVersionFromValue(value any) (int64, bool) {
	switch typed := value.(type) {
	case int64:
		return typed, true
	case int:
		return int64(typed), true
	case float64:
		return int64(typed), true
	case string:
		parsed, err := strconv.ParseInt(strings.TrimSpace(typed), 10, 64)
		return parsed, err == nil
	}
	return 0, false
}

func writeSessionVersion(ctx context.Context, session *sessions.Session, userID int64) error {
	store := SessionVersioning
	if store == nil || session == nil {
		return nil
	}
	version, err := store.SessionVersion(ctx, userID)
	if err != nil {
		return err
	}
	session.Set(SessionVersionKey, version)
	return nil
}

func checkSessionVersion(ctx context.Context, session *sessions.Session, userID int64) bool {
	store := SessionVersioning
	if store == nil || session == nil {
		return true
	}
	current, err := store.SessionVersion(ctx, userID)
	if err != nil {
		return false
	}
	stored := int64(0)
	if raw, ok := session.Get(SessionVersionKey); ok && raw != nil {
		parsed, valid := sessionVersionFromValue(raw)
		if !valid {
			return false
		}
		stored = parsed
	}
	return stored == current
}
