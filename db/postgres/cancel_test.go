package postgres

import (
	"context"
	"github.com/rroblf01/foundry/v3/internal/testenv"
	"os"
	"testing"
	"time"
)

func TestCancelRunningQuery(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		testenv.Skip(t, "TEST_DATABASE_URL", "set TEST_DATABASE_URL to run PostgreSQL tests")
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
	observer, err := pool.acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		observer.close()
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
	waitForActiveQuery(t, ctx, observer, pid)
	if err := pool.Cancel(ctx, pid, secret); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(8 * time.Second)
	for {
		select {
		case err := <-done:
			if err == nil {
				t.Fatal("canceled query returned no error")
			}
			return
		default:
		}
		if time.Now().After(deadline) {
			t.Fatal("query was not canceled")
		}
		_ = pool.Cancel(ctx, pid, secret)
		time.Sleep(100 * time.Millisecond)
	}
}

func waitForActiveQuery(t *testing.T, ctx context.Context, observer *conn, pid uint32) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		rows, err := observer.query(ctx,
			`SELECT count(*) FROM pg_stat_activity WHERE pid = $1 AND state = 'active'`, int64(pid))
		if err != nil {
			t.Fatal(err)
		}
		active := int64(0)
		if rows.Next() {
			if err := rows.Scan(&active); err != nil {
				rows.Close()
				t.Fatal(err)
			}
		}
		rows.Close()
		if active > 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("query did not become active")
		}
		time.Sleep(20 * time.Millisecond)
	}
}
