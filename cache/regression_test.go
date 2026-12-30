package cache

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v3/db/sqlite"
	"github.com/rroblf01/foundry/v3/redis"
)

func testDatabaseBackend(t *testing.T) *DatabaseCache {
	t.Helper()
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "cache.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = connection.Close() })
	c, err := NewDatabaseCache(context.Background(), connection, "")
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestDistinctKeysNeverShareAnEntry(t *testing.T) {
	long := strings.Repeat("k", 300)
	spaced := sanitizeKey("1:john doe")
	keys := []string{"1:john doe", "1:john_doe", "1:john\ndoe", "1:john~doe", spaced, long, sanitizeKey(long)}
	seen := map[string]string{}
	for _, key := range keys {
		stored := sanitizeKey(key)
		if other, ok := seen[stored]; ok {
			t.Fatalf("%q and %q share %q", key, other, stored)
		}
		if len(stored) > maxKeyLength || KeyWarning(stored) != "" {
			t.Fatalf("unsafe storage key %q", stored)
		}
		seen[stored] = key
	}
}

func TestClearIsLimitedToTheNamespaceOrPrefix(t *testing.T) {
	ctx := context.Background()
	redisAddress, _ := startFakeRedis(t)
	backends := map[string]func() Cache{
		"locmem":   func() Cache { return NewLocMemCache("") },
		"file":     func() Cache { return NewFileBasedCache(t.TempDir()) },
		"database": func() Cache { return testDatabaseBackend(t) },
		"redis":    func() Cache { return NewRedisCache(redisAddress) },
		"tiered":   func() Cache { return NewTieredCache(nil, NewLocMemCache("")) },
		"tagged":   func() Cache { return NewTaggedCache(NewLocMemCache("")) },
	}
	for name, build := range backends {
		t.Run(name, func(t *testing.T) {
			shared := build()
			first := NewNamespaceCache(shared, "tenant a")
			second := NewNamespaceCache(shared, "tenant_a")
			for _, c := range []Cache{first, second} {
				if err := c.Set(ctx, "key", 1, time.Hour); err != nil {
					t.Fatal(err)
				}
			}
			if err := second.Clear(ctx); err != nil {
				t.Fatal(err)
			}
			if second.Has(ctx, "key") || !first.Has(ctx, "key") {
				t.Fatalf("after clear: first=%v second=%v", first.Has(ctx, "key"), second.Has(ctx, "key"))
			}
		})
	}
	memcached := NewNamespaceCache(NewMemcachedCache("127.0.0.1:1"), "a")
	if err := memcached.Clear(ctx); !errors.Is(err, ErrClearUnsupported) {
		t.Fatalf("memcached namespace clear = %v", err)
	}

	database := testDatabaseBackend(t)
	a, b := *database, *database
	a.Prefix, b.Prefix = "a", "b"
	dir := t.TempDir()
	fileA, fileB := NewFileBasedCache(dir), NewFileBasedCache(dir)
	fileA.Prefix, fileB.Prefix = "a", "b"
	for name, pair := range map[string][2]Cache{"database": {&a, &b}, "file": {fileA, fileB}} {
		for _, c := range pair {
			if err := c.Set(ctx, "key", 1, time.Hour); err != nil {
				t.Fatal(err)
			}
		}
		if err := pair[0].Clear(ctx); err != nil {
			t.Fatal(err)
		}
		if pair[0].Has(ctx, "key") || !pair[1].Has(ctx, "key") {
			t.Fatalf("%s: prefixes are not isolated", name)
		}
	}
}

func TestFileClearKeepsForeignFiles(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	foreign := []string{"important.txt", "notes.cache", "data.tmp"}
	for _, name := range foreign {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("data"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	c := NewFileBasedCache(dir)
	if err := c.Set(ctx, "key", 1, time.Hour); err != nil {
		t.Fatal(err)
	}
	if err := c.Clear(ctx); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != len(foreign) || c.Has(ctx, "key") {
		t.Fatalf("entries = %v, %v", entries, err)
	}
}

func TestFileCacheSharedDirectory(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	first, second := NewFileBasedCache(dir), NewFileBasedCache(dir)
	if err := first.Set(ctx, "key", make([]byte, 1<<18), time.Hour); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for _, c := range []*FileBasedCache{first, second} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 40; i++ {
				if err := c.Set(ctx, "key", make([]byte, 1<<18), time.Hour); err != nil {
					t.Error(err)
				}
				if !c.Touch(ctx, "key", time.Hour) {
					t.Error("touch lost the key")
				}
				if _, ok := c.Get(ctx, "key"); !ok {
					t.Error("live key missing")
				}
				if _, err := c.Incr(ctx, "counter", 1); err != nil {
					t.Error(err)
				}
			}
		}()
	}
	wg.Wait()
	if value, ok := first.Get(ctx, "counter"); !ok || value != int64(80) {
		t.Fatalf("counter = %v, %v", value, ok)
	}
}

func TestDatabaseConcurrentSet(t *testing.T) {
	ctx := context.Background()
	c := testDatabaseBackend(t)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 25; j++ {
				if err := c.Set(ctx, "key", j, time.Hour); err != nil {
					t.Error(err)
					return
				}
			}
		}()
	}
	wg.Wait()
}

