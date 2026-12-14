// Package cache implements Django-style caching with versioned keys,
// per-entry expiration and in-memory storage.
package cache

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/rroblf01/foundry/v3/conf"
	"github.com/rroblf01/foundry/v3/orm"
)

// Cache is the common cache interface.
type Cache interface {
	Get(ctx context.Context, key string) (any, bool)
	Set(ctx context.Context, key string, value any, timeout time.Duration) error
	Add(ctx context.Context, key string, value any, timeout time.Duration) (bool, error)
	Delete(ctx context.Context, key string) error
	GetMany(ctx context.Context, keys []string) (map[string]any, error)
	SetMany(ctx context.Context, values map[string]any, timeout time.Duration) error
	DeleteMany(ctx context.Context, keys []string) error
	Has(ctx context.Context, key string) bool
	Touch(ctx context.Context, key string, timeout time.Duration) bool
	Incr(ctx context.Context, key string, delta int64) (int64, error)
	Decr(ctx context.Context, key string, delta int64) (int64, error)
	Clear(ctx context.Context) error
}

// ErrCacheMiss is returned by helpers that require an existing key.
var ErrCacheMiss = errors.New("cache: key not found")

// ErrNotInteger is returned by Incr/Decr for non-integer values.
var ErrNotInteger = errors.New("cache: cached value is not an integer")

// Default returns an in-memory cache. Tests and projects may replace it with
// SetDefault.
var Default Cache = NewLocMemCache("")

// SetDefault installs the process-wide cache.
func SetDefault(c Cache) { Default = c }

// Get reads key from the default cache.
func Get(key string) (any, bool) { return Default.Get(context.Background(), key) }

// Set writes key to the default cache.
func Set(key string, value any, timeout time.Duration) error {
	return Default.Set(context.Background(), key, value, timeout)
}

// Add writes key to the default cache only when it is absent.
func Add(key string, value any, timeout time.Duration) (bool, error) {
	return Default.Add(context.Background(), key, value, timeout)
}

// Delete removes key from the default cache.
func Delete(key string) error { return Default.Delete(context.Background(), key) }

// Has reports whether key exists in the default cache.
func Has(key string) bool { return Default.Has(context.Background(), key) }

// Incr increments an integer key in the default cache.
func Incr(key string, delta int64) (int64, error) {
	return Default.Incr(context.Background(), key, delta)
}

// Decr decrements an integer key in the default cache.
func Decr(key string, delta int64) (int64, error) {
	return Default.Decr(context.Background(), key, delta)
}

// GetOrSet returns the cached value or computes and stores it.
func GetOrSet(ctx context.Context, c Cache, key string, timeout time.Duration, compute func() (any, error)) (any, error) {
	if value, ok := c.Get(ctx, key); ok {
		return value, nil
	}
	value, err := compute()
	if err != nil {
		return nil, err
	}
	if err := c.Set(ctx, key, value, timeout); err != nil {
		return nil, err
	}
	return value, nil
}

// FromSettings builds the cache described by the active Settings.
func FromSettings() (Cache, error) {
	settings, ok := conf.Lookup()
	if !ok {
		return NewLocMemCache(""), nil
	}
	return BackendFromSettings(settings)
}

// BackendFromSettings builds a cache from explicit settings.
func BackendFromSettings(settings *conf.Settings) (Cache, error) {
	if settings == nil {
		return NewLocMemCache(""), nil
	}
	backend := strings.ToLower(strings.TrimSpace(settings.CacheBackend))
	switch backend {
	case "", "locmem":
		c := NewLocMemCache(settings.CachePrefix)
		if settings.CacheVersion > 0 {
			c.Version = settings.CacheVersion
		}
		if settings.CacheTimeout > 0 {
			c.DefaultTimeout = settings.CacheTimeout
		}
		if settings.CacheMaxEntries > 0 {
			c.MaxEntries = settings.CacheMaxEntries
		}
		return c, nil
	case "file":
		c := NewFileBasedCache(settings.CacheLocation)
		c.Prefix = settings.CachePrefix
		if settings.CacheVersion > 0 {
			c.Version = settings.CacheVersion
		}
		if settings.CacheTimeout > 0 {
			c.DefaultTimeout = settings.CacheTimeout
		}
		return c, nil
	case "memcached":
		if len(settings.CacheServers) == 0 {
			return nil, fmt.Errorf("cache: memcached requires CacheServers")
		}
		c := NewMemcachedCache(settings.CacheServers...)
		c.Prefix = settings.CachePrefix
		if settings.CacheVersion > 0 {
			c.Version = settings.CacheVersion
		}
		if settings.CacheTimeout > 0 {
			c.DefaultTimeout = settings.CacheTimeout
		}
		return c, nil
	case "redis":
		if len(settings.CacheServers) == 0 {
			return nil, fmt.Errorf("cache: redis requires CacheServers")
		}
		c := NewRedisCache(settings.CacheServers...)
		c.Prefix = settings.CachePrefix
		if settings.CacheVersion > 0 {
			c.Version = settings.CacheVersion
		}
		if settings.CacheTimeout > 0 {
			c.DefaultTimeout = settings.CacheTimeout
		}
		return c, nil
	case "database":
		connection, err := orm.Connection(context.Background(), "default")
		if err != nil {
			return nil, err
		}
		c, err := NewDatabaseCache(context.Background(), connection, settings.CacheTable)
		if err != nil {
			return nil, err
		}
		c.Prefix = settings.CachePrefix
		if settings.CacheVersion > 0 {
			c.Version = settings.CacheVersion
		}
		if settings.CacheTimeout > 0 {
			c.DefaultTimeout = settings.CacheTimeout
		}
		return c, nil
	default:
		return nil, fmt.Errorf("cache: unknown backend %q", settings.CacheBackend)
	}
}
