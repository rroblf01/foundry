package jobs

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"
)

// recordTimeout bounds how long storing a job result may take.
const recordTimeout = 30 * time.Second

// Worker consumes jobs from a Queue and runs registered handlers.
type Worker struct {
	Queue        *Queue
	Handlers     map[string]Handler
	PollInterval time.Duration

	// Backoff computes the retry delay from the attempt number. It defaults
	// to an exponential sequence capped at one hour.
	Backoff func(attempt int) time.Duration

	// OnError receives worker-level errors and handler failures.
	OnError func(error)
}

// NewWorker returns a worker with the given handler registry.
func NewWorker(queue *Queue, handlers map[string]Handler) *Worker {
	return &Worker{Queue: queue, Handlers: handlers, PollInterval: time.Second}
}

// RunOnce reserves and executes at most one job. It reports whether a job was
// processed.
func (w *Worker) RunOnce(ctx context.Context) (bool, error) {
	if w == nil || w.Queue == nil {
		return false, errors.New("jobs: Worker needs a Queue")
	}
	reserved, err := w.Queue.Reserve(ctx, 1)
	if err != nil {
		return false, err
	}
	if len(reserved) == 0 {
		return false, nil
	}
	job := reserved[0]
	handler, ok := w.Handlers[job.Name]
	if !ok {
		handler = func(context.Context, []byte) error {
			return fmt.Errorf("jobs: no handler registered for %q", job.Name)
		}
	}
	stopHeartbeat := w.startHeartbeat(job.ID, job.Attempts)
	handlerErr := handler(ctx, job.Payload)
	stopHeartbeat()
	// Record the outcome even if ctx was cancelled while the handler ran,
	// otherwise finished work would run again after the lease expires.
	recordCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), recordTimeout)
	defer cancel()
	var recorded bool
	if handlerErr != nil {
		delay := w.backoff(job.Attempts + 1)
		recorded, err = w.Queue.recordFailure(recordCtx, job, handlerErr, time.Now().UTC().Add(delay), claim(job.Attempts))
	} else {
		recorded, err = w.Queue.updateStatus(recordCtx, job.ID, StatusDone, "", time.Time{}, claim(job.Attempts))
	}
	if err != nil {
		return true, err
	}
	if !recorded {
		w.report(fmt.Errorf("jobs: %s (%d): %w", job.Name, job.ID, ErrClaimLost))
	}
	if handlerErr != nil {
		w.report(fmt.Errorf("jobs: %s (%d): %w", job.Name, job.ID, handlerErr))
	}
	return true, nil
}

// Run processes jobs until the context is cancelled.
func (w *Worker) Run(ctx context.Context) error {
	if w == nil || w.Queue == nil {
		return errors.New("jobs: Worker needs a Queue")
	}
	poll := w.PollInterval
	if poll <= 0 {
		poll = time.Second
	}
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		worked, err := w.RunOnce(ctx)
		if err != nil {
			w.report(err)
		}
		if worked {
			continue
		}
		timer := time.NewTimer(poll)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
}

// startHeartbeat extends the job lease periodically while a handler runs. It
// returns a stop function that is safe to call more than once.
func (w *Worker) startHeartbeat(id int64, attempts int) func() {
	lease := w.Queue.lease()
	interval := lease / 3
	if interval < 10*time.Millisecond {
		interval = 10 * time.Millisecond
	}
	done := make(chan struct{})
	var once sync.Once
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ticker.C:
				ctx, cancel := context.WithTimeout(context.Background(), interval)
				_ = w.Queue.heartbeat(ctx, id, &attempts)
				cancel()
			}
		}
	}()
	return func() {
		once.Do(func() {
			close(done)
			wg.Wait()
		})
	}
}

func (w *Worker) backoff(attempt int) time.Duration {
	if w.Backoff != nil {
		return w.Backoff(attempt)
	}
	if attempt < 1 {
		attempt = 1
	}
	delay := time.Second
	for i := 1; i < attempt; i++ {
		delay *= 2
		if delay >= time.Hour {
			return time.Hour
		}
	}
	return delay
}

func (w *Worker) report(err error) {
	if err != nil && w.OnError != nil {
		w.OnError(err)
	}
}
