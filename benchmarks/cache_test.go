package benchmarks

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v3/cache"
)

func BenchmarkCacheLocMemHit(b *testing.B) {
	ctx := context.Background()
	backend := cache.NewLocMemCache("bench")
	if err := backend.Set(ctx, "key", "value", time.Minute); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if value, ok := backend.Get(ctx, "key"); !ok || value != "value" {
			b.Fatal("cache miss")
		}
	}
}

func BenchmarkCacheLocMemMiss(b *testing.B) {
	ctx := context.Background()
	backend := cache.NewLocMemCache("bench")
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, _ = backend.Get(ctx, "missing")
	}
}

func BenchmarkCacheTieredL1Hit(b *testing.B) {
	ctx := context.Background()
	tiered := cache.NewTieredCache(cache.NewLocMemCache("l1"), cache.NewLocMemCache("l2"))
	if err := tiered.Set(ctx, "key", "value", time.Minute); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if value, ok := tiered.Get(ctx, "key"); !ok || value != "value" {
			b.Fatal("L1 miss")
		}
	}
}

func BenchmarkCacheTieredL2Hit(b *testing.B) {
	ctx := context.Background()
	l1 := cache.NewLocMemCache("l1")
	l2 := cache.NewLocMemCache("l2")
	tiered := cache.NewTieredCache(l1, l2)
	tiered.Promote = false
	if err := l2.Set(ctx, "key", "value", time.Minute); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if value, ok := tiered.Get(ctx, "key"); !ok || value != "value" {
			b.Fatal("L2 miss")
		}
	}
}

func BenchmarkCacheTieredMiss(b *testing.B) {
	ctx := context.Background()
	tiered := cache.NewTieredCache(cache.NewLocMemCache("l1"), cache.NewLocMemCache("l2"))
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, ok := tiered.Get(ctx, "missing"); ok {
			b.Fatal("unexpected hit")
		}
	}
}

func BenchmarkCacheInvalidation(b *testing.B) {
	ctx := context.Background()
	tiered := cache.NewTieredCache(cache.NewLocMemCache("l1"), cache.NewLocMemCache("l2"))
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		key := fmt.Sprintf("key:%d", i%64)
		_ = tiered.Set(ctx, key, "value", time.Minute)
		_ = tiered.Delete(ctx, key)
	}
}
