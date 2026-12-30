package testcase_test

import (
	"sync"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v3/audit"
	"github.com/rroblf01/foundry/v3/cache"
	"github.com/rroblf01/foundry/v3/channels"
	"github.com/rroblf01/foundry/v3/jobs"
	"github.com/rroblf01/foundry/v3/testcase"
)

// The services that keep state in the database work on every backend.
func TestParityServices(t *testing.T) {
	forEachBackend(t, func(t *testing.T, env *testcase.Environment) {
		ctx := env.Ctx
		log := audit.NewLog(env.DB)
		must(t, log.Install(ctx))
		must(t, log.Install(ctx))
		_, err := log.Record(ctx, audit.Entry{Action: "a"})
		must(t, err)
		entries, err := log.List(ctx, audit.Filter{Since: time.Now().Add(-time.Minute)})
		must(t, err)
		if len(entries) != 1 {
			t.Errorf("audit entries: %v", entries)
		}

		store, err := cache.NewDatabaseCache(ctx, env.DB, "live_cache")
		must(t, err)
		var wg sync.WaitGroup
		for i := range 20 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if err := store.Set(ctx, "k", i, time.Minute); err != nil {
					t.Error(err)
				}
			}()
		}
		wg.Wait()
		must(t, store.Set(ctx, "n", 1, time.Minute))
		if n, err := store.Incr(ctx, "n", 2); err != nil || n != 3 {
			t.Errorf("incr: %d %v", n, err)
		}
		must(t, store.Clear(ctx))

		queue := jobs.NewQueue(env.DB)
		must(t, queue.Install(ctx))
		_, err = queue.Enqueue(ctx, "work", []byte(`{"a":1}`))
		must(t, err)
		job, err := queue.Reserve(ctx, 1)
		must(t, err)
		if len(job) != 1 {
			t.Fatalf("reserved: %v", job)
		}
		_, err = queue.RecoverStale(ctx, time.Hour)
		must(t, err)
		must(t, queue.Complete(ctx, job[0].ID))

		presence := channels.NewPostgresPresence(env.DB)
		must(t, presence.Install(ctx))
		must(t, presence.Join(ctx, "tenant_1:a", "u", time.Minute))
		if n, err := presence.CountPrefix(ctx, "tenant_1:"); err != nil || n != 1 {
			t.Errorf("presence count: %d %v", n, err)
		}
	})
}
