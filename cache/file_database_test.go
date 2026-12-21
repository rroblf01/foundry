package cache

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v3/conf"
	"github.com/rroblf01/foundry/v3/db/postgres"
	"github.com/rroblf01/foundry/v3/db/sqlite"
	"github.com/rroblf01/foundry/v3/internal/testenv"
	"github.com/rroblf01/foundry/v3/orm"
)

func TestFileBasedCache(t *testing.T) {
	dir := t.TempDir()
	cache := NewFileBasedCache(dir)
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	cache.now = func() time.Time { return now }
	ctx := context.Background()

	if err := cache.Set(ctx, "name", "alice", -1); err != nil {
		t.Fatal(err)
	}
	if value, ok := cache.Get(ctx, "name"); !ok || value != "alice" {
		t.Fatalf("get = %v, %v", value, ok)
	}
	if added, err := cache.Add(ctx, "name", "bob", 0); err != nil || added {
		t.Fatalf("Add existing = %v, %v", added, err)
	}
	if added, err := cache.Add(ctx, "other", 42, 0); err != nil || !added {
		t.Fatalf("Add missing = %v, %v", added, err)
	}
	if value, ok := cache.Get(ctx, "other"); !ok || value != 42 {
		t.Fatalf("int value = %v, %v", value, ok)
	}
	values, err := cache.GetMany(ctx, []string{"name", "other", "missing"})
	if err != nil || len(values) != 2 {
		t.Fatalf("GetMany = %v, %v", values, err)
	}
	if err := cache.Set(ctx, "short", "value", time.Second); err != nil {
		t.Fatal(err)
	}
	now = now.Add(2 * time.Second)
	if _, ok := cache.Get(ctx, "short"); ok {
		t.Fatal("expired file entry returned")
	}
	if err := cache.Set(ctx, "touch", "value", time.Second); err != nil {
		t.Fatal(err)
	}
	if !cache.Touch(ctx, "touch", time.Hour) {
		t.Fatal("Touch returned false")
	}
	now = now.Add(30 * time.Minute)
	if _, ok := cache.Get(ctx, "touch"); !ok {
		t.Fatal("Touch did not extend expiry")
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
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if !entry.IsDir() && filepath.Ext(entry.Name()) == ".cache" {
			t.Fatalf("cache file left after Clear: %s", entry.Name())
		}
	}
}

