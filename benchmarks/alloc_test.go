package benchmarks

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v3/cache"
	"github.com/rroblf01/foundry/v3/contrib/auth"
	"github.com/rroblf01/foundry/v3/orm"
	"github.com/rroblf01/foundry/v3/templates"
)

// TestAllocationBudgets guards against large allocation regressions in the hot
// framework paths. Limits are deliberately generous (roughly 2x measured
// values on the reference machine) so they catch accidental O(rows) or
// per-request allocations without failing on compiler/runtime noise.
func TestAllocationBudgets(t *testing.T) {
	cases := make([]struct {
		name  string
		limit float64
		run   func()
	}, 0, 9)

	engine, data := templateListBenchmark(t)
	var templateOut strings.Builder
	cases = append(cases, struct {
		name  string
		limit float64
		run   func()
	}{"template-list-24-include", 900, func() {
		templateOut.Reset()
		if err := engine.Render(&templateOut, "list.html", data); err != nil {
			t.Fatal(err)
		}
	}})

	detailEngine := templates.New()
	if _, err := detailEngine.Parse("detail.html", `<h1>{{ listing.Title }}</h1><p>{{ listing.Description|truncatechars:40 }}</p>{% for tag in listing.Tags %}<span>{{ tag|lower }}</span>{% endfor %}`); err != nil {
		t.Fatal(err)
	}
	detailData := templates.D{"listing": map[string]any{
		"Title": "Product", "Description": strings.Repeat("description ", 8),
		"Tags": []string{"New", "Sale", "Featured"},
	}}
	cases = append(cases, struct {
		name  string
		limit float64
		run   func()
	}{"template-detail", 250, func() {
		if err := detailEngine.Render(io.Discard, "detail.html", detailData); err != nil {
			t.Fatal(err)
		}
	}})

	anonymous := benchmarkMiddlewareChain()
	anonymousRequest := httptest.NewRequest(http.MethodGet, "http://example.com/catalog/", nil)
	anonymousWriter := &benchResponseWriter{header: make(http.Header)}
	resetWriter := func() {
		for key := range anonymousWriter.header {
			delete(anonymousWriter.header, key)
		}
		anonymousWriter.status = 0
		anonymousWriter.body = 0
	}
	resetWriter()
	anonymous.ServeHTTP(anonymousWriter, anonymousRequest)
	cases = append(cases, struct {
		name  string
		limit float64
		run   func()
	}{"middleware-anonymous-get", 80, func() {
		resetWriter()
		anonymous.ServeHTTP(anonymousWriter, anonymousRequest)
	}})

	cookieRequest := httptest.NewRequest(http.MethodGet, "http://example.com/catalog/", nil)
	cookieRequest.Header.Set("Cookie", "csrftoken=abcdefghijklmnopqrstuvwxyz012345")
	cookieWriter := &benchResponseWriter{header: make(http.Header)}
	resetCookieWriter := func() {
		for key := range cookieWriter.header {
			delete(cookieWriter.header, key)
		}
		cookieWriter.status = 0
		cookieWriter.body = 0
	}
	resetCookieWriter()
	anonymous.ServeHTTP(cookieWriter, cookieRequest)
	cases = append(cases, struct {
		name  string
		limit float64
		run   func()
	}{"middleware-anonymous-get-cookie", 100, func() {
		resetCookieWriter()
		anonymous.ServeHTTP(cookieWriter, cookieRequest)
	}})

	ctx := context.Background()
	locmem := cache.NewLocMemCache("alloc")
	if err := locmem.Set(ctx, "key", "value", time.Minute); err != nil {
		t.Fatal(err)
	}
	cases = append(cases, struct {
		name  string
		limit float64
		run   func()
	}{"cache-locmem-hit", 12, func() {
		if _, ok := locmem.Get(ctx, "key"); !ok {
			t.Fatal("miss")
		}
	}})
	tiered := cache.NewTieredCache(cache.NewLocMemCache("l1"), cache.NewLocMemCache("l2"))
	tiered.Promote = false
	if err := tiered.Set(ctx, "key", "value", time.Minute); err != nil {
		t.Fatal(err)
	}
	cases = append(cases, struct {
		name  string
		limit float64
		run   func()
	}{"cache-tiered-hit", 16, func() {
		if _, ok := tiered.Get(ctx, "key"); !ok {
			t.Fatal("miss")
		}
	}})
	cases = append(cases, struct {
		name  string
		limit float64
		run   func()
	}{"cache-invalidation", 80, func() {
		_ = tiered.Set(ctx, "invalidate", "value", time.Minute)
		_ = tiered.Delete(ctx, "invalidate")
	}})

	ormCtx, _ := benchmarkORMDatabase(t)
	cases = append(cases, struct {
		name  string
		limit float64
		run   func()
	}{"orm-auth-user-scan", 2500, func() {
		users, err := orm.Objects[auth.User]().OrderBy("ID").Limit(100).All(ormCtx)
		if err != nil || len(users) != 100 {
			t.Fatalf("users=%d err=%v", len(users), err)
		}
	}})
	cases = append(cases, struct {
		name  string
		limit float64
		run   func()
	}{"orm-listing-select-related-only", 30000, func() {
		listings, err := orm.Objects[benchListing]().SelectRelated("Category").Only("Title", "Price", "Category").OrderBy("ID").Limit(100).All(ormCtx)
		if err != nil || len(listings) != 100 {
			t.Fatalf("listings=%d err=%v", len(listings), err)
		}
	}})

	for _, item := range cases {
		allocs := testing.AllocsPerRun(5, item.run)
		t.Logf("%s: %.1f allocs/op (limit %.0f)", item.name, allocs, item.limit)
		if allocs > item.limit {
			t.Errorf("%s allocated %.1f allocs/op, budget is %.0f", item.name, allocs, item.limit)
		}
	}
}
