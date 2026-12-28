package cache

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v3/db/mysql"
	"github.com/rroblf01/foundry/v3/db/postgres"
	"github.com/rroblf01/foundry/v3/db/sqlite"
	"github.com/rroblf01/foundry/v3/internal/testenv"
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

func runConcurrentCacheIncrements(t *testing.T, ctx context.Context, caches []Cache, prefix string, workers, perWorker int) {
	t.Helper()
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			cache := caches[w%len(caches)]
			for i := 0; i < perWorker; i++ {
				if _, err := cache.Incr(ctx, prefix+"shared", 1); err != nil {
					errs <- err
					return
				}
				key := fmt.Sprintf("%s-%d", prefix, w)
				if err := cache.Set(ctx, key, fmt.Sprintf("v-%d", w%7), time.Minute); err != nil {
					errs <- err
					return
				}
				if value, ok := cache.Get(ctx, key); !ok || value != fmt.Sprintf("v-%d", w%7) {
					errs <- fmt.Errorf("worker %d get %s = %v, %v", w, key, value, ok)
					return
				}
			}
		}(w)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
	value, ok := caches[0].Get(ctx, prefix+"shared")
	if !ok {
		t.Fatalf("missing shared counter after concurrent increments")
	}
	if fmt.Sprint(value) != fmt.Sprint(workers*perWorker) {
		t.Fatalf("shared counter = %v, want %d", value, workers*perWorker)
	}
}

func TestDatabaseCacheConcurrentIncrementSQLite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "database_cache_load.db")
	first, err := sqlite.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	ctx := context.Background()
	cacheA, err := NewDatabaseCache(ctx, first, "database_cache_load")
	if err != nil {
		t.Fatal(err)
	}
	second, err := sqlite.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	cacheB, err := NewDatabaseCache(ctx, second, "database_cache_load")
	if err != nil {
		t.Fatal(err)
	}
	runConcurrentCacheIncrements(t, ctx, []Cache{cacheA, cacheB}, "sqlite-cross-connection", 16, 50)
}

func TestDatabaseCacheConcurrentIncrementPostgres(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		testenv.Skip(t, "TEST_DATABASE_URL", "set TEST_DATABASE_URL to run PostgreSQL database cache load test")
	}
	ctx := context.Background()
	first, err := postgres.OpenDSN(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	second, err := postgres.OpenDSN(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	table := fmt.Sprintf("foundry_cache_load_%d", time.Now().UnixNano())
	cacheA, err := NewDatabaseCache(ctx, first, table)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Exec(context.Background(), "DROP TABLE IF EXISTS "+first.Dialect().QuoteIdent(table))
	cacheB, err := NewDatabaseCache(ctx, second, table)
	if err != nil {
		t.Fatal(err)
	}
	runConcurrentCacheIncrements(t, ctx, []Cache{cacheA, cacheB}, "pg-cross-instance", 16, 50)
}

func TestRedisCacheIntegrationLoad(t *testing.T) {
	address := os.Getenv("TEST_REDIS_ADDR")
	if address == "" {
		testenv.Skip(t, "TEST_REDIS_ADDR", "set TEST_REDIS_ADDR to run real Redis cache load test")
	}
	ctx := context.Background()
	cache := NewRedisCache(address)
	cache.Prefix = fmt.Sprintf("foundry_redis_load_%d", time.Now().UnixNano())
	runConcurrentCacheIncrements(t, ctx, []Cache{cache}, "redis", 16, 50)
	if err := cache.Delete(ctx, "redis-0"); err != nil {
		t.Fatal(err)
	}
	if cache.Has(ctx, "redis-0") {
		t.Fatal("Redis delete left key")
	}
}

func TestMemcachedCacheIntegrationLoad(t *testing.T) {
	address := os.Getenv("TEST_MEMCACHED_ADDR")
	if address == "" {
		testenv.Skip(t, "TEST_MEMCACHED_ADDR", "set TEST_MEMCACHED_ADDR to run real Memcached cache load test")
	}
	ctx := context.Background()
	cache := NewMemcachedCache(address)
	cache.Prefix = fmt.Sprintf("foundry_memcached_load_%d", time.Now().UnixNano())
	runConcurrentCacheIncrements(t, ctx, []Cache{cache}, "memcached", 16, 50)
	if err := cache.Delete(ctx, "memcached-0"); err != nil {
		t.Fatal(err)
	}
	if cache.Has(ctx, "memcached-0") {
		t.Fatal("Memcached delete left key")
	}
}

func TestDatabaseCacheConcurrentAddSQLite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "database_cache_add.db")
	first, err := sqlite.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	ctx := context.Background()
	cacheA, err := NewDatabaseCache(ctx, first, "database_cache_add")
	if err != nil {
		t.Fatal(err)
	}
	second, err := sqlite.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	cacheB, err := NewDatabaseCache(ctx, second, "database_cache_add")
	if err != nil {
		t.Fatal(err)
	}
	runConcurrentDatabaseCacheAdd(t, ctx, []Cache{cacheA, cacheB})
}

