package testcase

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/rroblf01/foundry/v3/db"
)

// AssertNumQueries checks how many queries fn runs through the context it
// receives, like Django's assertNumQueries. Transaction control is not counted.
//
//	testcase.AssertNumQueries(t, ctx, 2, func(ctx context.Context) {
//		_, _ = orm.Objects[Post]().PrefetchRelated("Tags").All(ctx)
//	})
func AssertNumQueries(t testing.TB, ctx context.Context, want int, fn func(ctx context.Context)) {
	t.Helper()
	var mu sync.Mutex
	var queries []string
	fn(db.WithObserver(ctx, func(event db.QueryEvent) {
		switch event.Kind {
		case "query", "exec", "select":
			mu.Lock()
			queries = append(queries, event.SQL)
			mu.Unlock()
		}
	}))
	mu.Lock()
	defer mu.Unlock()
	if len(queries) != want {
		t.Errorf("ran %d queries, want %d:\n%s", len(queries), want, strings.Join(queries, "\n"))
	}
}
