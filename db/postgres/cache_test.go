package postgres

import (
	"context"
	"github.com/rroblf01/foundry/v3/internal/testenv"
	"testing"
)

func TestPreparedStatementCache(t *testing.T) {
	dsn := integrationDSN()
	if dsn == "" {
		testenv.Skip(t, "TEST_DATABASE_URL", "set TEST_DATABASE_URL to run PostgreSQL integration tests")
	}
	cfg, err := ParseDSN(dsn)
	if err != nil {
		t.Fatal(err)
	}
	cfg.MaxOpenConns = 1
	cfg.MaxIdleConns = 1
	cfg.StatementCacheSize = 4
	ctx := context.Background()
	pool, err := Open(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()

	for i := 0; i < 5; i++ {
		rows, err := pool.Query(ctx, `SELECT $1::int + 1`, i)
		if err != nil {
			t.Fatal(err)
		}
		var value int64
		if !rows.Next() {
			t.Fatal("no row")
		}
		if err := rows.Scan(&value); err != nil {
			t.Fatal(err)
		}
		rows.Close()
		if value != int64(i+1) {
			t.Fatalf("value = %d", value)
		}
	}
	connection, err := pool.acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(connection.statementCache) != 1 {
		t.Fatalf("cache size = %d", len(connection.statementCache))
	}
	pool.release(connection)

	if _, err := pool.Exec(ctx, `SELECT $1::int + 1`, 9); err != nil {
		t.Fatalf("cached exec: %v", err)
	}
}

func TestPreparedStatementCacheDisabled(t *testing.T) {
	dsn := integrationDSN()
	if dsn == "" {
		testenv.Skip(t, "TEST_DATABASE_URL", "set TEST_DATABASE_URL to run PostgreSQL integration tests")
	}
	cfg, err := ParseDSN(dsn)
	if err != nil {
		t.Fatal(err)
	}
	cfg.MaxOpenConns = 1
	cfg.MaxIdleConns = 1
	cfg.StatementCacheSize = -1
	ctx := context.Background()
	pool, err := Open(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if _, err := pool.Exec(ctx, `SELECT $1::int`, 1); err != nil {
		t.Fatal(err)
	}
	connection, err := pool.acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(connection.statementCache) != 0 {
		t.Fatalf("cache size = %d", len(connection.statementCache))
	}
	pool.release(connection)
}
