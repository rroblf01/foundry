package cache

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"time"
)

type entry struct {
	key     string
	value   any
	expires time.Time
	size    int64
	used    uint64
}

// LocMemCache is a mutex-protected in-memory cache.
type LocMemCache struct {
	// Prefix separates deployments or applications sharing a process.
	Prefix string

	// Version is part of every key. It defaults to 1.
	Version int

	// DefaultTimeout applies when Set receives a zero timeout.
	DefaultTimeout time.Duration

	// MaxEntries limits the number of entries. Zero means unlimited.
	MaxEntries int
	// MaxBytes limits the estimated memory used by cached values. Zero means
	// unlimited.
	MaxBytes int64

	// KeyFunc overrides the default versioned key builder.
	KeyFunc func(string) string

	mu           sync.Mutex
	entries      map[string]entry
	now          func() time.Time
	hits         uint64
	misses       uint64
	evictions    uint64
	currentBytes int64
	accessSeq    uint64
}

// CacheStats is a snapshot of in-memory cache usage.
type CacheStats struct {
	Entries   int     `json:"entries"`
	Bytes     int64   `json:"bytes"`
	MaxBytes  int64   `json:"maxBytes,omitempty"`
	Evictions uint64  `json:"evictions"`
	Hits      uint64  `json:"hits"`
	Misses    uint64  `json:"misses"`
	HitRate   float64 `json:"hitRate"`
}

// NewLocMemCache returns an in-memory cache with a five minute default
// timeout and version 1.
func NewLocMemCache(prefix string) *LocMemCache {
	return &LocMemCache{
		Prefix:         prefix,
		Version:        1,
		DefaultTimeout: 5 * time.Minute,
		entries:        make(map[string]entry),
		now:            time.Now,
	}
}

// MakeKey returns the versioned storage key for key.
func (c *LocMemCache) MakeKey(key string) string {
	if c.KeyFunc != nil {
		return sanitizeKey(c.KeyFunc(key))
	}
	version := c.Version
	if version < 1 {
		version = 1
	}
	prefix := strings.TrimSpace(c.Prefix)
	var builder strings.Builder
	if prefix != "" {
		builder.WriteString(prefix)
		builder.WriteByte(':')
	}
	builder.WriteString(strconv.Itoa(version))
	builder.WriteByte(':')
	builder.WriteString(key)
	return sanitizeKey(builder.String())
}

// Get implements Cache.
func (c *LocMemCache) Get(ctx context.Context, key string) (any, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	stored, ok := c.lookup(key)
	if !ok {
		c.misses++
		return nil, false
	}
	c.hits++
	return cloneValue(stored.value), true
}

// Set implements Cache.
func (c *LocMemCache) Set(ctx context.Context, key string, value any, timeout time.Duration) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.setLocked(key, value, timeout)
	return nil
}

// Add implements Cache.
func (c *LocMemCache) Add(ctx context.Context, key string, value any, timeout time.Duration) (bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.lookup(key); ok {
		return false, nil
	}
	c.setLocked(key, value, timeout)
	return true, nil
}

// Delete implements Cache.
func (c *LocMemCache) Delete(ctx context.Context, key string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.deleteLocked(c.MakeKey(key))
	return nil
}

// GetMany implements Cache. Missing and expired keys are omitted.
func (c *LocMemCache) GetMany(ctx context.Context, keys []string) (map[string]any, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make(map[string]any, len(keys))
	for _, key := range keys {
		if stored, ok := c.lookup(key); ok {
			c.hits++
			out[key] = cloneValue(stored.value)
		} else {
			c.misses++
		}
	}
	return out, nil
}

// SetMany implements Cache.
func (c *LocMemCache) SetMany(ctx context.Context, values map[string]any, timeout time.Duration) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	for key, value := range values {
		c.setLocked(key, value, timeout)
	}
	return nil
}

// DeleteMany implements Cache.
func (c *LocMemCache) DeleteMany(ctx context.Context, keys []string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, key := range keys {
		c.deleteLocked(c.MakeKey(key))
	}
	return nil
}

// Has implements Cache.
func (c *LocMemCache) Has(ctx context.Context, key string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	_, ok := c.lookup(key)
	if ok {
		c.hits++
	} else {
		c.misses++
	}
	return ok
}

