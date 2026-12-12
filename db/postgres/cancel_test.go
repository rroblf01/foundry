package postgres

import (
	"context"
	"os"
	"testing"
	"time"
)

func TestCancelRunningQuery(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set TEST_DATABASE_URL to run PostgreSQL tests")
	}
	cfg, err := ParseDSN(dsn)
	if err != nil {
		t.Fatal(err)
	}
	cfg.MaxOpenConns = 2
	ctx, cancelContext := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancelContext()
	pool, err := Open(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	connection, err := pool.acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		connection.close()
		select {
		case <-pool.slots:
		default:
		}
	}()
	pid, secret := connection.pid, connection.secret
	done := make(chan error, 1)
	go func() {
		_, err := connection.query(context.Background(), `SELECT pg_sleep(10)`)
		done <- err
	}()
	time.Sleep(250 * time.Millisecond)
	if err := pool.Cancel(ctx, pid, secret); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("canceled query returned no error")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("query was not canceled")
	}
}
