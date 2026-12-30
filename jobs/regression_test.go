package jobs

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

func TestLateResultDoesNotReopenFinishedJob(t *testing.T) {
	ctx := context.Background()
	queue := testQueue(t)
	id, err := queue.Enqueue(ctx, "a", nil, MaxAttempts(3))
	if err != nil {
		t.Fatal(err)
	}
	if err := queue.Complete(ctx, id); err != nil {
		t.Fatal(err)
	}
	if err := queue.Fail(ctx, id, errors.New("late"), time.Now()); err != nil {
		t.Fatal(err)
	}
	job, err := queue.Get(ctx, id)
	if err != nil || job.Status != StatusDone || job.Attempts != 0 {
		t.Fatalf("job = %+v, %v", job, err)
	}
}

func TestStaleWorkerCannotOverwriteNewClaim(t *testing.T) {
	for _, handlerErr := range []error{nil, errors.New("late")} {
		ctx := context.Background()
		queue := testQueue(t)
		id, err := queue.Enqueue(ctx, "a", nil, MaxAttempts(3))
		if err != nil {
			t.Fatal(err)
		}
		var reported []error
		worker := NewWorker(queue, map[string]Handler{"a": func(context.Context, []byte) error {
			// The lease expires mid-run and another worker claims the job.
			time.Sleep(2 * time.Millisecond)
			if _, err := queue.RecoverStale(ctx, time.Millisecond); err != nil {
				t.Fatal(err)
			}
			if reserved, err := queue.Reserve(ctx, 1); err != nil || len(reserved) != 1 {
				t.Fatalf("reserve = %v, %v", reserved, err)
			}
			return handlerErr
		}})
		worker.OnError = func(err error) { reported = append(reported, err) }
		if _, err := worker.RunOnce(ctx); err != nil {
			t.Fatal(err)
		}
		job, err := queue.Get(ctx, id)
		if err != nil || job.Status != StatusRunning || job.Attempts != 1 {
			t.Fatalf("job = %+v, %v", job, err)
		}
		if len(reported) == 0 || !errors.Is(reported[0], ErrClaimLost) {
			t.Fatalf("reported = %v", reported)
		}
	}
}

func TestConcurrentRecoveryConsumesOneAttempt(t *testing.T) {
	ctx := context.Background()
	queue := testQueue(t)
	for round := 0; round < 20; round++ {
		id, err := queue.Enqueue(ctx, "a", nil, MaxAttempts(3))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := queue.Reserve(ctx, 1); err != nil {
			t.Fatal(err)
		}
		time.Sleep(3 * time.Millisecond)
		var wg sync.WaitGroup
		for k := 0; k < 8; k++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if _, err := queue.RecoverStale(ctx, 2*time.Millisecond); err != nil {
					t.Error(err)
				}
			}()
		}
		wg.Wait()
		job, err := queue.Get(ctx, id)
		if err != nil || job.Attempts != 1 || job.Status != StatusPending {
			t.Fatalf("job = %+v, %v", job, err)
		}
		if err := queue.Complete(ctx, id); err != nil {
			t.Fatal(err)
		}
	}
}

func TestResultIsRecordedAfterShutdown(t *testing.T) {
	queue := testQueue(t)
	id, err := queue.Enqueue(context.Background(), "a", nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	worker := NewWorker(queue, map[string]Handler{"a": func(context.Context, []byte) error {
		cancel()
		return nil
	}})
	if _, err := worker.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	job, err := queue.Get(context.Background(), id)
	if err != nil || job.Status != StatusDone {
		t.Fatalf("job = %+v, %v", job, err)
	}
}

func TestSubSecondScheduleIsRejected(t *testing.T) {
	queue := testQueue(t)
	if err := queue.AddSchedule(context.Background(), "tick", 500*time.Millisecond, nil, time.Time{}); err == nil {
		t.Fatal("sub-second interval accepted")
	}
}

func TestReserveOrdersByInstant(t *testing.T) {
	ctx := context.Background()
	queue := testQueue(t)
	base := time.Date(2020, 1, 1, 0, 0, 5, 0, time.UTC)
	if _, err := queue.Enqueue(ctx, "later", nil, RunAt(base.Add(500*time.Millisecond))); err != nil {
		t.Fatal(err)
	}
	if _, err := queue.Enqueue(ctx, "earlier", nil, RunAt(base)); err != nil {
		t.Fatal(err)
	}
	reserved, err := queue.Reserve(ctx, 1)
	if err != nil || len(reserved) != 1 || reserved[0].Name != "earlier" {
		t.Fatalf("reserved = %+v, %v", reserved, err)
	}
}

// slowStore makes a renewal overlap with the release of its lease.
type slowStore struct {
	*InMemoryLeaseStore
	renewing chan struct{}
	once     sync.Once
}

func (s *slowStore) Renew(ctx context.Context, name, owner string, token int64, ttl time.Duration) (Lease, bool, error) {
	s.once.Do(func() { close(s.renewing) })
	time.Sleep(20 * time.Millisecond)
	return s.InMemoryLeaseStore.Renew(ctx, name, owner, token, ttl)
}

func (s *slowStore) Release(ctx context.Context, name, owner string, token int64) error {
	err := s.InMemoryLeaseStore.Release(ctx, name, owner, token)
	time.Sleep(50 * time.Millisecond)
	return err
}

func TestReleaseDoesNotReportRacingRenewalAsLost(t *testing.T) {
	store := &slowStore{InMemoryLeaseStore: NewInMemoryLeaseStore(), renewing: make(chan struct{})}
	singleton := &Singleton{Store: store, Name: "x", TTL: time.Second, RenewInterval: 30 * time.Millisecond}
	acquired, err := singleton.Run(context.Background(), func(context.Context, Lease) error {
		<-store.renewing
		return nil
	})
	if !acquired || err != nil {
		t.Fatalf("Run = %v, %v", acquired, err)
	}
}
