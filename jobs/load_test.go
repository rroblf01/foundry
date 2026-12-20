package jobs

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestConcurrentWorkersProcessQueueExactlyOnce(t *testing.T) {
	queue := testQueue(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	const (
		total     = 160
		producers = 4
		workers   = 8
	)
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
	for processed.Load() < total && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	cancel()
	workerWG.Wait()
	errMu.Lock()
	if len(errs) > 0 {
		t.Fatalf("worker/enqueue errors: %v", errs)
	}
	errMu.Unlock()
	if processed.Load() != total {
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
