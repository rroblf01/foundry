package channels

import (
	"context"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v3/db/postgres"
	"github.com/rroblf01/foundry/v3/internal/testenv"
)

func collectBridgeMessages(t *testing.T, subscription *Subscription, expected int) map[string]int {
	t.Helper()
	seen := make(map[string]int, expected)
	total := 0
	timeout := time.After(15 * time.Second)
	for total < expected || len(seen) < expected {
		select {
		case message := <-subscription.Messages():
			total++
			if message.Room != "room" || message.Event != "ev" {
				t.Fatalf("unexpected message: %+v", message)
			}
			key := string(message.Data)
			seen[key]++
			if seen[key] > 1 {
				t.Fatalf("duplicate bridged message %q", key)
			}
			if total > expected {
				t.Fatalf("received %d total messages, want %d", total, expected)
			}
		case <-timeout:
			t.Fatalf("timed out with %d/%d unique bridged messages", len(seen), expected)
		}
	}
	return seen
}

func TestPostgresBrokerTwoInstancesConcurrentMessages(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		testenv.Skip(t, "TEST_DATABASE_URL", "set TEST_DATABASE_URL to run PostgreSQL broker tests")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	poolA, err := postgres.OpenDSN(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer poolA.Close()
	poolB, err := postgres.OpenDSN(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer poolB.Close()
	prefix := fmt.Sprintf("channels_load_%d", time.Now().UnixNano())
	hubA, hubB := NewHub(), NewHub()
	defer hubA.Close()
	defer hubB.Close()
	if _, err := hubA.Connect(ctx, &PostgresBroker{Pool: poolA, Prefix: prefix}, "site"); err != nil {
		t.Fatalf("connect hub A: %v", err)
	}
	if _, err := hubB.Connect(ctx, &PostgresBroker{Pool: poolB, Prefix: prefix}, "site"); err != nil {
		t.Fatalf("connect hub B: %v", err)
	}
	subA := hubA.Subscribe("room", 256)
	defer subA.Close()
	subB := hubB.Subscribe("room", 256)
	defer subB.Close()

	const messages = 60
	var wg sync.WaitGroup
	errCh := make(chan error, messages)
	for i := 0; i < messages; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			hub := hubA
			if i%2 == 1 {
				hub = hubB
			}
			if _, err := hub.PublishContext(ctx, "room", "ev", []byte(fmt.Sprintf("m-%d", i))); err != nil {
				errCh <- err
			}
		}(i)
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatalf("publish: %v", err)
	}
	var resultWG sync.WaitGroup
	resultWG.Add(2)
	go func() { defer resultWG.Done(); collectBridgeMessages(t, subA, messages) }()
	go func() { defer resultWG.Done(); collectBridgeMessages(t, subB, messages) }()
	done := make(chan struct{})
	go func() { resultWG.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		t.Fatal("timed out collecting bridged messages")
	}
}
