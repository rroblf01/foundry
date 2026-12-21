package postgres

import (
	"context"
	"fmt"
	"github.com/rroblf01/foundry/v3/internal/testenv"
	"os"
	"testing"
	"time"
)

func TestListenNotify(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		testenv.Skip(t, "TEST_DATABASE_URL", "set TEST_DATABASE_URL to run PostgreSQL tests")
	}
	cfg, err := ParseDSN(dsn)
	if err != nil {
		t.Fatal(err)
	}
	cfg.MaxOpenConns = 4
	cfg.MaxIdleConns = 2
	ctx, cancelContext := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancelContext()
	pool, err := Open(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	channel := fmt.Sprintf("foundry_notify_%d", time.Now().UnixNano())
	payloads := make(chan string, 1)
	cancel, err := pool.Listen(ctx, channel, func(payload string) {
		select {
		case payloads <- payload:
		default:
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	defer cancel()
	deadline := time.Now().Add(8 * time.Second)
	for {
		if err := pool.Notify(ctx, channel, "hello"); err != nil {
			t.Fatal(err)
		}
		select {
		case payload := <-payloads:
			if payload != "hello" {
				t.Fatalf("payload = %q", payload)
			}
			cancel()
			return
		case <-time.After(200 * time.Millisecond):
			if time.Now().After(deadline) {
				t.Fatal("notification was not received")
			}
		}
	}
}
