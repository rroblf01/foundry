package channels

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v3/db/postgres"
	"github.com/rroblf01/foundry/v3/internal/testenv"
)

// deliversAfter publishes until the handler hears the message.
func deliversAfter(t *testing.T, broker Broker, received <-chan string, payload string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if err := broker.Publish(context.Background(), "room", []byte(payload)); err != nil {
			t.Log(err)
		}
		select {
		case got := <-received:
			if got == payload {
				return
			}
		case <-time.After(100 * time.Millisecond):
		}
	}
	t.Fatalf("%q was never delivered", payload)
}

func subscribeForReconnect(t *testing.T, broker Broker) <-chan string {
	t.Helper()
	received := make(chan string, 256)
	stop, err := broker.Subscribe(context.Background(), "room", func(payload []byte) {
		select {
		case received <- string(payload):
		default:
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(stop)
	return received
}

func TestRedisBrokerResubscribes(t *testing.T) {
	client := testRedisClient(t)
	broker := NewRedisBroker(client)
	broker.Prefix = fmt.Sprintf("foundry_test_reconnect_%d", time.Now().UnixNano())
	received := subscribeForReconnect(t, broker)
	deliversAfter(t, broker, received, "before")
	if _, err := client.Do(context.Background(), "CLIENT", "KILL", "TYPE", "pubsub"); err != nil {
		t.Fatal(err)
	}
	deliversAfter(t, broker, received, "after")
}

func TestPostgresBrokerListensAgain(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		testenv.Skip(t, "TEST_DATABASE_URL", "set TEST_DATABASE_URL to run PostgreSQL integration tests")
	}
	pool, err := postgres.OpenDSN(context.Background(), url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pool.Close() })
	broker := NewPostgresBroker(pool)
	broker.Prefix = fmt.Sprintf("foundry_reconnect_%d", time.Now().UnixNano())
	received := subscribeForReconnect(t, broker)
	deliversAfter(t, broker, received, "before")
	if _, err := pool.Exec(context.Background(),
		`SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE query LIKE 'LISTEN "' || $1 || '%' AND pid <> pg_backend_pid()`,
		broker.Prefix); err != nil {
		t.Fatal(err)
	}
	deliversAfter(t, broker, received, "after")
}

func TestReplayAfterRestartSendsEverything(t *testing.T) {
	before := NewReplayBuffer(8)
	last := before.Add("room", "e", nil, time.Now())
	time.Sleep(2 * time.Millisecond)
	// The restarted process has already published more events than the old one.
	after := NewReplayBuffer(8)
	for range 3 {
		after.Add("room", "e", nil, time.Now())
	}
	if got := after.Since("room", after.resumeFrom(last)); len(got) != 3 {
		t.Fatalf("replayed %d events, want 3", len(got))
	}
}
