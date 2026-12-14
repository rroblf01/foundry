package postgres

import (
	"context"
	"testing"
	"time"
)

func TestPoolStats(t *testing.T) {
	pool := newPool(Config{MaxOpenConns: 1, MaxIdleConns: 1})
	connection := &conn{created: time.Now()}
	pool.slots <- struct{}{}
	pool.idle <- connection

	stats := pool.Stats()
	if stats.MaxOpenConns != 1 || stats.Open != 1 || stats.Idle != 1 || stats.InUse != 0 {
		t.Fatalf("initial stats = %+v", stats)
	}

	held, err := pool.acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	stats = pool.Stats()
	if stats.Idle != 0 || stats.InUse != 1 || stats.AcquireCount != 1 {
		t.Fatalf("checked-out stats = %+v", stats)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if _, err := pool.acquire(ctx); err == nil {
		t.Fatal("acquire beyond the limit unexpectedly succeeded")
	}
	stats = pool.Stats()
	if stats.WaitCount != 1 || stats.WaitDuration <= 0 {
		t.Fatalf("wait stats = %+v", stats)
	}

	pool.release(held)
	stats = pool.Stats()
	if stats.Idle != 1 || stats.InUse != 0 {
		t.Fatalf("released stats = %+v", stats)
	}
}
