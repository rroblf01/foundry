package cache

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestNamespaceCacheIsolatesKeys(t *testing.T) {
	ctx := context.Background()
	base := NewLocMemCache("")
	first := NewNamespaceCache(base, "first")
	second := NewNamespaceCache(base, "second")
	if err := first.Set(ctx, "key", "one", time.Minute); err != nil {
		t.Fatal(err)
	}
	if err := second.Set(ctx, "key", "two", time.Minute); err != nil {
		t.Fatal(err)
	}
	if value, ok := first.Get(ctx, "key"); !ok || value != "one" {
		t.Fatalf("first = %v, %v", value, ok)
	}
	if value, ok := second.Get(ctx, "key"); !ok || value != "two" {
		t.Fatalf("second = %v, %v", value, ok)
	}
	values, err := first.GetMany(ctx, []string{"key", "missing"})
	if err != nil || len(values) != 1 || values["key"] != "one" {
		t.Fatalf("get many = %v, %v", values, err)
	}
	if err := first.Delete(ctx, "key"); err != nil {
		t.Fatal(err)
	}
	if _, ok := second.Get(ctx, "key"); !ok {
		t.Fatal("deleting in one namespace removed another")
	}
}

func TestTaggedCacheInvalidatesGroup(t *testing.T) {
	ctx := context.Background()
	c := NewTaggedCache(NewLocMemCache(""))
	if err := c.SetWithTags(ctx, "a", 1, time.Minute, "group"); err != nil {
		t.Fatal(err)
	}
	if err := c.SetWithTags(ctx, "b", 2, time.Minute, "group", "other"); err != nil {
		t.Fatal(err)
	}
	if err := c.SetWithTags(ctx, "c", 3, time.Minute, "other"); err != nil {
		t.Fatal(err)
	}
	if err := c.InvalidateTag(ctx, "group"); err != nil {
		t.Fatal(err)
	}
	if c.Has(ctx, "a") || c.Has(ctx, "b") {
		t.Fatal("group keys survive invalidation")
	}
	if !c.Has(ctx, "c") {
		t.Fatal("unrelated tag key was removed")
	}
	if err := c.InvalidateTag(ctx, "group"); err != nil {
		t.Fatalf("second invalidation: %v", err)
	}
}

func TestKeyWarning(t *testing.T) {
	if warning := KeyWarning("safe:key-1"); warning != "" {
		t.Fatalf("safe key warning = %q", warning)
	}
	if KeyWarning("") == "" {
		t.Error("empty key should warn")
	}
	if KeyWarning("has space") == "" {
		t.Error("space should warn")
	}
	if KeyWarning(string(make([]byte, 251))) == "" {
		t.Error("long key should warn")
	}
}

func TestNetworkCountersAreNumeric(t *testing.T) {
	redisAddress, _ := startFakeRedis(t)
	redisCache := NewRedisCache(redisAddress)
	ctx := context.Background()
	if value, err := redisCache.Incr(ctx, "counter", 3); err != nil || value != 3 {
		t.Fatalf("redis incr = %d, %v", value, err)
	}
	if value, ok := redisCache.Get(ctx, "counter"); !ok || value != int64(3) {
		t.Fatalf("redis raw get = %v, %v", value, ok)
	}
	if err := redisCache.Set(ctx, "text", "hello", 0); err != nil {
		t.Fatal(err)
	}
	if _, err := redisCache.Incr(ctx, "text", 1); !errors.Is(err, ErrNotInteger) {
		t.Fatalf("redis string incr error = %v", err)
	}

	memcachedAddress, _ := startFakeMemcached(t)
	memcachedCache := NewMemcachedCache(memcachedAddress)
	if value, err := memcachedCache.Incr(ctx, "counter", 5); err != nil || value != 5 {
		t.Fatalf("memcached incr = %d, %v", value, err)
	}
	if value, ok := memcachedCache.Get(ctx, "counter"); !ok || value != int64(5) {
		t.Fatalf("memcached raw get = %v, %v", value, ok)
	}
	if value, err := memcachedCache.Decr(ctx, "counter", 2); err != nil || value != 3 {
		t.Fatalf("memcached decr = %d, %v", value, err)
	}
	if err := memcachedCache.Set(ctx, "text", "hello", 0); err != nil {
		t.Fatal(err)
	}
	if _, err := memcachedCache.Incr(ctx, "text", 1); !errors.Is(err, ErrNotInteger) {
		t.Fatalf("memcached string incr error = %v", err)
	}
}