func TestTagInvalidationMissesNothing(t *testing.T) {
	ctx := context.Background()
	local := NewLocMemCache("")
	now := time.Now()
	local.now = func() time.Time { return now }
	tagged := NewTaggedCache(local)
	var wg sync.WaitGroup
	for i := 0; i < 100; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := tagged.SetWithTags(ctx, strconv.Itoa(i), i, time.Hour, "t"); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	// Past the default timeout, which the tag index must not inherit.
	now = now.Add(local.DefaultTimeout + time.Minute)
	if err := tagged.InvalidateTag(ctx, "t"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 100; i++ {
		if local.Has(ctx, strconv.Itoa(i)) {
			t.Fatalf("entry %d survived invalidation", i)
		}
	}
}

func TestPromotionDoesNotOutliveL2(t *testing.T) {
	ctx := context.Background()
	shared := NewLocMemCache("")
	if err := shared.Set(ctx, "session", "v", 30*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	tiered := NewTieredCache(nil, shared)
	if _, ok := tiered.Get(ctx, "session"); !ok {
		t.Fatal("miss")
	}
	time.Sleep(60 * time.Millisecond)
	if _, ok := tiered.Get(ctx, "session"); ok {
		t.Fatal("served after the L2 entry expired")
	}
}

func TestPanickingComputeDoesNotHandWaitersANilSuccess(t *testing.T) {
	ctx := context.Background()
	c := NewLocMemCache("")
	started, release := make(chan struct{}), make(chan struct{})
	go func() {
		defer func() { _ = recover() }()
		_, _ = GetOrSet(ctx, c, "key", 0, func() (any, error) {
			close(started)
			<-release
			panic("boom")
		})
	}()
	<-started
	type result struct {
		value any
		err   error
	}
	results := make(chan result)
	go func() {
		value, err := GetOrSet(ctx, c, "key", 0, func() (any, error) { return "fresh", nil })
		results <- result{value, err}
	}()
	time.Sleep(20 * time.Millisecond)
	close(release)
	got := <-results
	if got.err == nil && got.value != "fresh" {
		t.Fatalf("waiter got %v, %v", got.value, got.err)
	}
}

func TestIncrementAfterSet(t *testing.T) {
	ctx := context.Background()
	redisAddress, _ := startFakeRedis(t)
	memcachedAddress, _ := startFakeMemcached(t)
	remote := NewRedisCache(redisAddress)
	for name, c := range map[string]Cache{
		"redis":     remote,
		"memcached": NewMemcachedCache(memcachedAddress),
		"tiered":    NewTieredCache(nil, remote),
	} {
		key := "n-" + name
		if err := c.Set(ctx, key, 5, time.Hour); err != nil {
			t.Fatal(err)
		}
		if value, ok := c.Get(ctx, key); !ok || value != 5 {
			t.Fatalf("%s: Get before Incr = %#v", name, value)
		}
		if value, err := c.Incr(ctx, key, 2); err != nil || value != 7 {
			t.Fatalf("%s: Incr = %d, %v", name, value, err)
		}
		if value, ok := c.Get(ctx, key); !ok || value != int64(7) {
			t.Fatalf("%s: Get after Incr = %#v", name, value)
		}
		if err := c.Set(ctx, key, "text", time.Hour); err != nil {
			t.Fatal(err)
		}
		if _, err := c.Incr(ctx, key, 1); !errors.Is(err, ErrNotInteger) {
			t.Fatalf("%s: Incr on text = %v", name, err)
		}
	}
}

func TestMemcachedLongTimeoutIsAbsolute(t *testing.T) {
	now := time.Now().Unix()
	if got := memcachedExpiration(60 * 24 * time.Hour); got < now+60*24*3600 {
		t.Fatalf("expiration = %d", got)
	}
	if got := memcachedExpiration(time.Hour); got != 3600 {
		t.Fatalf("expiration = %d", got)
	}
}

// recordingRedis returns a client that acknowledges every command and remembers
// what was published.
func recordingRedis(t *testing.T) (*redis.Client, func() []string) {
	t.Helper()
	var mu sync.Mutex
	var published []string
	client, err := redis.NewClient(redis.Options{Dial: func(context.Context, string, string) (net.Conn, error) {
		local, remote := net.Pipe()
		go func() {
			reader := bufio.NewReader(remote)
			for {
				line, err := reader.ReadString('\n')
				if err != nil {
					return
				}
				count, _ := strconv.Atoi(strings.TrimSpace(line[1:]))
				args := make([]string, count)
				for i := range args {
					header, _ := reader.ReadString('\n')
					size, _ := strconv.Atoi(strings.TrimSpace(header[1:]))
					data := make([]byte, size+2)
					if _, err := io.ReadFull(reader, data); err != nil {
						return
					}
					args[i] = string(data[:size])
				}
				if args[0] == "PUBLISH" {
					mu.Lock()
					published = append(published, args[2])
					mu.Unlock()
				}
				if _, err := remote.Write([]byte(":0\r\n")); err != nil {
					return
				}
			}
		}()
		return local, nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close() })
	return client, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(published)
	}
}

func TestEveryMutationInvalidatesOtherInstances(t *testing.T) {
	ctx := context.Background()
	client, published := recordingRedis(t)
	shared := NewLocMemCache("")
	writer, reader := NewTieredCache(nil, shared), NewTieredCache(nil, shared)
	writer.InvalidationClient = client
	delivered := 0
	deliver := func() {
		for _, payload := range published()[delivered:] {
			reader.invalidate(payload)
			delivered++
		}
	}
	check := func(step string, want any) {
		deliver()
		got, _ := reader.Get(ctx, "ns:n")
		if got != want {
			t.Fatalf("after %s: %#v, want %#v", step, got, want)
		}
	}
	if err := writer.Set(ctx, "ns:n", 1, time.Hour); err != nil {
		t.Fatal(err)
	}
	check("Set", 1)
	if _, err := writer.Incr(ctx, "ns:n", 10); err != nil {
		t.Fatal(err)
	}
	check("Incr", int64(11))
	if _, err := writer.IncrementWindow(ctx, "ns:n", 1, time.Hour); err != nil {
		t.Fatal(err)
	}
	check("IncrementWindow", int64(12))
	before := len(published())
	if !writer.Touch(ctx, "ns:n", time.Hour) || len(published()) != before+1 {
		t.Fatal("Touch was not published")
	}
	if err := NewNamespaceCache(writer, "ns").Clear(ctx); err != nil {
		t.Fatal(err)
	}
	check("namespace Clear", nil)
	if err := writer.Set(ctx, "ns:n", 2, time.Hour); err != nil {
		t.Fatal(err)
	}
	check("Set", 2)
	if err := writer.Clear(ctx); err != nil {
		t.Fatal(err)
	}
	check("Clear", nil)
}
