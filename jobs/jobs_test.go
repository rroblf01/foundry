package jobs

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v2/db/postgres"
	"github.com/rroblf01/foundry/v2/db/sqlite"
)

func testQueue(t *testing.T) *Queue {
	t.Helper()
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "jobs.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = connection.Close() })
	queue := NewQueue(connection)
	if err := queue.Install(context.Background()); err != nil {
		t.Fatal(err)
	}
	return queue
}

func TestQueueEnqueueReserveComplete(t *testing.T) {
	queue := testQueue(t)
	ctx := context.Background()
	id, err := queue.Enqueue(ctx, "email", []byte("payload"))
	if err != nil {
		t.Fatal(err)
	}
	if id == 0 {
		t.Fatal("enqueue returned id 0")
	}
	job, err := queue.Get(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if job.Name != "email" || string(job.Payload) != "payload" || job.Status != StatusPending || job.MaxAttempts != 1 {
		t.Fatalf("job = %+v", job)
	}
	reserved, err := queue.Reserve(ctx, 3)
	if err != nil {
		t.Fatal(err)
	}
	if len(reserved) != 1 || reserved[0].ID != id || reserved[0].Status != StatusRunning {
		t.Fatalf("reserved = %+v", reserved)
	}
	if again, err := queue.Reserve(ctx, 3); err != nil || len(again) != 0 {
		t.Fatalf("second reserve = %+v, %v", again, err)
	}
	if err := queue.Complete(ctx, id); err != nil {
		t.Fatal(err)
	}
	job, _ = queue.Get(ctx, id)
	if job.Status != StatusDone {
		t.Fatalf("status = %s", job.Status)
	}
}

func TestQueueRunAtAndRetries(t *testing.T) {
	queue := testQueue(t)
	ctx := context.Background()
	future, err := queue.Enqueue(ctx, "later", nil, RunAt(time.Now().Add(time.Hour)))
	if err != nil {
		t.Fatal(err)
	}
	if reserved, err := queue.Reserve(ctx, 10); err != nil || len(reserved) != 0 {
		t.Fatalf("future job reserved = %+v, %v", reserved, err)
	}
	if _, err := queue.Enqueue(ctx, "missing", nil); err != nil {
		t.Fatal(err)
	}
	_ = future

	id, err := queue.Enqueue(ctx, "flaky", nil, MaxAttempts(2))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := queue.Reserve(ctx, 10); err != nil {
		t.Fatal(err)
	}
	if err := queue.Fail(ctx, id, errors.New("boom"), time.Now()); err != nil {
		t.Fatal(err)
	}
	job, _ := queue.Get(ctx, id)
	if job.Status != StatusPending || job.Attempts != 1 || !strings.Contains(job.LastError, "boom") {
		t.Fatalf("after first failure = %+v", job)
	}
	if err := queue.Fail(ctx, id, errors.New("boom again"), time.Now()); err != nil {
		t.Fatal(err)
	}
	job, _ = queue.Get(ctx, id)
	if job.Status != StatusFailed || job.Attempts != 2 {
		t.Fatalf("after second failure = %+v", job)
	}
}

func TestWorkerRunOnce(t *testing.T) {
	queue := testQueue(t)
	ctx := context.Background()
	var seen string
	worker := NewWorker(queue, map[string]Handler{
		"echo": func(_ context.Context, payload []byte) error {
			seen = string(payload)
			return nil
		},
	})
	if _, err := queue.Enqueue(ctx, "echo", []byte("hello")); err != nil {
		t.Fatal(err)
	}
	worked, err := worker.RunOnce(ctx)
	if err != nil || !worked || seen != "hello" {
		t.Fatalf("worked=%v seen=%q err=%v", worked, seen, err)
	}
	if worked, err := worker.RunOnce(ctx); err != nil || worked {
		t.Fatalf("empty run = %v, %v", worked, err)
	}
}

func TestWorkerRetriesThenFails(t *testing.T) {
	queue := testQueue(t)
	ctx := context.Background()
	attempts := 0
	var reports []error
	worker := NewWorker(queue, map[string]Handler{
		"fail": func(context.Context, []byte) error {
			attempts++
			return errors.New("nope")
		},
	})
	worker.Backoff = func(int) time.Duration { return 0 }
	worker.OnError = func(err error) { reports = append(reports, err) }
	if _, err := queue.Enqueue(ctx, "fail", nil, MaxAttempts(2)); err != nil {
		t.Fatal(err)
	}
	if worked, err := worker.RunOnce(ctx); err != nil || !worked || attempts != 1 {
		t.Fatalf("first run = %v %v %d", worked, err, attempts)
	}
	if worked, err := worker.RunOnce(ctx); err != nil || !worked || attempts != 2 {
		t.Fatalf("second run = %v %v %d", worked, err, attempts)
	}
	if len(reports) != 2 {
		t.Fatalf("reports = %v", reports)
	}
	items, err := queue.DB.Query(ctx, `SELECT status FROM foundry_jobs WHERE name = 'fail'`)
	if err != nil {
		t.Fatal(err)
	}
	defer items.Close()
	if !items.Next() {
		t.Fatal("missing job")
	}
	var status string
	if err := items.Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != string(StatusFailed) {
		t.Fatalf("status = %s", status)
	}
}

func TestWorkerRunStopsWithContext(t *testing.T) {
	queue := testQueue(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	worker := NewWorker(queue, nil)
	if err := worker.Run(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
}

func TestSchedulerRunOnce(t *testing.T) {
	queue := testQueue(t)
	ctx := context.Background()
	start := time.Now().Add(-time.Minute)
	if err := queue.AddSchedule(ctx, "digest", time.Hour, []byte("daily"), start); err != nil {
		t.Fatal(err)
	}
	scheduler := &Scheduler{Queue: queue}
	fired, err := scheduler.RunOnce(ctx)
	if err != nil || fired != 1 {
		t.Fatalf("fired=%d err=%v", fired, err)
	}
	if fired, err := scheduler.RunOnce(ctx); err != nil || fired != 0 {
		t.Fatalf("second fired=%d err=%v", fired, err)
	}
	reserved, err := queue.Reserve(ctx, 10)
	if err != nil || len(reserved) != 1 || string(reserved[0].Payload) != "daily" {
		t.Fatalf("reserved = %+v, %v", reserved, err)
	}
	if err := queue.AddSchedule(ctx, "", time.Hour, nil, start); err == nil {
		t.Fatal("empty schedule name accepted")
	}
	if err := queue.AddSchedule(ctx, "bad", 0, nil, start); err == nil {
		t.Fatal("zero interval accepted")
	}
}

func TestQueuePostgres(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set TEST_DATABASE_URL to run PostgreSQL job tests")
	}
	ctx := context.Background()
	pool, err := postgres.OpenDSN(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	queue := &Queue{DB: pool, Table: "foundry_jobs_test"}
	if err := queue.Install(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `DELETE FROM foundry_jobs_test`); err != nil {
		t.Fatal(err)
	}
	id, err := queue.Enqueue(ctx, "pg", []byte("payload"))
	if err != nil {
		t.Fatal(err)
	}
	reserved, err := queue.Reserve(ctx, 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(reserved) != 1 || reserved[0].ID != id || string(reserved[0].Payload) != "payload" {
		t.Fatalf("reserved = %+v", reserved)
	}
	if err := queue.Complete(ctx, id); err != nil {
		t.Fatal(err)
	}
	job, err := queue.Get(ctx, id)
	if err != nil || job.Status != StatusDone {
		t.Fatalf("job = %+v, %v", job, err)
	}
}
