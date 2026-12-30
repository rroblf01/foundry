package sessions

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v3/cache"
)

func TestSetExpiry(t *testing.T) {
	manager := NewCookieManager("secret")
	for _, test := range []struct {
		age  time.Duration
		want int
	}{{time.Hour, 3600}, {0, 0}, {-1, int((30 * 24 * time.Hour).Seconds())}} {
		recorder := httptest.NewRecorder()
		manager.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			session := FromContext(r)
			session.Set("a", 1)
			session.SetExpiry(test.age)
		})).ServeHTTP(recorder, httptest.NewRequest("GET", "/", nil))
		cookies := recorder.Result().Cookies()
		if len(cookies) != 1 || cookies[0].MaxAge != test.want {
			t.Errorf("SetExpiry(%v): cookies = %v", test.age, cookies)
		}
	}
}

type ttlCache struct {
	cache.Cache
	ttl time.Duration
}

func (c *ttlCache) Set(ctx context.Context, key string, value any, ttl time.Duration) error {
	c.ttl = ttl
	return c.Cache.Set(ctx, key, value, ttl)
}

func TestServerSideExpiry(t *testing.T) {
	backend := &ttlCache{Cache: cache.NewLocMemCache("expiry")}
	store := NewCacheStore(backend)
	if err := store.Save(context.Background(), "k", map[string]any{expiryKey: int64(60)}); err != nil {
		t.Fatal(err)
	}
	if backend.ttl != time.Minute {
		t.Fatalf("cache entry lives %s, want SetExpiry's minute", backend.ttl)
	}

	codec := &cookieCodec{secret: []byte("secret")}
	expired, err := codec.encode(map[string]any{"a": "b", expiresKey: time.Now().Add(-time.Second).Unix()})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := codec.decode(expired); err == nil {
		t.Fatal("an expired cookie was accepted")
	}
	fresh, err := codec.encode(map[string]any{"a": "b"})
	if err != nil {
		t.Fatal(err)
	}
	values, err := codec.decode(fresh)
	if err != nil || len(values) != 1 || values["a"] != "b" {
		t.Fatalf("decode = %v, %v", values, err)
	}
}
