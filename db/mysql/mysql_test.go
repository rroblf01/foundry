package mysql

import (
	"context"
	"github.com/rroblf01/foundry/v3/internal/testenv"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

func testPool(t *testing.T) *Pool {
	t.Helper()
	dsn := os.Getenv("TEST_MYSQL_URL")
	if dsn == "" {
		testenv.Skip(t, "TEST_MYSQL_URL", "set TEST_MYSQL_URL to run MySQL/MariaDB tests")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	pool, err := OpenDSN(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = pool.Close() })
	if err := pool.Ping(ctx); err != nil {
		t.Fatal(err)
	}
	return pool
}

func TestDialect(t *testing.T) {
	dialect := Dialect{}
	if dialect.Name() != "mysql" || dialect.Placeholder(3) != "?" || dialect.QuoteIdent("a`b") != "`a``b`" || dialect.SupportsReturning() {
		t.Fatalf("dialect = %+v", dialect)
	}
}

func TestOpenDSNErrors(t *testing.T) {
	if _, err := OpenDSN(context.Background(), "postgres://x"); err == nil {
		t.Fatal("wrong scheme accepted")
	}
	if _, err := OpenDSN(context.Background(), "mysql://user:pass@host:bad/db"); err == nil {
		t.Fatal("invalid port accepted")
	}
	if _, err := Open(context.Background(), Config{}); err == nil {
		t.Fatal("empty user accepted")
	}
}

func TestQueryExecAndScan(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	for _, statement := range []string{
		`DROP TABLE IF EXISTS mysql_items`,
		`CREATE TABLE mysql_items (id BIGINT AUTO_INCREMENT PRIMARY KEY, name VARCHAR(100) NOT NULL, score INT NOT NULL, note TEXT NULL)`,
	} {
		if _, err := pool.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	result, err := pool.Exec(ctx, `INSERT INTO mysql_items (name, score, note) VALUES (?, ?, ?)`, "alice", 10, nil)
	if err != nil {
		t.Fatal(err)
	}
	if result.RowsAffected != 1 || result.LastInsertID == 0 {
		t.Fatalf("result = %+v", result)
	}
	id := result.LastInsertID
	if _, err := pool.Exec(ctx, `INSERT INTO mysql_items (name, score, note) VALUES (?, ?, ?)`, "bob", 20, "hello"); err != nil {
		t.Fatal(err)
	}
	rows, err := pool.Query(ctx, `SELECT id, name, score, note FROM mysql_items ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	if columns := rows.Columns(); len(columns) != 4 || columns[1] != "name" {
		t.Fatalf("columns = %v", columns)
	}
	var names []string
	var ids []int64
	for rows.Next() {
		var gotID int64
		var name, note string
		var score int64
		if err := rows.Scan(&gotID, &name, &score, &note); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, gotID)
		names = append(names, name)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if err := rows.Close(); err != nil {
		t.Fatal(err)
	}
	if len(names) != 2 || names[0] != "alice" || names[1] != "bob" || ids[0] != id {
		t.Fatalf("rows = %v %v", ids, names)
	}

	rows, err = pool.Query(ctx, `SELECT name FROM mysql_items WHERE score > ?`, 15)
	if err != nil {
		t.Fatal(err)
	}
	var single string
	if !rows.Next() {
		t.Fatal("missing filtered row")
	}
	if err := rows.Scan(&single); err != nil {
		t.Fatal(err)
	}
	rows.Close()
	if single != "bob" {
		t.Fatalf("filtered = %q", single)
	}

	rows, err = pool.Query(ctx, `SELECT NULL`)
	if err != nil {
		t.Fatal(err)
	}
	var nullable *string
	if !rows.Next() {
		t.Fatal("missing NULL row")
	}
	if err := rows.Scan(&nullable); err != nil {
		t.Fatal(err)
	}
	rows.Close()
	if nullable != nil {
		t.Fatalf("nullable = %v", nullable)
	}

	if _, err := pool.Query(ctx, `SELECT * FROM missing_table`); err == nil {
		t.Fatal("missing table query succeeded")
	}
	if _, err := pool.Exec(ctx, `INSERT INTO missing_table VALUES (1)`); err == nil {
		t.Fatal("missing table exec succeeded")
	}
}

func TestTransactions(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `DROP TABLE IF EXISTS mysql_tx`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `CREATE TABLE mysql_tx (id BIGINT AUTO_INCREMENT PRIMARY KEY, name VARCHAR(20) NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO mysql_tx (name) VALUES (?)`, "rolled back"); err != nil {
		t.Fatal(err)
	}
	if err := tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	rows, err := pool.Query(ctx, `SELECT COUNT(*) FROM mysql_tx`)
	if err != nil {
		t.Fatal(err)
	}
	rows.Next()
	var count int64
	rows.Scan(&count)
	rows.Close()
	if count != 0 {
		t.Fatalf("rollback left %d rows", count)
	}
	tx, err = pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO mysql_tx (name) VALUES (?)`, "committed"); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	rows, err = pool.Query(ctx, `SELECT name FROM mysql_tx`)
	if err != nil {
		t.Fatal(err)
	}
	rows.Next()
	var name string
	rows.Scan(&name)
	rows.Close()
	if name != "committed" {
		t.Fatalf("name = %q", name)
	}
	if err := tx.Commit(ctx); err == nil {
		t.Fatal("double commit succeeded")
	}
	if _, err := tx.Exec(ctx, `SELECT 1`); err == nil {
		t.Fatal("finished transaction executed")
	}
}

func TestPoolConcurrency(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	var wg sync.WaitGroup
	errors := make(chan error, 20)
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rows, err := pool.Query(ctx, `SELECT ? + ?`, 1, 2)
			if err != nil {
				errors <- err
				return
			}
			defer rows.Close()
			if !rows.Next() {
				errors <- errString("no row")
				return
			}
			var value int64
			if err := rows.Scan(&value); err != nil || value != 3 {
				errors <- errString("wrong value")
			}
		}()
	}
	wg.Wait()
	close(errors)
	for err := range errors {
		t.Fatal(err)
	}
}

type errString string

func (e errString) Error() string { return string(e) }

func TestQuoteValue(t *testing.T) {
	cases := map[any]string{
		nil: "NULL", "a'b": `'a\'b'`, int(3): "3", true: "1", false: "0",
	}
	for input, want := range cases {
		if got := quoteValue(input); got != want {
			t.Errorf("quote %v = %q, want %q", input, got, want)
		}
	}
	if statement := interpolate("SELECT ?, ?", "x", 2); !strings.Contains(statement, "'x'") || !strings.HasSuffix(statement, "2") {
		t.Fatalf("interpolate = %q", statement)
	}
}

func withTLSMode(dsn, mode string) string {
	separator := "?"
	if strings.Contains(dsn, "?") {
		separator = "&"
	}
	return dsn + separator + "tls=" + mode
}

func TestTLSMariaDB(t *testing.T) {
	dsn := os.Getenv("TEST_MYSQL_URL")
	if dsn == "" {
		testenv.Skip(t, "TEST_MYSQL_URL", "set TEST_MYSQL_URL to run MariaDB TLS tests")
	}
	ctx := context.Background()
	pool, err := OpenDSN(ctx, withTLSMode(dsn, "require"))
	if err != nil {
		if strings.Contains(err.Error(), "does not support TLS") {
			t.Skip("MySQL/MariaDB server does not advertise TLS support")
		}
		t.Fatal(err)
	}
	defer pool.Close()
	if err := pool.Ping(ctx); err != nil {
		if strings.Contains(err.Error(), "does not support TLS") {
			t.Skip("MySQL/MariaDB server does not advertise TLS support")
		}
		t.Fatal(err)
	}
	rows, err := pool.Query(ctx, `SELECT 1`)
	if err != nil {
		t.Fatal(err)
	}
	rows.Close()
}

func TestMySQL8CachingSha2(t *testing.T) {
	dsn := os.Getenv("TEST_MYSQL8_URL")
	if dsn == "" {
		testenv.Skip(t, "TEST_MYSQL8_URL", "set TEST_MYSQL8_URL to run MySQL 8 caching_sha2 tests")
	}
	ctx := context.Background()
	for _, mode := range []string{"disable", "require"} {
		t.Run(mode, func(t *testing.T) {
			pool, err := OpenDSN(ctx, withTLSMode(dsn, mode))
			if err != nil {
				t.Fatal(err)
			}
			defer pool.Close()
			if err := pool.Ping(ctx); err != nil {
				t.Fatal(err)
			}
			rows, err := pool.Query(ctx, `SELECT 1`)
			if err != nil {
				t.Fatal(err)
			}
			defer rows.Close()
			if !rows.Next() {
				t.Fatal("no row")
			}
			var value int64
			if err := rows.Scan(&value); err != nil || value != 1 {
				t.Fatalf("value = %d, %v", value, err)
			}
		})
	}
}
