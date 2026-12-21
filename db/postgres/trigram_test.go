package postgres

import (
	"context"
	"github.com/rroblf01/foundry/v3/internal/testenv"
	"os"
	"testing"
	"time"
)

func TestTrigramOperatorsAndIndexPostgres(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		testenv.Skip(t, "TEST_DATABASE_URL", "set TEST_DATABASE_URL to run PostgreSQL tests")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	pool, err := OpenDSN(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if _, err := pool.Exec(ctx, `CREATE EXTENSION IF NOT EXISTS pg_trgm`); err != nil {
		testenv.Skip(t, "TEST_DATABASE_URL", "pg_trgm is unavailable: %v", err)
	}
	const table = "trgm_operator_items"
	_, _ = pool.Exec(ctx, `DROP TABLE IF EXISTS `+table)
	defer func() { _, _ = pool.Exec(context.Background(), `DROP TABLE IF EXISTS `+table) }()
	if _, err := pool.Exec(ctx, `CREATE TABLE `+table+` (id BIGSERIAL PRIMARY KEY, name TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO `+table+` (name) VALUES ('Alice Smith'), ('Alicia Jones'), ('Bob Stone')`); err != nil {
		t.Fatal(err)
	}

	rows, err := pool.Query(ctx, `SELECT name FROM `+table+` WHERE name % $1 ORDER BY name <-> $1`, "alice")
	if err != nil {
		t.Fatal(err)
	}
	if !rows.Next() {
		rows.Close()
		t.Fatal("trigram similarity returned no rows")
	}
	var name string
	if err := rows.Scan(&name); err != nil {
		t.Fatal(err)
	}
	rows.Close()
	if name != "Alice Smith" {
		t.Fatalf("closest name = %q", name)
	}

	rows, err = pool.Query(ctx, `SELECT similarity(name, $1) FROM `+table+` WHERE name = 'Alice Smith'`, "alice")
	if err != nil {
		t.Fatal(err)
	}
	if !rows.Next() {
		rows.Close()
		t.Fatal("similarity returned no rows")
	}
	var score float64
	if err := rows.Scan(&score); err != nil {
		t.Fatal(err)
	}
	rows.Close()
	if score <= 0 {
		t.Fatalf("similarity = %v", score)
	}

	if _, err := pool.Exec(ctx, `CREATE INDEX `+table+`_name_trgm ON `+table+` USING gin (name gin_trgm_ops)`); err != nil {
		t.Fatal(err)
	}
	rows, err = pool.Query(ctx, `SELECT indexname FROM pg_indexes WHERE tablename = $1 AND indexname = $2`, table, table+"_name_trgm")
	if err != nil {
		t.Fatal(err)
	}
	if !rows.Next() {
		rows.Close()
		t.Fatal("GIN index was not created")
	}
	rows.Close()
}