func TestDatabaseCacheConcurrentAddPostgres(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		testenv.Skip(t, "TEST_DATABASE_URL", "set TEST_DATABASE_URL to run PostgreSQL database cache Add load test")
	}
	ctx := context.Background()
	first, err := postgres.OpenDSN(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	second, err := postgres.OpenDSN(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	table := fmt.Sprintf("foundry_cache_add_%d", time.Now().UnixNano())
	cacheA, err := NewDatabaseCache(ctx, first, table)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Exec(context.Background(), "DROP TABLE IF EXISTS "+first.Dialect().QuoteIdent(table))
	cacheB, err := NewDatabaseCache(ctx, second, table)
	if err != nil {
		t.Fatal(err)
	}
	runConcurrentDatabaseCacheAdd(t, ctx, []Cache{cacheA, cacheB})
}

func TestDatabaseCacheConcurrentAddMySQL(t *testing.T) {
	dsn := os.Getenv("TEST_MYSQL_URL")
	if dsn == "" {
		testenv.Skip(t, "TEST_MYSQL_URL", "set TEST_MYSQL_URL to run MySQL/MariaDB database cache Add load test")
	}
	ctx := context.Background()
	first, err := mysql.OpenDSN(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	second, err := mysql.OpenDSN(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	table := fmt.Sprintf("foundry_cache_add_%d", time.Now().UnixNano())
	cacheA, err := NewDatabaseCache(ctx, first, table)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Exec(context.Background(), "DROP TABLE IF EXISTS "+first.Dialect().QuoteIdent(table))
	cacheB, err := NewDatabaseCache(ctx, second, table)
	if err != nil {
		t.Fatal(err)
	}
	runConcurrentDatabaseCacheAdd(t, ctx, []Cache{cacheA, cacheB})
}

func runConcurrentDatabaseCacheAdd(t *testing.T, ctx context.Context, caches []Cache) {
	t.Helper()
	const workers = 16
	var added atomic.Int64
	var failures atomic.Int64
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			cache := caches[i%len(caches)]
			ok, err := cache.Add(ctx, "only-one-winner", i, time.Minute)
			if err != nil {
				failures.Add(1)
				return
			}
			if ok {
				added.Add(1)
			}
		}(i)
	}
	wg.Wait()
	if failures.Load() != 0 || added.Load() != 1 {
		t.Fatalf("concurrent Add winners=%d failures=%d", added.Load(), failures.Load())
	}
}

func TestDatabaseCacheConcurrentIncrementMySQL(t *testing.T) {
	dsn := os.Getenv("TEST_MYSQL_URL")
	if dsn == "" {
		testenv.Skip(t, "TEST_MYSQL_URL", "set TEST_MYSQL_URL to run MySQL/MariaDB database cache load test")
	}
	ctx := context.Background()
	first, err := mysql.OpenDSN(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	second, err := mysql.OpenDSN(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	table := fmt.Sprintf("foundry_cache_load_%d", time.Now().UnixNano())
	cacheA, err := NewDatabaseCache(ctx, first, table)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Exec(context.Background(), "DROP TABLE IF EXISTS "+first.Dialect().QuoteIdent(table))
	cacheB, err := NewDatabaseCache(ctx, second, table)
	if err != nil {
		t.Fatal(err)
	}
	runConcurrentCacheIncrements(t, ctx, []Cache{cacheA, cacheB}, "mysql-cross-instance", 16, 50)
}

func TestRedisCacheIntegrationFeatures(t *testing.T) {
	address := os.Getenv("TEST_REDIS_URL")
	if address == "" {
		address = os.Getenv("TEST_REDIS_ADDR")
	}
	if address == "" {
		testenv.Skip(t, "TEST_REDIS_URL", "set TEST_REDIS_URL or TEST_REDIS_ADDR to run Redis cache tests")
	}
	ctx := context.Background()
	cacheA := NewRedisCache(address)
	cacheB := NewRedisCache(address)
	prefix := fmt.Sprintf("foundry_redis_features_%d", time.Now().UnixNano())
	cacheA.Prefix, cacheB.Prefix = prefix, prefix
	defer cacheA.Close()
	defer cacheB.Close()
	if err := cacheA.Set(ctx, "name", "alice", time.Minute); err != nil {
		t.Fatal(err)
	}
	if value, ok := cacheB.Get(ctx, "name"); !ok || value != "alice" {
		t.Fatalf("shared get = %v, %v", value, ok)
	}
	if err := cacheA.SetMany(ctx, map[string]any{"one": 1, "two": "dos", "three": []byte("tres")}, time.Minute); err != nil {
		t.Fatal(err)
	}
	values, err := cacheB.GetMany(ctx, []string{"one", "two", "three", "missing"})
	if err != nil || len(values) != 3 || values["one"] != 1 || values["two"] != "dos" || string(values["three"].([]byte)) != "tres" {
		t.Fatalf("GetMany = %#v, %v", values, err)
	}
	if err := cacheA.DeleteMany(ctx, []string{"one", "two"}); err != nil {
		t.Fatal(err)
	}
	if cacheB.Has(ctx, "one") || !cacheB.Has(ctx, "three") {
		t.Fatal("DeleteMany did not update shared keys")
	}
	if !cacheA.Touch(ctx, "three", time.Hour) {
		t.Fatal("Touch failed")
	}
	// Fixed-window counters are atomic across independent pools.
	const workers = 16
	const perWorker = 25
	var wg sync.WaitGroup
	var failures atomic.Int64
	for worker := 0; worker < workers; worker++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			backend := cacheA
			if worker%2 == 1 {
				backend = cacheB
			}
			for i := 0; i < perWorker; i++ {
				if _, err := IncrementWindow(ctx, backend, "window", 1, time.Minute); err != nil {
					failures.Add(1)
					return
				}
			}
		}(worker)
	}
	wg.Wait()
	if failures.Load() != 0 {
		t.Fatalf("window increment failures = %d", failures.Load())
	}
	value, ok := cacheA.Get(ctx, "window")
	if !ok || fmt.Sprint(value) != fmt.Sprint(workers*perWorker) {
		t.Fatalf("window = %#v, ok=%v", value, ok)
	}
	// Clear only removes this prefix/version and leaves another app prefix alone.
	if err := cacheA.Set(ctx, "owned", "yes", time.Minute); err != nil {
		t.Fatal(err)
	}
	other := NewRedisCache(address)
	other.Prefix = prefix + "_other"
	defer other.Close()
	if err := other.Set(ctx, "keep", "yes", time.Minute); err != nil {
		t.Fatal(err)
	}
	if err := cacheA.Clear(ctx); err != nil {
		t.Fatal(err)
	}
	if cacheA.Has(ctx, "owned") || cacheA.Has(ctx, "name") {
		t.Fatal("Clear left cache keys behind")
	}
	if !other.Has(ctx, "keep") {
		t.Fatal("Clear deleted another prefix")
	}
	if stats := cacheA.Stats(); len(stats) == 0 {
		t.Fatal("missing Redis client Stats")
	}
}