// Touch implements Cache. It updates the timeout of a live key.
func (c *LocMemCache) Touch(ctx context.Context, key string, timeout time.Duration) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	stored, ok := c.lookup(key)
	if !ok {
		c.misses++
		return false
	}
	c.hits++
	stored.expires = c.expiry(timeout)
	c.entries[c.MakeKey(key)] = stored
	return true
}

// Incr implements Cache.
func (c *LocMemCache) Incr(ctx context.Context, key string, delta int64) (int64, error) {
	return c.increment(key, delta)
}

// Decr implements Cache.
func (c *LocMemCache) Decr(ctx context.Context, key string, delta int64) (int64, error) {
	return c.increment(key, -delta)
}

func (c *LocMemCache) increment(key string, delta int64) (int64, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	stored, ok := c.lookup(key)
	if !ok {
		value := delta
		c.setLocked(key, value, 0)
		return value, nil
	}
	current, err := integerValue(stored.value)
	if err != nil {
		return 0, err
	}
	value := current + delta
	size := estimateValueSize(value)
	c.currentBytes += size - stored.size
	stored.value = value
	stored.size = size
	stored.used = c.nextAccess()
	c.entries[c.MakeKey(key)] = stored
	c.enforceLimitsLocked(c.MakeKey(key))
	return value, nil
}

// Clear implements Cache.
func (c *LocMemCache) Clear(ctx context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.entries = make(map[string]entry)
	c.currentBytes = 0
	return nil
}

func (c *LocMemCache) clearPrefix(_ context.Context, prefix string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	for storageKey, stored := range c.entries {
		if strings.HasPrefix(stored.key, prefix) {
			c.deleteLocked(storageKey)
		}
	}
	return nil
}

func (c *LocMemCache) remainingTTL(_ context.Context, key string) (time.Duration, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	stored, ok := c.lookup(key)
	switch {
	case !ok:
		return 0, true
	case stored.expires.IsZero():
		return -1, true
	}
	return max(stored.expires.Sub(c.time()), 0), true
}

// Len returns the number of stored entries, including expired ones not yet
// evicted. It is mainly useful in tests.
func (c *LocMemCache) Len() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.entries)
}

// Stats returns a snapshot of entries and cumulative hit/miss counters.
func (c *LocMemCache) Stats() CacheStats {
	c.mu.Lock()
	defer c.mu.Unlock()
	stats := CacheStats{Entries: len(c.entries), Bytes: c.currentBytes, MaxBytes: c.MaxBytes, Evictions: c.evictions, Hits: c.hits, Misses: c.misses}
	if total := c.hits + c.misses; total > 0 {
		stats.HitRate = float64(c.hits) / float64(total)
	}
	return stats
}

func (c *LocMemCache) nextAccess() uint64 {
	c.accessSeq++
	return c.accessSeq
}

func (c *LocMemCache) deleteLocked(storageKey string) {
	if stored, ok := c.entries[storageKey]; ok {
		c.currentBytes -= stored.size
		if c.currentBytes < 0 {
			c.currentBytes = 0
		}
		delete(c.entries, storageKey)
	}
}

func (c *LocMemCache) lookup(key string) (entry, bool) {
	storageKey := c.MakeKey(key)
	stored, ok := c.entries[storageKey]
	if !ok {
		return entry{}, false
	}
	if !stored.expires.IsZero() && !c.time().Before(stored.expires) {
		c.deleteLocked(storageKey)
		return entry{}, false
	}
	stored.used = c.nextAccess()
	c.entries[storageKey] = stored
	return stored, true
}

func (c *LocMemCache) setLocked(key string, value any, timeout time.Duration) {
	if c.entries == nil {
		c.entries = make(map[string]entry)
	}
	storageKey := c.MakeKey(key)
	c.deleteLocked(storageKey)
	cloned := cloneValue(value)
	size := estimateValueSize(cloned)
	if c.MaxBytes > 0 && size > c.MaxBytes {
		c.evictions++
		return
	}
	c.entries[storageKey] = entry{
		key:     key,
		value:   cloned,
		expires: c.expiry(timeout),
		size:    size,
		used:    c.nextAccess(),
	}
	c.currentBytes += size
	c.enforceLimitsLocked(storageKey)
}

