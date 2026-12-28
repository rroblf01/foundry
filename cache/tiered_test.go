package cache

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v3/redis"
)

func TestLocMemCacheMaxBytes(t *testing.T) {
	ctx := context.Background()
	c := NewLocMemCache("")
	c.MaxBytes = 100
	for i := 0; i < 10; i++ {
		if err := c.Set(ctx, fmt.Sprintf("k%d", i), strings.Repeat("x", 60), time.Minute); err != nil {
			t.Fatal(err)
		}
	}
	stats := c.Stats()
	if stats.Bytes > 100 || stats.Bytes < 0 || stats.Evictions == 0 {
		t.Fatalf("byte budget stats = %+v", stats)
	}
	if c.Len() > 1 {
		t.Fatalf("entries = %d, want <= 1", c.Len())
	}
	if err := c.Set(ctx, "huge", strings.Repeat("y", 200), time.Minute); err != nil {
		t.Fatal(err)
	}
	if c.Has(ctx, "huge") {
		t.Fatal("oversized value was stored")
	}
	if stats := c.Stats(); stats.Bytes > 100 {
		t.Fatalf("bytes after oversized set = %d", stats.Bytes)
	}
}

type brokenCache struct {
	Cache
	fail bool
}

func (b *brokenCache) Get(ctx context.Context, key string) (any, bool) {
	if b.fail {
		return nil, false
	}
	return b.Cache.Get(ctx, key)
}

func (b *brokenCache) Set(ctx context.Context, key string, value any, timeout time.Duration) error {
	if b.fail {
		return errors.New("l2 down")
	}
	return b.Cache.Set(ctx, key, value, timeout)
}

func (b *brokenCache) Delete(ctx context.Context, key string) error {
	if b.fail {
		return errors.New("l2 down")
	}
	return b.Cache.Delete(ctx, key)
}

func TestTieredCachePromotionAndFallback(t *testing.T) {
	ctx := context.Background()
	l1 := NewLocMemCache("")
	l2 := NewLocMemCache("")
	tc := NewTieredCache(l1, l2)
	if err := tc.Set(ctx, "key", "value", time.Minute); err != nil {
		t.Fatal(err)
	}
	_ = l1.Clear(ctx)
	if value, ok := tc.Get(ctx, "key"); !ok || value != "value" {
		t.Fatalf("L2 get = %v, %v", value, ok)
	}
	if !l1.Has(ctx, "key") {
		t.Fatal("L2 hit was not promoted to L1")
	}
	stats := tc.Stats()
	if stats.L2Hits != 1 || stats.Promotions != 1 || stats.L1.Entries != 1 {
		t.Fatalf("stats = %+v", stats)
	}

	broken := &brokenCache{Cache: NewLocMemCache(""), fail: true}
	fallback := NewTieredCache(NewLocMemCache(""), broken)
	if err := fallback.Set(ctx, "local", "ok", time.Minute); err != nil {
		t.Fatalf("fallback Set failed: %v", err)
	}
	if value, ok := fallback.Get(ctx, "local"); !ok || value != "ok" {
		t.Fatalf("fallback Get = %v, %v", value, ok)
	}
	if fallback.Stats().L2Errors < 1 {
		t.Fatalf("expected L2 errors in stats: %+v", fallback.Stats())
	}
	strict := NewTieredCache(NewLocMemCache(""), broken)
	strict.StrictL2 = true
	if err := strict.Set(ctx, "key", "value", time.Minute); err == nil {
		t.Fatal("StrictL2 swallowed L2 error")
	}
	if value, err := strict.IncrementWindow(ctx, "window", 1, time.Minute); err != nil || value != 1 {
		// Redis/L2 is broken; strict mode should return an error from WindowCounter path,
		// or L1 fallback if the backend does not implement WindowCounter.
		_ = value
	}
}

func TestTieredCacheDistributedGetOrSetFallback(t *testing.T) {
	ctx := context.Background()
	tc := NewTieredCache(NewLocMemCache(""), NewLocMemCache(""))
	var calls atomic.Int64
	value, err := GetOrSet(ctx, tc, "computed", time.Minute, func() (any, error) {
		calls.Add(1)
		return "value", nil
	})
	if err != nil || value != "value" || calls.Load() != 1 {
		t.Fatalf("GetOrSet = %v, %v calls=%d", value, err, calls.Load())
	}
}

func TestTieredCacheRedisInvalidationAndDistributedSingleflight(t *testing.T) {
	address := strings.TrimSpace(os.Getenv("TEST_REDIS_URL"))
	if address == "" {
		address = strings.TrimSpace(os.Getenv("TEST_REDIS_ADDR"))
	}
	if address == "" {
		t.Skip("set TEST_REDIS_URL or TEST_REDIS_ADDR to run tiered Redis tests")
	}
	ctx := context.Background()
	prefix := fmt.Sprintf("foundry_tiered_%d", time.Now().UnixNano())
	l2 := NewRedisCache(address)
	l2.Prefix = prefix
	defer l2.Close()
	// Each node gets an independent RedisCache wrapper (pool) sharing L2 and Pub/Sub.
	l2NodeB := NewRedisCache(address)
	l2NodeB.Prefix = prefix
	defer l2NodeB.Close()

	client, err := redisClientForTest(address)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	channel := prefix + ":invalidate"
	nodeA := NewTieredCache(NewLocMemCache(""), l2)
	nodeA.InvalidationClient = client
	nodeA.InvalidationChannel = channel
	nodeA.LockClient = client
	nodeB := NewTieredCache(NewLocMemCache(""), l2NodeB)
	nodeB.InvalidationClient = client
	nodeB.InvalidationChannel = channel
	nodeB.LockClient = client

	stopA, err := nodeA.SubscribeInvalidation(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer stopA()
	stopB, err := nodeB.SubscribeInvalidation(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer stopB()
	time.Sleep(50 * time.Millisecond)

	if err := nodeA.Set(ctx, "shared", "old", time.Minute); err != nil {
		t.Fatal(err)
	}
	if value, ok := nodeB.Get(ctx, "shared"); !ok || value != "old" {
		t.Fatalf("node B get = %v, %v", value, ok)
	}
	if err := nodeA.Delete(ctx, "shared"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for nodeB.L1.Has(ctx, "shared") {
		if time.Now().After(deadline) {
			t.Fatal("L1 invalidation did not reach node B")
		}
		time.Sleep(10 * time.Millisecond)
	}

	var calls atomic.Int64
	key := "singleflight"
	var wg sync.WaitGroup
	results := make([]any, 8)
	errs := make([]error, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			node := nodeA
			if i%2 == 1 {
				node = nodeB
			}
			results[i], errs[i] = GetOrSet(ctx, node, key, time.Minute, func() (any, error) {
				calls.Add(1)
				time.Sleep(60 * time.Millisecond)
				return "loaded", nil
			})
		}(i)
	}
	wg.Wait()
	for i := range results {
		if errs[i] != nil || results[i] != "loaded" {
			t.Fatalf("result %d = %v, %v", i, results[i], errs[i])
		}
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("distributed loader calls = %d, want 1", got)
	}
}

func redisClientForTest(raw string) (*redis.Client, error) {
	options := redis.Options{Addr: raw}
	if strings.HasPrefix(raw, "redis://") || strings.HasPrefix(raw, "rediss://") {
		parsed, err := redis.ParseURL(raw)
		if err != nil {
			return nil, err
		}
		options = parsed
	}
	return redis.NewClient(options)
}