func TestDatabaseCacheSQLite(t *testing.T) {
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "cache.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	ctx := context.Background()
	cache, err := NewDatabaseCache(ctx, connection, "cache_entries")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	cache.now = func() time.Time { return now }
	if err := cache.Set(ctx, "name", "alice", -1); err != nil {
		t.Fatal(err)
	}
	if value, ok := cache.Get(ctx, "name"); !ok || value != "alice" {
		t.Fatalf("get = %v, %v", value, ok)
	}
	if added, err := cache.Add(ctx, "name", "bob", 0); err != nil || added {
		t.Fatalf("Add existing = %v, %v", added, err)
	}
	if added, err := cache.Add(ctx, "other", "bob", -1); err != nil || !added {
		t.Fatalf("Add missing = %v, %v", added, err)
	}
	if err := cache.Set(ctx, "short", "value", time.Second); err != nil {
		t.Fatal(err)
	}
	now = now.Add(2 * time.Second)
	if _, ok := cache.Get(ctx, "short"); ok {
		t.Fatal("expired database entry returned")
	}
	if err := cache.Set(ctx, "touch", "value", time.Second); err != nil {
		t.Fatal(err)
	}
	if !cache.Touch(ctx, "touch", time.Hour) {
		t.Fatal("Touch returned false")
	}
	now = now.Add(30 * time.Minute)
	if _, ok := cache.Get(ctx, "touch"); !ok {
		t.Fatal("Touch did not extend expiry")
	}
	values, err := cache.GetMany(ctx, []string{"name", "other", "missing"})
	if err != nil || len(values) != 2 {
		t.Fatalf("GetMany = %v, %v", values, err)
	}
	if err := cache.DeleteMany(ctx, []string{"name", "other"}); err != nil {
		t.Fatal(err)
	}
	if cache.Has(ctx, "name") || cache.Has(ctx, "other") {
		t.Fatal("DeleteMany left entries")
	}
	if err := cache.Clear(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestDatabaseCachePostgres(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		testenv.Skip(t, "TEST_DATABASE_URL", "set TEST_DATABASE_URL to run PostgreSQL cache tests")
	}
	ctx := context.Background()
	pool, err := postgres.OpenDSN(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	cache, err := NewDatabaseCache(ctx, pool, "foundry_cache_test")
	if err != nil {
		t.Fatal(err)
	}
	if err := cache.Clear(ctx); err != nil {
		t.Fatal(err)
	}
	if err := cache.Set(ctx, "pg", "value", 0); err != nil {
		t.Fatal(err)
	}
	if value, ok := cache.Get(ctx, "pg"); !ok || value != "value" {
		t.Fatalf("get = %v, %v", value, ok)
	}
	if err := cache.Delete(ctx, "pg"); err != nil {
		t.Fatal(err)
	}
	if cache.Has(ctx, "pg") {
		t.Fatal("PostgreSQL cache delete failed")
	}
}

func TestFileBackendFromSettings(t *testing.T) {
	dir := t.TempDir()
	backend, err := BackendFromSettings(&conf.Settings{
		CacheBackend: "file", CacheLocation: dir, CachePrefix: "site", CacheVersion: 3,
		CacheTimeout: time.Minute,
	})
	if err != nil {
		t.Fatal(err)
	}
	cache, ok := backend.(*FileBasedCache)
	if !ok || cache.Location != dir || cache.Prefix != "site" || cache.Version != 3 {
		t.Fatalf("cache = %#v", backend)
	}
}

func TestDatabaseBackendFromSettings(t *testing.T) {
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "settings_cache.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	restore := orm.SetDatabase(connection)
	defer restore()
	backend, err := BackendFromSettings(&conf.Settings{
		CacheBackend: "database", CacheTable: "settings_cache",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := backend.(*DatabaseCache); !ok {
		t.Fatalf("backend = %T", backend)
	}
}

func TestFileIncrDecr(t *testing.T) {
	dir := t.TempDir()
	cache := NewFileBasedCache(dir)
	ctx := context.Background()
	if value, err := cache.Incr(ctx, "counter", 2); err != nil || value != 2 {
		t.Fatalf("missing incr = %d, %v", value, err)
	}
	if value, err := cache.Incr(ctx, "counter", 5); err != nil || value != 7 {
		t.Fatalf("incr = %d, %v", value, err)
	}
	if value, err := cache.Decr(ctx, "counter", 3); err != nil || value != 4 {
		t.Fatalf("decr = %d, %v", value, err)
	}
	if err := cache.Set(ctx, "text", "hello", 0); err != nil {
		t.Fatal(err)
	}
	if _, err := cache.Incr(ctx, "text", 1); !errors.Is(err, ErrNotInteger) {
		t.Fatalf("non-integer error = %v", err)
	}
}

func TestDatabaseIncrDecrSQLite(t *testing.T) {
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "incr.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	ctx := context.Background()
	cache, err := NewDatabaseCache(ctx, connection, "incr_entries")
	if err != nil {
		t.Fatal(err)
	}
	if value, err := cache.Incr(ctx, "counter", 2); err != nil || value != 2 {
		t.Fatalf("missing incr = %d, %v", value, err)
	}
	if value, err := cache.Incr(ctx, "counter", 5); err != nil || value != 7 {
		t.Fatalf("incr = %d, %v", value, err)
	}
	if value, err := cache.Decr(ctx, "counter", 3); err != nil || value != 4 {
		t.Fatalf("decr = %d, %v", value, err)
	}
	if err := cache.Set(ctx, "text", "hello", 0); err != nil {
		t.Fatal(err)
	}
	if _, err := cache.Incr(ctx, "text", 1); !errors.Is(err, ErrNotInteger) {
		t.Fatalf("non-integer error = %v", err)
	}
}

func TestDatabaseIncrPostgres(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		testenv.Skip(t, "TEST_DATABASE_URL", "set TEST_DATABASE_URL to run PostgreSQL cache tests")
	}
	ctx := context.Background()
	pool, err := postgres.OpenDSN(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	cache, err := NewDatabaseCache(ctx, pool, "foundry_cache_incr")
	if err != nil {
		t.Fatal(err)
	}
	_ = cache.Clear(ctx)
	if value, err := cache.Incr(ctx, "counter", 4); err != nil || value != 4 {
		t.Fatalf("incr = %d, %v", value, err)
	}
	if value, err := cache.Decr(ctx, "counter", 1); err != nil || value != 3 {
		t.Fatalf("decr = %d, %v", value, err)
	}
}
