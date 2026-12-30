// Package cache implements Django-style caching with versioned keys,
// per-entry expiration and in-memory storage.
package cache

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"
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

var errComputeAborted = errors.New("cache: compute function did not return")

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

// WindowCounter is an optional atomic fixed-window counter implemented by
// backends such as Redis. Implementations increment key and apply ttl when the
// key is new in one operation.
type WindowCounter interface {
	IncrementWindow(ctx context.Context, key string, delta int64, ttl time.Duration) (int64, error)
}

// IncrementWindow increments a fixed-window counter. Backends implementing
// WindowCounter use one atomic operation; others use Incr plus Touch on the
// first increment. It avoids storing a zero value with a generic serializer
// before incrementing, which would break native integer counters.
func IncrementWindow(ctx context.Context, c Cache, key string, delta int64, ttl time.Duration) (int64, error) {
	if c == nil {
		return 0, errors.New("cache: nil cache")
	}
	if counter, ok := c.(WindowCounter); ok {
		return counter.IncrementWindow(ctx, key, delta, ttl)
	}
	value, err := c.Incr(ctx, key, delta)
	if err != nil {
		return 0, err
	}
	if value == delta && ttl > 0 {
		_ = c.Touch(ctx, key, ttl)
	}
	return value, nil
}

type getOrSetFlight struct {
	done  chan struct{}
	value any
	err   error
}

type getOrSetKey struct {
	cache uintptr
	key   string
}

var getOrSetFlights = struct {
	mu      sync.Mutex
	entries map[getOrSetKey]*getOrSetFlight
}{entries: make(map[getOrSetKey]*getOrSetFlight)}

// GetOrSet returns the cached value or computes and stores it. Concurrent
// misses for the same cache and key share one computation. TieredCache also
// coordinates across instances with a Redis lock when configured.
func GetOrSet(ctx context.Context, c Cache, key string, timeout time.Duration, compute func() (any, error)) (any, error) {
	if c == nil {
		return nil, errors.New("cache: nil cache")
	}
	if compute == nil {
		return nil, errors.New("cache: nil compute function")
	}
	if distributed, ok := c.(interface {
		distributedGetOrSet(context.Context, string, time.Duration, func() (any, error)) (any, error)
	}); ok {
		return distributed.distributedGetOrSet(ctx, key, timeout, compute)
	}
	return getOrSetLocal(ctx, c, key, timeout, compute)
}

func getOrSetLocal(ctx context.Context, c Cache, key string, timeout time.Duration, compute func() (any, error)) (any, error) {
	return getOrSetLocalWithLoad(ctx, c, key, func() (any, error) {
		value, err := compute()
		if err != nil {
			return nil, err
		}
		if err := c.Set(ctx, key, value, timeout); err != nil {
			return nil, err
		}
		return value, nil
	})
}

func getOrSetLocalWithLoad(ctx context.Context, c Cache, key string, load func() (any, error)) (any, error) {
	if c == nil {
		return nil, errors.New("cache: nil cache")
	}
	if load == nil {
		return nil, errors.New("cache: nil compute function")
	}
	if value, ok := c.Get(ctx, key); ok {
		return value, nil
	}
	var flightKey getOrSetKey
	if rv := reflect.ValueOf(c); rv.Kind() == reflect.Pointer || rv.Kind() == reflect.Map || rv.Kind() == reflect.Slice || rv.Kind() == reflect.Func || rv.Kind() == reflect.Chan {
		flightKey = getOrSetKey{cache: rv.Pointer(), key: key}
	} else {
		return load()
	}
	getOrSetFlights.mu.Lock()
	if existing, ok := getOrSetFlights.entries[flightKey]; ok {
		getOrSetFlights.mu.Unlock()
		select {
		case <-existing.done:
			return existing.value, existing.err
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	flight := &getOrSetFlight{done: make(chan struct{})}
	getOrSetFlights.entries[flightKey] = flight
	getOrSetFlights.mu.Unlock()
	defer func() {
		getOrSetFlights.mu.Lock()
		if getOrSetFlights.entries[flightKey] == flight {
			delete(getOrSetFlights.entries, flightKey)
		}
		getOrSetFlights.mu.Unlock()
		close(flight.done)
	}()
	if value, ok := c.Get(ctx, key); ok {
		flight.value = value
		return value, nil
	}
	// Waiters must not mistake a panicking compute for a cached nil.
	flight.err = errComputeAborted
	value, err := load()
	flight.value, flight.err = value, err
	return value, err
}

// GetOrSetDistributed calls GetOrSet and uses TieredCache's distributed lock
// coordination when available.
func GetOrSetDistributed(ctx context.Context, c Cache, key string, timeout time.Duration, compute func() (any, error)) (any, error) {
	if tiered, ok := c.(*TieredCache); ok {
		return tiered.distributedGetOrSet(ctx, key, timeout, compute)
	}
	return GetOrSet(ctx, c, key, timeout, compute)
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
		c.Username = settings.CacheUsername
		c.Password = settings.CachePassword
		c.DB = settings.CacheDB
		if settings.CacheTLS {
			c.TLSConfig = &tls.Config{MinVersion: tls.VersionTLS12}
		}
		c.PoolSize = settings.CachePoolSize
		c.DialTimeout = settings.CacheDialTimeout
		c.ReadTimeout = settings.CacheReadTimeout
		c.WriteTimeout = settings.CacheWriteTimeout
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
