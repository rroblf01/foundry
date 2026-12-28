package sessions

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v3/cache"
)

func TestRedisCacheStoreIntegration(t *testing.T) {
	address := strings.TrimSpace(os.Getenv("TEST_REDIS_URL"))
	if address == "" {
		address = strings.TrimSpace(os.Getenv("TEST_REDIS_ADDR"))
	}
	if address == "" {
		t.Skip("set TEST_REDIS_URL or TEST_REDIS_ADDR to run Redis session tests")
	}
	backend := cache.NewRedisCache(address)
	backend.Prefix = fmt.Sprintf("foundry_sessions_%d", time.Now().UnixNano())
	defer backend.Close()
	store := NewCacheStore(backend)
	ctx := context.Background()
	key := "session-key"
	if err := store.Save(ctx, key, map[string]any{"_auth_user_id": "42", "theme": "dark"}); err != nil {
		t.Fatal(err)
	}
	values, found, err := store.Load(ctx, key)
	if err != nil || !found || values["_auth_user_id"] != "42" || values["theme"] != "dark" {
		t.Fatalf("Load = %#v found=%v err=%v", values, found, err)
	}
	if err := store.InvalidateAll(ctx); err != nil {
		t.Fatal(err)
	}
	if _, found, err := store.Load(ctx, key); err != nil || found {
		t.Fatalf("session survived InvalidateAll: found=%v err=%v", found, err)
	}
	if err := store.Save(ctx, key, map[string]any{"other": "value"}); err != nil {
		t.Fatal(err)
	}
	if err := store.Delete(ctx, key); err != nil {
		t.Fatal(err)
	}
	if _, found, err := store.Load(ctx, key); err != nil || found {
		t.Fatalf("deleted session found=%v err=%v", found, err)
	}
}
