package channels

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v3/internal/testenv"
	"github.com/rroblf01/foundry/v3/redis"
)

func testRedisClient(t *testing.T) *redis.Client {
	t.Helper()
	raw := strings.TrimSpace(os.Getenv("TEST_REDIS_URL"))
	if raw == "" {
		raw = strings.TrimSpace(os.Getenv("TEST_REDIS_ADDR"))
	}
	if raw == "" {
		testenv.Skip(t, "TEST_REDIS_ADDR", "set TEST_REDIS_ADDR or TEST_REDIS_URL to run Redis integration tests")
	}
	options := redis.Options{Addr: raw}
	if strings.HasPrefix(raw, "redis://") || strings.HasPrefix(raw, "rediss://") {
		var err error
		options, err = redis.ParseURL(raw)
		if err != nil {
			t.Fatal(err)
		}
	}
	client, err := redis.NewClient(options)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close() })
	return client
}

func TestRedisBrokerIntegration(t *testing.T) {
	client := testRedisClient(t)
	broker := NewRedisBroker(client)
	broker.Prefix = fmt.Sprintf("foundry_test_channels_%d", time.Now().UnixNano())
	topic := "market"

	ctx, cancel := context.WithCancel(context.Background())
	received := make(chan string, 8)
	stop, err := broker.Subscribe(ctx, topic, func(payload []byte) {
		received <- string(payload)
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		stop()
		cancel()
	})
	// Pub/Sub subscriptions are asynchronous: publish until the subscriber
	// receives the message or the deadline expires.
	deadline := time.Now().Add(3 * time.Second)
	for {
		if err := broker.Publish(ctx, topic, []byte("ping")); err != nil {
			t.Fatal(err)
		}
		select {
		case message := <-received:
			if message != "ping" {
				t.Fatalf("message = %q", message)
			}
			return
		case <-time.After(50 * time.Millisecond):
		}
		if time.Now().After(deadline) {
			t.Fatal("RedisBroker.Subscribe did not receive published message")
		}
	}
}
