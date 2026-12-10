package sessions

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/rroblf01/foundry/cache"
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
	value, ok := s.Cache.Get(ctx, s.sessionKey(key))
	if !ok {
		return nil, false, nil
	}
	encoded, ok := value.(string)
	if !ok {
		_ = s.Cache.Delete(ctx, s.sessionKey(key))
		return nil, false, nil
	}
	var values map[string]any
	if err := json.Unmarshal([]byte(encoded), &values); err != nil {
		_ = s.Cache.Delete(ctx, s.sessionKey(key))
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
	return s.Cache.Set(ctx, s.sessionKey(key), string(encoded), s.timeout())
}

// Delete implements Store.
func (s *CacheStore) Delete(ctx context.Context, key string) error {
	if s.Cache == nil {
		return fmt.Errorf("sessions: cache backend is required")
	}
	return s.Cache.Delete(ctx, s.sessionKey(key))
}

func (s *CacheStore) timeout() time.Duration {
	if s.MaxAge > 0 {
		return s.MaxAge
	}
	return 30 * 24 * time.Hour
}

func (s *CacheStore) sessionKey(key string) string {
	prefix := strings.TrimSpace(s.Prefix)
	if prefix == "" {
		prefix = "session"
	}
	return prefix + ":" + key
}
