package cache

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v3/conf"
)

func fixedCache(prefix string) (*LocMemCache, *time.Time) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	cache := NewLocMemCache(prefix)
	cache.now = func() time.Time { return now }
	return cache, &now
}

func TestLocMemBasics(t *testing.T) {
	cache, _ := fixedCache("app")
	ctx := context.Background()
	if err := cache.Set(ctx, "name", "alice", 0); err != nil {
		t.Fatal(err)
	}
	if value, ok := cache.Get(ctx, "name"); !ok || value != "alice" {
		t.Fatalf("get = %v, %v", value, ok)
	}
	if !cache.Has(ctx, "name") {
		t.Fatal("Has = false")
	}
	if added, err := cache.Add(ctx, "name", "bob", 0); err != nil || added {
		t.Fatalf("Add existing = %v, %v", added, err)
	}
	if added, err := cache.Add(ctx, "other", "bob", 0); err != nil || !added {
		t.Fatalf("Add missing = %v, %v", added, err)
	}
	values, err := cache.GetMany(ctx, []string{"name", "other", "missing"})
	if err != nil || len(values) != 2 || values["name"] != "alice" || values["other"] != "bob" {
		t.Fatalf("GetMany = %v, %v", values, err)
	}
	if err := cache.SetMany(ctx, map[string]any{"a": 1, "b": 2}, 0); err != nil {
		t.Fatal(err)
	}
	if value, ok := cache.Get(ctx, "b"); !ok || value != 2 {
		t.Fatalf("SetMany b = %v, %v", value, ok)
	}
	if err := cache.DeleteMany(ctx, []string{"a", "b"}); err != nil {
		t.Fatal(err)
	}
	if cache.Has(ctx, "a") || cache.Has(ctx, "b") {
		t.Fatal("DeleteMany left entries")
	}
	if err := cache.Delete(ctx, "name"); err != nil {
		t.Fatal(err)
	}
	if cache.Has(ctx, "name") {
		t.Fatal("Delete left entry")
	}
	if err := cache.Clear(ctx); err != nil {
		t.Fatal(err)
	}
	if cache.Len() != 0 {
		t.Fatalf("Clear left %d entries", cache.Len())
	}
}

func TestExpirationAndTouch(t *testing.T) {
	cache, now := fixedCache("")
	ctx := context.Background()
	if err := cache.Set(ctx, "short", "value", time.Second); err != nil {
		t.Fatal(err)
	}
	if !cache.Has(ctx, "short") {
		t.Fatal("fresh key missing")
	}
	*now = now.Add(2 * time.Second)
	if value, ok := cache.Get(ctx, "short"); ok {
		t.Fatalf("expired key returned %v", value)
	}
	if cache.Has(ctx, "short") {
		t.Fatal("Has reported an expired key")
	}
	if err := cache.Set(ctx, "forever", "value", -1); err != nil {
		t.Fatal(err)
	}
	*now = now.Add(24 * time.Hour)
	if value, ok := cache.Get(ctx, "forever"); !ok || value != "value" {
		t.Fatalf("negative timeout expired: %v, %v", value, ok)
	}
	if err := cache.Set(ctx, "touch", "value", time.Second); err != nil {
		t.Fatal(err)
	}
	if !cache.Touch(ctx, "touch", time.Hour) {
		t.Fatal("Touch returned false")
	}
	*now = now.Add(30 * time.Minute)
	if _, ok := cache.Get(ctx, "touch"); !ok {
		t.Fatal("Touch did not extend the timeout")
	}
	if cache.Touch(ctx, "missing", time.Hour) {
		t.Fatal("Touch accepted a missing key")
	}
}

func TestVersionedKeys(t *testing.T) {
	one, _ := fixedCache("prefix")
	two, _ := fixedCache("prefix")
	two.Version = 2
	other, _ := fixedCache("other")
	ctx := context.Background()
	if one.MakeKey("key") == two.MakeKey("key") || one.MakeKey("key") == other.MakeKey("key") {
		t.Fatalf("keys are not versioned: %q %q %q", one.MakeKey("key"), two.MakeKey("key"), other.MakeKey("key"))
	}
	if !strings.Contains(one.MakeKey("key"), ":1:key") || !strings.Contains(two.MakeKey("key"), ":2:key") {
		t.Fatalf("bad key format: %q %q", one.MakeKey("key"), two.MakeKey("key"))
	}
	if err := one.Set(ctx, "key", "v1", 0); err != nil {
		t.Fatal(err)
	}
	if _, ok := two.Get(ctx, "key"); ok {
		t.Fatal("value leaked across versions")
	}
	if _, ok := other.Get(ctx, "key"); ok {
		t.Fatal("value leaked across prefixes")
	}
	one.KeyFunc = func(key string) string { return "custom:" + key }
	if got := one.MakeKey("abc"); got != "custom:abc" {
		t.Fatalf("KeyFunc = %q", got)
	}
	long := strings.Repeat("x", 400)
	if got := one.MakeKey(long); len(got) > 251 {
		t.Fatalf("long key not hashed: %d", len(got))
	}
}