func (c *LocMemCache) enforceLimitsLocked(newKey string) {
	if c.MaxEntries <= 0 && c.MaxBytes <= 0 {
		return
	}
	now := c.time()
	for key, stored := range c.entries {
		if !stored.expires.IsZero() && !now.Before(stored.expires) {
			c.deleteLocked(key)
			c.evictions++
		}
	}
	for (c.MaxEntries > 0 && len(c.entries) > c.MaxEntries) || (c.MaxBytes > 0 && c.currentBytes > c.MaxBytes) {
		var oldestKey string
		var oldestUsed uint64
		for key, stored := range c.entries {
			if oldestKey == "" || stored.used < oldestUsed {
				oldestKey = key
				oldestUsed = stored.used
			}
		}
		if oldestKey == "" {
			break
		}
		c.deleteLocked(oldestKey)
		c.evictions++
		if oldestKey == newKey && len(c.entries) == 0 {
			break
		}
	}
}

func estimateValueSize(value any) int64 {
	switch typed := value.(type) {
	case nil:
		return 0
	case string:
		return int64(len(typed))
	case []byte:
		return int64(len(typed))
	case int:
		return 8
	case int64:
		return 8
	case uint64:
		return 8
	case float64:
		return 8
	case bool:
		return 1
	case time.Time:
		return 32
	}
	if encoded, err := encodeValue(value); err == nil {
		return int64(len(encoded))
	}
	return 64
}

func (c *LocMemCache) expiry(timeout time.Duration) time.Time {
	if timeout == 0 {
		timeout = c.DefaultTimeout
	}
	if timeout < 0 {
		return time.Time{}
	}
	return c.time().Add(timeout)
}

func (c *LocMemCache) time() time.Time {
	if c.now == nil {
		return time.Now()
	}
	return c.now()
}

const (
	maxKeyLength = 250
	// maxKeyHead is how much of a hashed key stays readable.
	maxKeyHead = 180
	// keyHashMarker introduces the hash of an overlong key. escapeKey never
	// produces it, so a short key cannot collide with a hashed one.
	keyHashMarker = "~h~"
)

// sanitizeKey returns a storage key that is safe for every backend. Distinct
// keys always give distinct results.
func sanitizeKey(key string) string {
	escaped := escapeKey(key)
	if len(escaped) <= maxKeyLength {
		return escaped
	}
	sum := sha256.Sum256([]byte(key))
	return escaped[:maxKeyHead] + keyHashMarker + hex.EncodeToString(sum[:])
}

// cloneValue copies maps, slices, arrays and pointers so callers cannot mutate
// cached values by accident. Unsupported values are returned unchanged.
func cloneValue(value any) any {
	if value == nil {
		return nil
	}
	return cloneReflect(reflect.ValueOf(value)).Interface()
}

func cloneReflect(value reflect.Value) reflect.Value {
	if !value.IsValid() {
		return value
	}
	switch value.Kind() {
	case reflect.Interface:
		if value.IsNil() {
			return reflect.Zero(value.Type())
		}
		cloned := cloneReflect(value.Elem())
		out := reflect.New(value.Type()).Elem()
		out.Set(cloned)
		return out
	case reflect.Pointer:
		if value.IsNil() {
			return reflect.Zero(value.Type())
		}
		out := reflect.New(value.Type().Elem())
		out.Elem().Set(cloneReflect(value.Elem()))
		return out
	case reflect.Map:
		if value.IsNil() {
			return reflect.Zero(value.Type())
		}
		out := reflect.MakeMapWithSize(value.Type(), value.Len())
		iter := value.MapRange()
		for iter.Next() {
			out.SetMapIndex(iter.Key(), cloneReflect(iter.Value()))
		}
		return out
	case reflect.Slice:
		if value.IsNil() {
			return reflect.Zero(value.Type())
		}
		out := reflect.MakeSlice(value.Type(), value.Len(), value.Len())
		for i := 0; i < value.Len(); i++ {
			out.Index(i).Set(cloneReflect(value.Index(i)))
		}
		return out
	case reflect.Array:
		out := reflect.New(value.Type()).Elem()
		for i := 0; i < value.Len(); i++ {
			out.Index(i).Set(cloneReflect(value.Index(i)))
		}
		return out
	case reflect.Struct:
		out := reflect.New(value.Type()).Elem()
		out.Set(value)
		for i := 0; i < value.NumField(); i++ {
			if out.Field(i).CanSet() && value.Field(i).CanInterface() {
				out.Field(i).Set(cloneReflect(value.Field(i)))
			}
		}
		return out
	}
	return value
}
