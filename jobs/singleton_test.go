package jobs

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v3/db/postgres"
	"github.com/rroblf01/foundry/v3/db/sqlite"
	"github.com/rroblf01/foundry/v3/internal/testenv"
	"github.com/rroblf01/foundry/v3/redis"
)

func TestSingletonRunExcludesOtherOwnerAndFences(t *testing.T) {
	store := NewInMemoryLeaseStore()
	ctx := context.Background()
	first := &Singleton{Store: store, Name: "digest", Owner: "node-a", TTL: time.Minute}
	second := &Singleton{Store: store, Name: "digest", Owner: "node-b", TTL: time.Minute}
	leader, acquired, err := first.Acquire(ctx)
	if err != nil || !acquired || leader.FencingToken() != 1 {
		t.Fatalf("first acquire = %+v acquired=%v err=%v", leader, acquired, err)
	}
	if ran, err := second.Run(ctx, func(context.Context, Lease) error {
		t.Fatal("second owner ran while lease held")
		return nil
	}); err != nil || ran {
		t.Fatalf("second run = %v, %v", ran, err)
	}
	if leader.FencingToken() != 1 {
		t.Fatalf("fencing token = %d", leader.FencingToken())
	}
	// Renew extends the lease.
	if lease, ok, err := store.Renew(ctx, "digest", "node-a", leader.FencingToken(), time.Minute); err != nil || !ok || lease.FencingToken != 1 {
		t.Fatalf("renew = %+v ok=%v err=%v", lease, ok, err)
	}
	if err := leader.Release(); err != nil {
		t.Fatal(err)
	}
	var seenLease Lease
	ran, err := second.Run(ctx, func(ctx context.Context, lease Lease) error {
		seenLease = lease
		if ctx.Err() != nil {
			t.Fatal("context canceled early")
		}
		return nil
	})
	if err != nil || !ran {
		t.Fatalf("second run after release = %v, %v", ran, err)
	}
	if seenLease.FencingToken != 2 {
		t.Fatalf("fencing token after release = %d, want 2", seenLease.FencingToken)
	}
	// Expired leases can be taken over and increment the token.
	if _, ok, _ := store.Acquire(ctx, "expiring", "a", 5*time.Millisecond); !ok {
		t.Fatal("acquire expiring")
	}
	time.Sleep(10 * time.Millisecond)
	lease, ok, err := store.Acquire(ctx, "expiring", "b", time.Minute)
	if err != nil || !ok || lease.FencingToken != 2 {
		t.Fatalf("takeover = %+v ok=%v err=%v", lease, ok, err)
	}
}

func TestSingletonLeaseLossCancelsWork(t *testing.T) {
	base := NewInMemoryLeaseStore()
	renewFailed := make(chan struct{})
	store := &failRenewStore{LeaseStore: base, fail: renewFailed}
	var lost atomic.Int64
	singleton := &Singleton{
		Store: store, Name: "job", Owner: "owner", TTL: 60 * time.Millisecond,
		RenewInterval: 10 * time.Millisecond,
		OnLost:        func(error) { lost.Add(1) },
	}
	started := make(chan struct{})
	ran, err := singleton.Run(context.Background(), func(ctx context.Context, lease Lease) error {
		close(started)
		<-ctx.Done()
		return ctx.Err()
	})
	if !ran || !errors.Is(err, ErrLeaseLost) {
		t.Fatalf("run = %v, err=%v", ran, err)
	}
	if lost.Load() != 1 {
		t.Fatalf("OnLost calls = %d", lost.Load())
	}
}

type failRenewStore struct {
	LeaseStore
	fail chan struct{}
}

func (s *failRenewStore) Renew(ctx context.Context, name, owner string, token int64, ttl time.Duration) (Lease, bool, error) {
	close(s.fail)
	return Lease{}, false, nil
}