func TestMaxEntries(t *testing.T) {
	cache, _ := fixedCache("")
	cache.MaxEntries = 2
	ctx := context.Background()
	for _, key := range []string{"one", "two", "three"} {
		if err := cache.Set(ctx, key, key, 0); err != nil {
			t.Fatal(err)
		}
	}
	if cache.Len() > 2 {
		t.Fatalf("cache exceeded MaxEntries: %d", cache.Len())
	}
	if value, ok := cache.Get(ctx, "three"); !ok || value != "three" {
		t.Fatalf("newest entry missing: %v, %v", value, ok)
	}
}

func TestCloneIsolation(t *testing.T) {
	cache, _ := fixedCache("")
	ctx := context.Background()
	original := map[string][]int{"a": {1, 2}}
	if err := cache.Set(ctx, "value", original, 0); err != nil {
		t.Fatal(err)
	}
	original["a"][0] = 99
	value, _ := cache.Get(ctx, "value")
	stored := value.(map[string][]int)
	if stored["a"][0] != 1 {
		t.Fatalf("stored value was mutated: %v", stored)
	}
	stored["a"][0] = 42
	again, _ := cache.Get(ctx, "value")
	if again.(map[string][]int)["a"][0] != 1 {
		t.Fatal("cache returned its internal value")
	}
}

func TestGetOrSetAndDefault(t *testing.T) {
	cache, _ := fixedCache("")
	ctx := context.Background()
	calls := 0
	for i := 0; i < 2; i++ {
		value, err := GetOrSet(ctx, cache, "computed", 0, func() (any, error) {
			calls++
			return 42, nil
		})
		if err != nil || value != 42 {
			t.Fatalf("GetOrSet = %v, %v", value, err)
		}
	}
	if calls != 1 {
		t.Fatalf("compute called %d times", calls)
	}
	previous := Default
	SetDefault(cache)
	t.Cleanup(func() { SetDefault(previous) })
	if err := Set("global", "yes", 0); err != nil {
		t.Fatal(err)
	}
	if value, ok := Get("global"); !ok || value != "yes" {
		t.Fatalf("global cache = %v, %v", value, ok)
	}
	if !Has("global") {
		t.Fatal("global Has = false")
	}
	if err := Delete("global"); err != nil {
		t.Fatal(err)
	}
	if Has("global") {
		t.Fatal("global Delete failed")
	}
}

func TestBackendFromSettings(t *testing.T) {
	cache, err := BackendFromSettings(&conf.Settings{
		CacheBackend: "locmem", CachePrefix: "site", CacheVersion: 3,
		CacheTimeout: time.Minute, CacheMaxEntries: 50,
	})
	if err != nil {
		t.Fatal(err)
	}
	locmem, ok := cache.(*LocMemCache)
	if !ok || locmem.Prefix != "site" || locmem.Version != 3 ||
		locmem.DefaultTimeout != time.Minute || locmem.MaxEntries != 50 {
		t.Fatalf("cache = %#v", cache)
	}
	if _, err := BackendFromSettings(&conf.Settings{CacheBackend: "redis"}); err == nil {
		t.Error("unknown cache backend accepted")
	}
}

func TestLocMemIncrDecr(t *testing.T) {
	cache, _ := fixedCache("")
	ctx := context.Background()
	if value, err := cache.Incr(ctx, "counter", 3); err != nil || value != 3 {
		t.Fatalf("missing incr = %d, %v", value, err)
	}
	if value, err := cache.Incr(ctx, "counter", 2); err != nil || value != 5 {
		t.Fatalf("incr = %d, %v", value, err)
	}
	if value, err := cache.Decr(ctx, "counter", 4); err != nil || value != 1 {
		t.Fatalf("decr = %d, %v", value, err)
	}
	if err := cache.Set(ctx, "text", "not a number", 0); err != nil {
		t.Fatal(err)
	}
	if _, err := cache.Incr(ctx, "text", 1); !errors.Is(err, ErrNotInteger) {
		t.Fatalf("non-integer error = %v", err)
	}
}

func TestGetOrSetCoalescesConcurrentMisses(t *testing.T) {
	backend := NewLocMemCache("")
	var calls int32
	start := make(chan struct{})
	compute := func() (any, error) {
		atomic.AddInt32(&calls, 1)
		<-start
		return "value", nil
	}
	const workers = 8
	results := make([]any, workers)
	errs := make([]error, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			results[i], errs[i] = GetOrSet(context.Background(), backend, "shared", time.Minute, compute)
		}(i)
	}
	deadline := time.Now().Add(time.Second)
	for atomic.LoadInt32(&calls) == 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	time.Sleep(20 * time.Millisecond)
	close(start)
	wg.Wait()
	if got := atomic.LoadInt32(&calls); got != 1 {
		t.Fatalf("compute calls = %d, want 1", got)
	}
	for i := range results {
		if errs[i] != nil || results[i] != "value" {
			t.Fatalf("result %d = %v, %v", i, results[i], errs[i])
		}
	}
}
