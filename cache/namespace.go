package cache

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// KeyWarning returns a Django-style warning for a cache key that is too long
// or contains characters memcached and redis may reject. It returns an empty
// string for safe keys.
func KeyWarning(key string) string {
	switch {
	case key == "":
		return "cache key is empty"
	case len(key) > 250:
		return fmt.Sprintf("cache key is %d bytes long; keep it under 250", len(key))
	case strings.ContainsAny(key, " \t\r\n"):
		return "cache key contains whitespace"
	}
	for _, r := range key {
		if r < 0x20 || r == 0x7f {
			return "cache key contains control characters"
		}
	}
	return ""
}

// NamespaceCache prefixes every key with a namespace before delegating to the
// wrapped cache. It is useful to isolate sections of an application that share
// one backend.
type NamespaceCache struct {
	Cache
	Namespace string
}

// NewNamespaceCache wraps cache with a key namespace.
func NewNamespaceCache(c Cache, namespace string) *NamespaceCache {
	return &NamespaceCache{Cache: c, Namespace: namespace}
}

func (c *NamespaceCache) key(key string) string {
	if c.Namespace == "" {
		return key
	}
	return c.Namespace + ":" + key
}

func (c *NamespaceCache) keys(keys []string) []string {
	out := make([]string, len(keys))
	for i, key := range keys {
		out[i] = c.key(key)
	}
	return out
}

// Get implements Cache.
func (c *NamespaceCache) Get(ctx context.Context, key string) (any, bool) {
	return c.Cache.Get(ctx, c.key(key))
}

// Set implements Cache.
func (c *NamespaceCache) Set(ctx context.Context, key string, value any, timeout time.Duration) error {
	return c.Cache.Set(ctx, c.key(key), value, timeout)
}

// Add implements Cache.
func (c *NamespaceCache) Add(ctx context.Context, key string, value any, timeout time.Duration) (bool, error) {
	return c.Cache.Add(ctx, c.key(key), value, timeout)
}

// Delete implements Cache.
func (c *NamespaceCache) Delete(ctx context.Context, key string) error {
	return c.Cache.Delete(ctx, c.key(key))
}

// GetMany implements Cache.
func (c *NamespaceCache) GetMany(ctx context.Context, keys []string) (map[string]any, error) {
	values, err := c.Cache.GetMany(ctx, c.keys(keys))
	if err != nil {
		return nil, err
	}
	out := make(map[string]any, len(values))
	prefix := c.key("")
	for key, value := range values {
		out[strings.TrimPrefix(key, prefix)] = value
	}
	return out, nil
}

// SetMany implements Cache.
func (c *NamespaceCache) SetMany(ctx context.Context, values map[string]any, timeout time.Duration) error {
	namespaced := make(map[string]any, len(values))
	for key, value := range values {
		namespaced[c.key(key)] = value
	}
	return c.Cache.SetMany(ctx, namespaced, timeout)
}

// DeleteMany implements Cache.
func (c *NamespaceCache) DeleteMany(ctx context.Context, keys []string) error {
	return c.Cache.DeleteMany(ctx, c.keys(keys))
}

// Has implements Cache.
func (c *NamespaceCache) Has(ctx context.Context, key string) bool {
	return c.Cache.Has(ctx, c.key(key))
}

// Touch implements Cache.
func (c *NamespaceCache) Touch(ctx context.Context, key string, timeout time.Duration) bool {
	return c.Cache.Touch(ctx, c.key(key), timeout)
}

// Incr implements Cache.
func (c *NamespaceCache) Incr(ctx context.Context, key string, delta int64) (int64, error) {
	return c.Cache.Incr(ctx, c.key(key), delta)
}

// Decr implements Cache.
func (c *NamespaceCache) Decr(ctx context.Context, key string, delta int64) (int64, error) {
	return c.Cache.Decr(ctx, c.key(key), delta)
}

// Clear implements Cache.
func (c *NamespaceCache) Clear(ctx context.Context) error {
	return c.Cache.Clear(ctx)
}

// TaggedCache stores an index of keys per tag so a whole group can be
// invalidated without scanning the backend.
type TaggedCache struct {
	Cache
	// TagPrefix namespaces tag index entries inside the wrapped cache.
	TagPrefix string
}

// NewTaggedCache wraps cache with tag support.
func NewTaggedCache(c Cache) *TaggedCache {
	return &TaggedCache{Cache: c, TagPrefix: "__tag__:"}
}

func (c *TaggedCache) tagKey(tag string) string {
	return c.TagPrefix + tag
}

// SetWithTags stores value and associates key with each tag.
func (c *TaggedCache) SetWithTags(ctx context.Context, key string, value any, timeout time.Duration, tags ...string) error {
	if err := c.Cache.Set(ctx, key, value, timeout); err != nil {
		return err
	}
	for _, tag := range tags {
		index, _ := c.Cache.Get(ctx, c.tagKey(tag))
		keys, _ := index.([]string)
		found := false
		for _, existing := range keys {
			if existing == key {
				found = true
				break
			}
		}
		if !found {
			keys = append(keys, key)
		}
		if err := c.Cache.Set(ctx, c.tagKey(tag), keys, 0); err != nil {
			return err
		}
	}
	return nil
}

// InvalidateTag removes every key associated with tag.
func (c *TaggedCache) InvalidateTag(ctx context.Context, tag string) error {
	index, ok := c.Cache.Get(ctx, c.tagKey(tag))
	if !ok {
		return nil
	}
	keys, _ := index.([]string)
	if err := c.Cache.DeleteMany(ctx, keys); err != nil {
		return err
	}
	return c.Cache.Delete(ctx, c.tagKey(tag))
}
