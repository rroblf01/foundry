package sessions

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/rroblf01/foundry/v3/cache"
)

// CacheStore keeps session data in a Foundry cache backend. It is the
// cache-only counterpart of DBStore: when the cache evicts an entry the session
// is gone, so pair it with a persistent backend when sessions must survive
// eviction.
type CacheStore struct {
	Cache  cache.Cache
	Prefix string
	MaxAge time.Duration
}

// NewCacheStore returns a session store backed by backend.
func NewCacheStore(backend cache.Cache) *CacheStore {
	return &CacheStore{Cache: backend, Prefix: "session", MaxAge: 30 * 24 * time.Hour}
}

// Load implements Store.
func (s *CacheStore) Load(ctx context.Context, key string) (map[string]any, bool, error) {
	if s.Cache == nil {
		return nil, false, fmt.Errorf("sessions: cache backend is required")
	}
	sessionKey := s.sessionKey(ctx, key)
	value, ok := s.Cache.Get(ctx, sessionKey)
	if !ok {
		return nil, false, nil
	}
	encoded, ok := value.(string)
	if !ok {
		_ = s.Cache.Delete(ctx, sessionKey)
		return nil, false, nil
	}
	var values map[string]any
	if err := json.Unmarshal([]byte(encoded), &values); err != nil {
		_ = s.Cache.Delete(ctx, sessionKey)
		return nil, false, nil
	}
	if values == nil {
		values = map[string]any{}
	}
	return values, true, nil
}

// Save implements Store.
func (s *CacheStore) Save(ctx context.Context, key string, values map[string]any) error {
	if s.Cache == nil {
		return fmt.Errorf("sessions: cache backend is required")
	}
	encoded, err := json.Marshal(values)
	if err != nil {
		return err
	}
	return s.Cache.Set(ctx, s.sessionKey(ctx, key), string(encoded), s.timeout())
}

// Delete implements Store.
func (s *CacheStore) Delete(ctx context.Context, key string) error {
	if s.Cache == nil {
		return fmt.Errorf("sessions: cache backend is required")
	}
	return s.Cache.Delete(ctx, s.sessionKey(ctx, key))
}

// InvalidateAll makes every existing cache-only session unreachable. Existing
// entries expire on their own; a generation counter avoids scanning the
// backend.
func (s *CacheStore) InvalidateAll(ctx context.Context) error {
	if s.Cache == nil {
		return fmt.Errorf("sessions: cache backend is required")
	}
	if _, err := s.Cache.Incr(ctx, s.generationKey(), 1); err != nil {
		return err
	}
	if !s.Cache.Touch(ctx, s.generationKey(), -1) {
		return fmt.Errorf("sessions: could not persist cache generation key")
	}
	return nil
}

func (s *CacheStore) timeout() time.Duration {
	if s.MaxAge > 0 {
		return s.MaxAge
	}
	return 30 * 24 * time.Hour
}

func (s *CacheStore) generationKey() string {
	return s.prefix() + ":generation"
}

func (s *CacheStore) prefix() string {
	prefix := strings.TrimSpace(s.Prefix)
	if prefix == "" {
		prefix = "session"
	}
	return prefix
}

func (s *CacheStore) sessionKey(ctx context.Context, key string) string {
	generation := int64(0)
	if value, ok := s.Cache.Get(ctx, s.generationKey()); ok {
		if number, ok := value.(int64); ok {
			generation = number
		}
	}
	return s.prefix() + ":" + fmt.Sprint(generation) + ":" + key
}
