package postgres

import (
	"context"
	"errors"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v3/errs"
	"github.com/rroblf01/foundry/v3/internal/testenv"
)

// integrationDSN returns the DSN of the disposable PostgreSQL instance used by
// the integration tests, or an empty string when they are not enabled.
func integrationDSN() string {
	return os.Getenv("TEST_DATABASE_URL")
}

func requireDB(t *testing.T) *Pool {
	t.Helper()
	dsn := integrationDSN()
	if dsn == "" {
		testenv.Skip(t, "TEST_DATABASE_URL", "set TEST_DATABASE_URL to run PostgreSQL integration tests")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	pool, err := OpenDSN(ctx, dsn)
	if err != nil {
		t.Fatalf("OpenDSN: %v", err)
	}
	t.Cleanup(func() { pool.Close() })
	return pool
}

func TestIntegrationCRUD(t *testing.T) {
	pool := requireDB(t)
	ctx := context.Background()

	if _, err := pool.Exec(ctx, `DROP TABLE IF EXISTS foundry_it_users`); err != nil {
		t.Fatalf("drop: %v", err)
	}
	_, err := pool.Exec(ctx, `CREATE TABLE foundry_it_users (
		id BIGSERIAL PRIMARY KEY,
		name TEXT NOT NULL UNIQUE,
		age INTEGER,
		active BOOLEAN NOT NULL DEFAULT true,
		score NUMERIC(10,2),
		meta JSONB,
		payload BYTEA,
		created TIMESTAMPTZ NOT NULL DEFAULT now()
	)`)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	defer pool.Exec(context.Background(), `DROP TABLE IF EXISTS foundry_it_users`)

	rows, err := pool.Query(ctx,
		`INSERT INTO foundry_it_users (name, age, score, meta, payload) VALUES ($1, $2, $3, $4, $5) RETURNING id, created`,
		"alice", 30, "9.50", `{"plan":"pro"}`, []byte{0x01, 0x02})
	if err != nil {
		t.Fatalf("insert: %v", err)
	}
	var id int64
	var created time.Time
	if !rows.Next() {
		t.Fatal("insert returned no row")
	}
	if err := rows.Scan(&id, &created); err != nil {
		t.Fatalf("scan returning: %v", err)
	}
	rows.Close()
	if id == 0 || created.IsZero() {
		t.Fatalf("RETURNING id=%d created=%v", id, created)
	}

	// NULL handling and multiple column types.
	if _, err := pool.Exec(ctx, `INSERT INTO foundry_it_users (name, age) VALUES ($1, NULL)`, "bob"); err != nil {
		t.Fatalf("insert bob: %v", err)
	}

	result, err := pool.Query(ctx,
		`SELECT id, name, age, active, score, meta, payload, created FROM foundry_it_users ORDER BY id`)
	if err != nil {
		t.Fatalf("select: %v", err)
	}
	defer result.Close()

	names := result.Columns()
	if len(names) != 8 || names[1] != "name" {
		t.Fatalf("columns = %v", names)
	}

	type user struct {
		ID      int64
		Name    string
		Age     *int
		Active  bool
		Score   *string
		Meta    *string
		Payload []byte
		Created time.Time
	}
	var users []user
	for result.Next() {
		var u user
		if err := result.Scan(&u.ID, &u.Name, &u.Age, &u.Active, &u.Score, &u.Meta, &u.Payload, &u.Created); err != nil {
			t.Fatalf("scan: %v", err)
		}
		users = append(users, u)
	}
	if err := result.Err(); err != nil {
		t.Fatalf("rows error: %v", err)
	}
	if len(users) != 2 {
		t.Fatalf("users = %d, want 2", len(users))
	}
	if users[0].Name != "alice" || users[0].Age == nil || *users[0].Age != 30 {
		t.Errorf("alice = %+v", users[0])
	}
	if users[0].Score == nil || *users[0].Score != "9.50" {
		t.Errorf("score = %v", users[0].Score)
	}
	if users[0].Meta == nil || *users[0].Meta != `{"plan": "pro"}` {
		t.Errorf("meta = %v", users[0].Meta)
	}
	if len(users[0].Payload) != 2 || users[0].Payload[0] != 0x01 {
		t.Errorf("payload = %v", users[0].Payload)
	}
	if users[1].Age != nil || users[1].Score != nil {
		t.Errorf("bob NULLs = %+v", users[1])
	}

	// Unique violation maps to ErrIntegrity.
	if _, err := pool.Exec(ctx, `INSERT INTO foundry_it_users (name) VALUES ($1)`, "alice"); !errors.Is(err, errs.ErrIntegrity) {
		t.Fatalf("duplicate insert error = %v, want ErrIntegrity", err)
	}

	// The connection survives a SQL error.
	if err := pool.Ping(ctx); err != nil {
		t.Fatalf("ping after error: %v", err)
	}

	res, err := pool.Exec(ctx, `UPDATE foundry_it_users SET active = false WHERE name = $1`, "bob")
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if res.RowsAffected != 1 {
		t.Errorf("update affected %d rows, want 1", res.RowsAffected)
	}
	res, err = pool.Exec(ctx, `DELETE FROM foundry_it_users WHERE name = $1`, "bob")
	if err != nil || res.RowsAffected != 1 {
		t.Fatalf("delete = %v, affected %d", err, res.RowsAffected)
	}
}

func TestIntegrationTransactions(t *testing.T) {
	pool := requireDB(t)
	ctx := context.Background()

	if _, err := pool.Exec(ctx, `DROP TABLE IF EXISTS foundry_it_tx`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `CREATE TABLE foundry_it_tx (id BIGSERIAL PRIMARY KEY, name TEXT NOT NULL UNIQUE)`); err != nil {
		t.Fatal(err)
	}
	defer pool.Exec(context.Background(), `DROP TABLE IF EXISTS foundry_it_tx`)

	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO foundry_it_tx (name) VALUES ($1)`, "rolled-back"); err != nil {
		t.Fatalf("insert in tx: %v", err)
	}
	if err := tx.Rollback(ctx); err != nil {
		t.Fatalf("rollback: %v", err)
	}
	if err := tx.Rollback(ctx); err == nil {
		t.Fatal("double rollback succeeded")
	}

	var count int64
	if err := countRows(pool, "foundry_it_tx", &count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("count after rollback = %d, want 0", count)
	}

	tx, err = pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO foundry_it_tx (name) VALUES ($1)`, "kept"); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `SAVEPOINT before_dup`); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO foundry_it_tx (name) VALUES ($1)`, "kept"); err == nil {
		t.Fatal("duplicate insert succeeded inside a savepoint")
	}
	if _, err := tx.Exec(ctx, `ROLLBACK TO SAVEPOINT before_dup`); err != nil {
		t.Fatalf("rollback to savepoint: %v", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO foundry_it_tx (name) VALUES ($1)`, "second"); err != nil {
		t.Fatalf("insert after savepoint: %v", err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("commit: %v", err)
	}
	if err := countRows(pool, "foundry_it_tx", &count); err != nil {
		t.Fatal(err)
	}
	if count != 2 {
		t.Fatalf("count after commit = %d, want 2", count)
	}
}

