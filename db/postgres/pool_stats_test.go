package postgres

import (
	"context"
	"errors"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v3/db"
	"github.com/rroblf01/foundry/v3/errs"
	"github.com/rroblf01/foundry/v3/internal/testenv"
)

func TestPoolStats(t *testing.T) {
	pool := newPool(Config{MaxOpenConns: 1, MaxIdleConns: 1})
	connection := &conn{created: time.Now()}
	pool.slots <- struct{}{}
	pool.idle <- connection

	stats := pool.Stats()
	if stats.MaxOpenConns != 1 || stats.Open != 1 || stats.Idle != 1 || stats.InUse != 0 {
		t.Fatalf("initial stats = %+v", stats)
	}

	held, err := pool.acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	stats = pool.Stats()
	if stats.Idle != 0 || stats.InUse != 1 || stats.AcquireCount != 1 {
		t.Fatalf("checked-out stats = %+v", stats)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if _, err := pool.acquire(ctx); err == nil {
		t.Fatal("acquire beyond the limit unexpectedly succeeded")
	}
	stats = pool.Stats()
	if stats.WaitCount != 1 || stats.WaitDuration <= 0 {
		t.Fatalf("wait stats = %+v", stats)
	}

	pool.release(held)
	stats = pool.Stats()
	if stats.Idle != 1 || stats.InUse != 0 {
		t.Fatalf("released stats = %+v", stats)
	}
}

func TestPoolBackpressureAndTimeout(t *testing.T) {
	pool := newPool(Config{MaxOpenConns: 1, MaxIdleConns: 1, MaxWaiting: 1, AcquireTimeout: 40 * time.Millisecond})
	// Occupy the only connection slot without an idle connection so acquire
	// must wait.
	pool.slots <- struct{}{}
	t.Cleanup(func() {
		select {
		case <-pool.slots:
		default:
		}
	})
	firstErr := make(chan error, 1)
	go func() {
		_, err := pool.acquire(context.Background())
		firstErr <- err
	}()
	deadline := time.Now().Add(time.Second)
	for pool.Stats().Waiting != 1 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if pool.Stats().Waiting != 1 {
		t.Fatalf("waiting = %d, want 1", pool.Stats().Waiting)
	}
	if _, err := pool.acquire(context.Background()); !errors.Is(err, ErrPoolSaturated) || !errors.Is(err, errs.ErrOverloaded) {
		t.Fatalf("second acquire error = %v, want ErrPoolSaturated/ErrOverloaded", err)
	}
	select {
	case err := <-firstErr:
		if !errors.Is(err, ErrPoolTimeout) || !errors.Is(err, errs.ErrOverloaded) {
			t.Fatalf("timed acquire error = %v, want ErrPoolTimeout/ErrOverloaded", err)
		}
	case <-time.After(time.Second):
		t.Fatal("acquire did not time out")
	}
	stats := pool.Stats()
	if stats.Waiting != 0 || stats.PoolTimeouts != 1 || stats.SaturatedCount != 1 || stats.MaxWaiting != 1 {
		t.Fatalf("stats = %+v", stats)
	}
}

func TestPoolIdleReaper(t *testing.T) {
	pool := newPool(Config{MaxOpenConns: 1, MaxIdleConns: 1, IdleTimeout: 15 * time.Millisecond})
	defer pool.Close()
	pool.slots <- struct{}{}
	connection := &conn{idleSince: time.Now().Add(-time.Hour)}
	pool.idle <- connection
	deadline := time.Now().Add(time.Second)
	for len(pool.idle) > 0 || len(pool.slots) > 0 {
		if time.Now().After(deadline) {
			t.Fatalf("idle reaper did not close connection: idle=%d slots=%d", len(pool.idle), len(pool.slots))
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestPreparedStatementModes(t *testing.T) {
	for _, mode := range []string{"", "named"} {
		cfg := Config{User: "u", Database: "d", PreparedStatements: mode}
		if err := cfg.Normalize(); err != nil {
			t.Fatal(err)
		}
		connection := &conn{cfg: cfg}
		if _, cached := connection.statementName("SELECT 1"); cached {
			t.Fatalf("mode %q unexpectedly used a cached statement", cfg.PreparedStatements)
		}
		if connection.cfg.PreparedStatements != "named" {
			t.Fatalf("mode normalized to %q", connection.cfg.PreparedStatements)
		}
	}
	for _, mode := range []string{"unnamed", "disabled", "pgbouncer"} {
		cfg := Config{User: "u", Database: "d", PreparedStatements: mode, StatementCacheSize: 64}
		if err := cfg.Normalize(); err != nil {
			t.Fatal(err)
		}
		connection := &conn{cfg: cfg}
		if name, cached := connection.statementName("SELECT 1"); name != "" || cached {
			t.Fatalf("mode %q returned name=%q cached=%v", mode, name, cached)
		}
	}
	if cfg := (Config{User: "u", Database: "d", PreparedStatements: "bogus"}); cfg.Normalize() == nil {
		t.Fatal("invalid prepared_statements mode accepted")
	}
	cfg, err := ParseDSN("postgres://u@localhost/db?prepared_statements=unnamed&max_waiting=4&acquire_timeout=250ms&idle_timeout=30s")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.PreparedStatements != "unnamed" || cfg.MaxWaiting != 4 || cfg.AcquireTimeout != 250*time.Millisecond || cfg.IdleTimeout != 30*time.Second {
		t.Fatalf("parsed config = %+v", cfg)
	}
}

func TestPreparedStatementsUnnamedIntegration(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		testenv.Skip(t, "TEST_DATABASE_URL", "set TEST_DATABASE_URL to run PostgreSQL prepared-statement mode tests")
	}
	ctx := context.Background()
	for _, mode := range []string{"unnamed", "disabled"} {
		cfg, err := ParseDSN(dsn)
		if err != nil {
			t.Fatal(err)
		}
		cfg.PreparedStatements = mode
		cfg.ApplicationName = "foundry-test-" + mode
		pool, err := Open(ctx, cfg)
		if err != nil {
			t.Fatalf("open %s mode: %v", mode, err)
		}
		rows, err := pool.Query(ctx, `SELECT $1::int + $2::int`, 20, 22)
		if err != nil {
			pool.Close()
			t.Fatalf("%s extended query: %v", mode, err)
		}
		if !rows.Next() {
			pool.Close()
			t.Fatalf("%s returned no row", mode)
		}
		var sum int64
		if err := rows.Scan(&sum); err != nil || sum != 42 {
			rows.Close()
			pool.Close()
			t.Fatalf("%s sum = %d, %v", mode, sum, err)
		}
		rows.Close()
		rawTx, err := pool.Begin(ctx)
		if err != nil {
			pool.Close()
			t.Fatalf("%s begin: %v", mode, err)
		}
		tx := rawTx.(*tx)
		if _, err := tx.Exec(ctx, `CREATE TEMP TABLE foundry_mode_tmp (id int, name text)`); err != nil {
			tx.Rollback(ctx)
			pool.Close()
			t.Fatalf("%s create temp: %v", mode, err)
		}
		if _, err := tx.CopyFrom(ctx, `COPY foundry_mode_tmp (id, name) FROM STDIN`, []byte("1\tcopy\n")); err != nil {
			tx.Rollback(ctx)
			pool.Close()
			t.Fatalf("%s copy: %v", mode, err)
		}
		txRows, err := tx.Query(ctx, `SELECT name FROM foundry_mode_tmp WHERE id = $1`, 1)
		if err != nil {
			tx.Rollback(ctx)
			pool.Close()
			t.Fatalf("%s tx query: %v", mode, err)
		}
		if !txRows.Next() {
			txRows.Close()
			tx.Rollback(ctx)
			pool.Close()
			t.Fatalf("%s tx query returned no row", mode)
		}
		var name string
		if err := txRows.Scan(&name); err != nil || name != "copy" {
			txRows.Close()
			tx.Rollback(ctx)
			pool.Close()
			t.Fatalf("%s tx scan = %q, %v", mode, name, err)
		}
		txRows.Close()
		if err := tx.Commit(ctx); err != nil {
			pool.Close()
			t.Fatalf("%s commit: %v", mode, err)
		}
		if err := pool.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestPoolObserverLifecycleAndWaitIntegration(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		testenv.Skip(t, "TEST_DATABASE_URL", "set TEST_DATABASE_URL to run PostgreSQL observer tests")
	}
	var mu sync.Mutex
	var kinds []string
	var connectionID uint64
	restore := db.SetObserver(func(event db.QueryEvent) {
		mu.Lock()
		defer mu.Unlock()
		if event.Kind == "connect" || event.Kind == "close" {
			kinds = append(kinds, event.Kind)
			if event.ConnectionID != 0 {
				connectionID = event.ConnectionID
			}
		}
	})
	defer restore()
	ctx := context.Background()
	cfg, err := ParseDSN(dsn)
	if err != nil {
		t.Fatal(err)
	}
	cfg.MaxOpenConns = 1
	cfg.MaxIdleConns = 1
	pool, err := Open(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	held, err := pool.acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	tracedCtx, trace := db.WithQueryTrace(ctx)
	done := make(chan error, 1)
	go func() {
		_, err := pool.Exec(tracedCtx, "SELECT 1")
		done <- err
	}()
	// Wait until the exec is queued for the single connection.
	deadline := time.Now().Add(time.Second)
	for pool.Stats().Waiting == 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	pool.release(held)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if trace.PoolWait <= 0 {
		t.Fatalf("trace pool wait = %v", trace.PoolWait)
	}
	if err := pool.Close(); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	sawConnect, sawClose := false, false
	for _, kind := range kinds {
		if kind == "connect" {
			sawConnect = true
		}
		if kind == "close" {
			sawClose = true
		}
	}
	if !sawConnect || !sawClose || connectionID == 0 {
		t.Fatalf("lifecycle events = %v connectionID=%d", kinds, connectionID)
	}
}
