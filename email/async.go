package email

import (
	"context"
	"errors"
	"sync"
)

// ErrAsyncClosed reports a send to an AsyncBackend that has been closed.
var ErrAsyncClosed = errors.New("email: async backend is closed")

// AsyncBackend queues messages and delivers them in background workers. Send
// returns once the message is queued; Flush waits for the queue to drain and
// Close drains it before stopping the workers.
type AsyncBackend struct {
	backend Backend
	queue   chan *Message
	stop    chan struct{}

	mu      sync.Mutex
	pending int
	idle    chan struct{}
	closed  bool
	errs    []error

	workers  int
	stopOnce sync.Once
	wg       sync.WaitGroup
}

// NewAsyncBackend wraps backend with workers delivery goroutines. A zero or
// negative worker count selects one worker; a negative queue size selects an
// unbuffered queue.
func NewAsyncBackend(backend Backend, workers, queueSize int) (*AsyncBackend, error) {
	if backend == nil {
		return nil, errors.New("email: async backend needs an underlying backend")
	}
	if workers <= 0 {
		workers = 1
	}
	if queueSize < 0 {
		queueSize = 0
	}
	async := &AsyncBackend{
		backend: backend,
		queue:   make(chan *Message, queueSize),
		stop:    make(chan struct{}),
		idle:    make(chan struct{}),
		workers: workers,
	}
	close(async.idle)
	async.wg.Add(workers)
	for i := 0; i < workers; i++ {
		go async.work()
	}
	return async, nil
}

// Send implements Backend. It clones the message, waits for queue space and
// returns without waiting for delivery.
func (b *AsyncBackend) Send(ctx context.Context, message *Message) error {
	if message == nil {
		return errors.New("email: message is nil")
	}
	clone := cloneMessage(message)
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return ErrAsyncClosed
	}
	if b.pending == 0 {
		b.idle = make(chan struct{})
	}
	b.pending++
	b.mu.Unlock()

	select {
	case b.queue <- clone:
		return nil
	case <-ctx.Done():
		b.complete()
		return ctx.Err()
	}
}

// Flush waits until every queued message has been delivered and returns the
// first delivery error collected since the previous Flush. Errors are cleared
// after a successful return.
func (b *AsyncBackend) Flush(ctx context.Context) error {
	b.mu.Lock()
	idle := b.idle
	b.mu.Unlock()
	select {
	case <-idle:
		return b.takeErrors()
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Close stops accepting messages, drains the queue and stops the workers. It
// is idempotent and returns the first pending delivery error.
func (b *AsyncBackend) Close(ctx context.Context) error {
	b.mu.Lock()
	b.closed = true
	idle := b.idle
	b.mu.Unlock()
	select {
	case <-idle:
	case <-ctx.Done():
		return ctx.Err()
	}
	b.stopOnce.Do(func() { close(b.stop) })
	b.wg.Wait()
	return b.takeErrors()
}

// Errors returns a copy of all delivery errors collected so far.
func (b *AsyncBackend) Errors() []error {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]error(nil), b.errs...)
}

// Pending reports how many queued messages have not finished delivery.
func (b *AsyncBackend) Pending() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.pending
}

// Closed reports whether Close has been called.
func (b *AsyncBackend) Closed() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.closed
}

func (b *AsyncBackend) work() {
	defer b.wg.Done()
	for {
		select {
		case message := <-b.queue:
			if err := b.backend.Send(context.Background(), message); err != nil {
				b.mu.Lock()
				b.errs = append(b.errs, err)
				b.mu.Unlock()
			}
			b.complete()
		case <-b.stop:
			return
		}
	}
}

func (b *AsyncBackend) complete() {
	b.mu.Lock()
	b.pending--
	if b.pending == 0 {
		close(b.idle)
	}
	b.mu.Unlock()
}

func (b *AsyncBackend) takeErrors() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.errs) == 0 {
		return nil
	}
	first := b.errs[0]
	b.errs = nil
	return first
}