func countRows(pool *Pool, table string, out *int64) error {
	rows, err := pool.Query(context.Background(), `SELECT count(*) FROM `+table)
	if err != nil {
		return err
	}
	defer rows.Close()
	if !rows.Next() {
		return errors.New("count returned no rows")
	}
	return rows.Scan(out)
}

func TestIntegrationConcurrency(t *testing.T) {
	pool := requireDB(t)
	ctx := context.Background()

	var wg sync.WaitGroup
	errsCh := make(chan error, 32)
	for worker := 0; worker < 8; worker++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			for i := 0; i < 20; i++ {
				rows, err := pool.Query(ctx, `SELECT $1::int + $2::int`, n, i)
				if err != nil {
					errsCh <- err
					return
				}
				var sum int
				if rows.Next() {
					err = rows.Scan(&sum)
				}
				rows.Close()
				if err != nil {
					errsCh <- err
					return
				}
				if sum != n+i {
					errsCh <- errors.New("unexpected sum")
					return
				}
			}
		}(worker)
	}
	wg.Wait()
	close(errsCh)
	for err := range errsCh {
		t.Fatalf("concurrent query: %v", err)
	}
}

func TestIntegrationContextCancel(t *testing.T) {
	pool := requireDB(t)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := pool.Query(ctx, `SELECT 1`); err == nil {
		t.Fatal("query with a cancelled context succeeded")
	}
	if err := pool.Ping(context.Background()); err != nil {
		t.Fatalf("pool unusable after cancellation: %v", err)
	}
}

func TestIntegrationClose(t *testing.T) {
	pool := requireDB(t)
	if err := pool.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	if _, err := pool.Query(context.Background(), `SELECT 1`); !errors.Is(err, ErrClosed) {
		t.Fatalf("query after close = %v, want ErrClosed", err)
	}
}