func TestSingletonDBLeaseStoreSQLite(t *testing.T) {
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "leases.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	store := NewDBLeaseStore(connection)
	ctx := context.Background()
	var wg sync.WaitGroup
	acquired := atomic.Int64{}
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			lease, ok, err := store.Acquire(ctx, "shared", "worker-"+string(rune('a'+i)), time.Minute)
			if err != nil {
				t.Errorf("acquire: %v", err)
				return
			}
			if ok {
				acquired.Add(1)
				if lease.FencingToken < 1 {
					t.Errorf("token = %d", lease.FencingToken)
				}
			}
		}(i)
	}
	wg.Wait()
	if acquired.Load() != 1 {
		t.Fatalf("acquired = %d, want 1", acquired.Load())
	}
	// Release the holder and verify monotonic fence.
	now := time.Now()
	expired := NewDBLeaseStore(connection)
	expired.Now = func() time.Time { return now }
	// Load holder via expired lease query: reacquire after forcing expiry.
	if _, err := connection.Exec(ctx, `UPDATE foundry_singleton_leases SET expires_at = '00000000000000000000' WHERE lease_name = ?`, "shared"); err != nil {
		t.Fatal(err)
	}
	next, ok, err := store.Acquire(ctx, "shared", "owner-2", time.Minute)
	if err != nil || !ok || next.FencingToken != 2 {
		t.Fatalf("next = %+v ok=%v err=%v", next, ok, err)
	}
	if renewed, ok, err := store.Renew(ctx, "shared", "owner-2", next.FencingToken, time.Minute); err != nil || !ok || renewed.FencingToken != 2 {
		t.Fatalf("renew = %+v ok=%v err=%v", renewed, ok, err)
	}
	if stale, ok, err := store.Renew(ctx, "shared", "owner-1", 1, time.Minute); err != nil || ok || stale.FencingToken != 0 {
		t.Fatalf("stale renew = %+v ok=%v err=%v", stale, ok, err)
	}
	if err := store.Release(ctx, "shared", "owner-2", next.FencingToken); err != nil {
		t.Fatal(err)
	}
	third, ok, err := store.Acquire(ctx, "shared", "owner-3", time.Minute)
	if err != nil || !ok || third.FencingToken != 3 {
		t.Fatalf("third = %+v ok=%v err=%v", third, ok, err)
	}
}

func TestSingletonDBLeaseStorePostgres(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("TEST_DATABASE_URL"))
	if dsn == "" {
		testenv.Skip(t, "TEST_DATABASE_URL", "set TEST_DATABASE_URL to run PostgreSQL singleton lease tests")
	}
	ctx := context.Background()
	pool, err := postgres.OpenDSN(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	store := NewDBLeaseStore(pool)
	store.Table = "foundry_singleton_leases_test"
	if _, err := pool.Exec(ctx, `DROP TABLE IF EXISTS foundry_singleton_leases_test`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `CREATE TABLE foundry_singleton_leases_test (
		lease_name VARCHAR(255) PRIMARY KEY, owner VARCHAR(255) NOT NULL,
		token BIGINT NOT NULL, expires_at VARCHAR(32) NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	// Two independent stores racing on PostgreSQL must yield one owner.
	var wg sync.WaitGroup
	winners := atomic.Int64{}
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			candidate := NewDBLeaseStore(pool)
			candidate.Table = store.Table
			_, ok, err := candidate.Acquire(ctx, "shared", "pg-"+string(rune('a'+i)), time.Minute)
			if err != nil {
				t.Errorf("acquire: %v", err)
				return
			}
			if ok {
				winners.Add(1)
			}
		}(i)
	}
	wg.Wait()
	if winners.Load() != 1 {
		t.Fatalf("postgres winners = %d, want 1", winners.Load())
	}
}

func TestSingletonRedisLeaseStore(t *testing.T) {
	raw := strings.TrimSpace(os.Getenv("TEST_REDIS_URL"))
	if raw == "" {
		raw = strings.TrimSpace(os.Getenv("TEST_REDIS_ADDR"))
	}
	if raw == "" {
		t.Skip("set TEST_REDIS_URL or TEST_REDIS_ADDR to run Redis lease tests")
	}
	options, err := redis.ParseURL(raw)
	if err != nil {
		options = redis.Options{Addr: raw}
	}
	client, err := redis.NewClient(options)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	prefix := "foundry_test_singleton_" + time.Now().Format("150405.000000000")
	store := &RedisLeaseStore{Client: client, Prefix: prefix}
	ctx := context.Background()
	lease, ok, err := store.Acquire(ctx, "job", "a", time.Second)
	if err != nil || !ok || lease.FencingToken != 1 {
		t.Fatalf("acquire = %+v ok=%v err=%v", lease, ok, err)
	}
	if _, ok, err := store.Acquire(ctx, "job", "b", time.Second); err != nil || ok {
		t.Fatalf("second acquire ok=%v err=%v", ok, err)
	}
	if renewed, ok, err := store.Renew(ctx, "job", "a", 1, time.Second); err != nil || !ok || renewed.FencingToken != 1 {
		t.Fatalf("renew = %+v ok=%v err=%v", renewed, ok, err)
	}
	if err := store.Release(ctx, "job", "a", 1); err != nil {
		t.Fatal(err)
	}
	next, ok, err := store.Acquire(ctx, "job", "b", time.Second)
	if err != nil || !ok || next.FencingToken != 2 {
		t.Fatalf("next = %+v ok=%v err=%v", next, ok, err)
	}
}
