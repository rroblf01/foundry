package email

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

type blockingBackend struct {
	started chan struct{}
	release chan struct{}
	once    sync.Once
}

func (b *blockingBackend) Send(context.Context, *Message) error {
	b.once.Do(func() { close(b.started) })
	<-b.release
	return nil
}

func TestAsyncBackendDeliveryFlushClose(t *testing.T) {
	outbox := &LocmemBackend{}
	async, err := NewAsyncBackend(outbox, 2, 8)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	for i := 0; i < 5; i++ {
		message := &Message{From: "a@example.com", To: []string{"b@example.com"}, Subject: "one", Text: "body"}
		if err := async.Send(ctx, message); err != nil {
			t.Fatal(err)
		}
		message.Subject = "mutated"
	}
	if err := async.Flush(ctx); err != nil {
		t.Fatalf("flush: %v", err)
	}
	if async.Pending() != 0 {
		t.Fatalf("pending = %d", async.Pending())
	}
	messages := outbox.Messages()
	if len(messages) != 5 {
		t.Fatalf("delivered = %d", len(messages))
	}
	for _, message := range messages {
		if message.Subject != "one" {
			t.Fatalf("message was not cloned: %q", message.Subject)
		}
	}
	if err := async.Close(ctx); err != nil {
		t.Fatalf("close: %v", err)
	}
	if !async.Closed() {
		t.Fatal("backend not closed")
	}
	if err := async.Send(ctx, &Message{From: "a@example.com", To: []string{"b@example.com"}, Text: "x"}); !errors.Is(err, ErrAsyncClosed) {
		t.Fatalf("send after close = %v", err)
	}
	if err := async.Close(ctx); err != nil {
		t.Fatalf("second close: %v", err)
	}
}

func TestAsyncBackendErrors(t *testing.T) {
	failing := &countingFailBackend{}
	async, err := NewAsyncBackend(failing, 2, 4)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	for i := 0; i < 3; i++ {
		if err := async.Send(ctx, &Message{From: "a@example.com", To: []string{"b@example.com"}, Text: "x"}); err != nil {
			t.Fatal(err)
		}
	}
	if err := async.Flush(ctx); err == nil {
		t.Fatal("flush hid delivery errors")
	}
	if len(async.Errors()) != 0 {
		t.Fatalf("errors not cleared: %v", async.Errors())
	}
	if err := async.Flush(ctx); err != nil {
		t.Fatalf("second flush = %v", err)
	}
	if err := async.Close(ctx); err != nil {
		t.Fatalf("close = %v", err)
	}
	if failing.count != 3 {
		t.Fatalf("delivery attempts = %d", failing.count)
	}
}

func TestAsyncBackendCloseDrainsQueue(t *testing.T) {
	outbox := &LocmemBackend{}
	async, err := NewAsyncBackend(outbox, 1, 16)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	for i := 0; i < 10; i++ {
		if err := async.Send(ctx, &Message{From: "a@example.com", To: []string{"b@example.com"}, Text: "x"}); err != nil {
			t.Fatal(err)
		}
	}
	if err := async.Close(ctx); err != nil {
		t.Fatalf("close: %v", err)
	}
	if len(outbox.Messages()) != 10 {
		t.Fatalf("close delivered %d messages", len(outbox.Messages()))
	}
}

func TestAsyncBackendContextCancellation(t *testing.T) {
	backend := &blockingBackend{started: make(chan struct{}), release: make(chan struct{})}
	async, err := NewAsyncBackend(backend, 1, 0)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := async.Send(ctx, &Message{From: "a@example.com", To: []string{"b@example.com"}, Text: "first"}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-backend.started:
	case <-time.After(5 * time.Second):
		t.Fatal("worker did not start")
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if err := async.Send(canceled, &Message{From: "a@example.com", To: []string{"b@example.com"}, Text: "second"}); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled send = %v", err)
	}
	close(backend.release)
	if err := async.Flush(ctx); err != nil {
		t.Fatalf("flush: %v", err)
	}
	if async.Pending() != 0 {
		t.Fatalf("pending = %d", async.Pending())
	}
	if err := async.Close(ctx); err != nil {
		t.Fatalf("close: %v", err)
	}
}

func TestAsyncBackendConcurrentSends(t *testing.T) {
	outbox := &LocmemBackend{}
	async, err := NewAsyncBackend(outbox, 4, 8)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	var group sync.WaitGroup
	for i := 0; i < 32; i++ {
		group.Add(1)
		go func() {
			defer group.Done()
			if err := async.Send(ctx, &Message{From: "a@example.com", To: []string{"b@example.com"}, Text: "x"}); err != nil {
				t.Errorf("send: %v", err)
			}
		}()
	}
	group.Wait()
	if err := async.Flush(ctx); err != nil {
		t.Fatalf("flush: %v", err)
	}
	if len(outbox.Messages()) != 32 {
		t.Fatalf("delivered = %d", len(outbox.Messages()))
	}
	if err := async.Close(ctx); err != nil {
		t.Fatalf("close: %v", err)
	}
}

func TestNewAsyncBackendValidation(t *testing.T) {
	if _, err := NewAsyncBackend(nil, 1, 1); err == nil {
		t.Fatal("nil backend accepted")
	}
	outbox := &LocmemBackend{}
	async, err := NewAsyncBackend(outbox, 0, -1)
	if err != nil {
		t.Fatal(err)
	}
	if err := async.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
}

type countingFailBackend struct {
	mu    sync.Mutex
	count int
}

func (b *countingFailBackend) Send(context.Context, *Message) error {
	b.mu.Lock()
	b.count++
	b.mu.Unlock()
	return errors.New("delivery failed")
}
