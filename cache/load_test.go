package cache

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestLocMemConcurrentLoadAndAtomicCounters(t *testing.T) {
	cache := NewLocMemCache("load")
	ctx := context.Background()
	const (
		workers   = 32
		perWorker = 250
	)
	var failures atomic.Int64
	var added atomic.Int64
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			for i := 0; i < perWorker; i++ {
				if _, err := cache.Incr(ctx, "shared-counter", 1); err != nil {
					failures.Add(1)
				}
				key := fmt.Sprintf("worker-%d-%d", w, i%16)
				if err := cache.Set(ctx, key, i, time.Minute); err != nil {
					failures.Add(1)
				}
				if value, ok := cache.Get(ctx, key); !ok || value != i {
					failures.Add(1)
				}
				if i%7 == 0 {
					if err := cache.Delete(ctx, key); err != nil {
						failures.Add(1)
					}
				}
			}
			if ok, err := cache.Add(ctx, "race-key", w, time.Minute); err != nil {
				failures.Add(1)
			} else if ok {
				added.Add(1)
			}
		}(w)
	}
	wg.Wait()
	if failures.Load() != 0 {
		t.Fatalf("concurrent cache failures = %d", failures.Load())
	}
	value, ok := cache.Get(ctx, "shared-counter")
	if !ok || value != int64(workers*perWorker) {
		t.Fatalf("shared counter = %#v, ok=%v, want %d", value, ok, workers*perWorker)
	}
	if added.Load() != 1 {
		t.Fatalf("Add winners = %d, want 1", added.Load())
	}
}
