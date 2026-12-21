package jobs

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v3/db/mysql"
	"github.com/rroblf01/foundry/v3/db/postgres"
	"github.com/rroblf01/foundry/v3/internal/testenv"
)

func TestConcurrentWorkersProcessQueueExactlyOnce(t *testing.T) {
	runConcurrentQueueWorkers(t, testQueue(t), 160, 4, 8)
}

func TestConcurrentWorkersPostgres(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		testenv.Skip(t, "TEST_DATABASE_URL", "set TEST_DATABASE_URL to run PostgreSQL job load test")
	}
	ctx := context.Background()
	pool, err := postgres.OpenDSN(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	table := fmt.Sprintf("foundry_jobs_load_%d", time.Now().UnixNano())
	queue := &Queue{DB: pool, Table: table}
	if err := queue.Install(ctx); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_, _ = pool.Exec(context.Background(), "DROP TABLE IF EXISTS "+pool.Dialect().QuoteIdent(table+"_schedules"))
		_, _ = pool.Exec(context.Background(), "DROP TABLE IF EXISTS "+pool.Dialect().QuoteIdent(table))
	}()
	runConcurrentQueueWorkers(t, queue, 160, 4, 8)
}

func TestConcurrentWorkersMySQL(t *testing.T) {
	dsn := os.Getenv("TEST_MYSQL_URL")
	if dsn == "" {
		testenv.Skip(t, "TEST_MYSQL_URL", "set TEST_MYSQL_URL to run MySQL/MariaDB job load test")
	}
	ctx := context.Background()
	pool, err := mysql.OpenDSN(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	table := fmt.Sprintf("foundry_jobs_load_%d", time.Now().UnixNano())
	queue := &Queue{DB: pool, Table: table}
	if err := queue.Install(ctx); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_, _ = pool.Exec(context.Background(), "DROP TABLE IF EXISTS "+pool.Dialect().QuoteIdent(table+"_schedules"))
		_, _ = pool.Exec(context.Background(), "DROP TABLE IF EXISTS "+pool.Dialect().QuoteIdent(table))
	}()
	runConcurrentQueueWorkers(t, queue, 160, 4, 8)
}

func runConcurrentQueueWorkers(t *testing.T, queue *Queue, total, producers, workers int) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var processed atomic.Int64
	var mu sync.Mutex
	seen := make(map[int]int)
	var errMu sync.Mutex
	var errs []error
	recordErr := func(err error) {
		if err == nil {
			return
		}
		errMu.Lock()
		errs = append(errs, err)
		errMu.Unlock()
	}
	worker := NewWorker(queue, map[string]Handler{
		"work": func(_ context.Context, payload []byte) error {
			var id int
			if _, err := fmt.Sscanf(string(payload), "%d", &id); err != nil {
				return err
			}
			mu.Lock()
			seen[id]++
			mu.Unlock()
			processed.Add(1)
			return nil
		},
	})
	worker.PollInterval = 2 * time.Millisecond
	var workerWG sync.WaitGroup
	for i := 0; i < workers; i++ {
		workerWG.Add(1)
		go func() {
			defer workerWG.Done()
			for {
				worked, err := worker.RunOnce(ctx)
				if err != nil {
					if ctx.Err() != nil || errors.Is(err, context.Canceled) {
						return
					}
					recordErr(err)
					return
				}
				if worked {
					continue
				}
				select {
				case <-ctx.Done():
					return
				case <-time.After(2 * time.Millisecond):
				}
			}
		}()
	}
	var producerWG sync.WaitGroup
	for p := 0; p < producers; p++ {
		producerWG.Add(1)
		go func(p int) {
			defer producerWG.Done()
			for j := 0; j < total/producers; j++ {
				id := p*(total/producers) + j
				if _, err := queue.Enqueue(ctx, "work", []byte(fmt.Sprintf("%d", id))); err != nil {
					recordErr(err)
					return
				}
			}
		}(p)
	}
	producerWG.Wait()
	deadline := time.Now().Add(20 * time.Second)
	for processed.Load() < int64(total) && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	cancel()
	workerWG.Wait()
	errMu.Lock()
	if len(errs) > 0 {
		t.Fatalf("worker/enqueue errors: %v", errs)
	}
	errMu.Unlock()
	if processed.Load() != int64(total) {
		t.Fatalf("processed = %d, want %d", processed.Load(), total)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(seen) != total {
		t.Fatalf("unique jobs processed = %d, want %d", len(seen), total)
	}
	for id := 0; id < total; id++ {
		if seen[id] != 1 {
			t.Fatalf("job %d processed %d times", id, seen[id])
		}
	}
}
