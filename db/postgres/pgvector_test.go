package postgres

import (
	"context"
	"github.com/rroblf01/foundry/v3/internal/testenv"
	"os"
	"testing"
	"time"
)

func requireVector(t *testing.T, dsn string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	bootstrap, err := OpenDSN(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer bootstrap.Close()
	if _, err := bootstrap.Exec(ctx, `CREATE EXTENSION IF NOT EXISTS vector`); err != nil {
		testenv.Skip(t, "TEST_DATABASE_URL", "pgvector is unavailable: %v", err)
	}
}

func TestVectorOperatorsAndIndexPostgres(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		testenv.Skip(t, "TEST_DATABASE_URL", "set TEST_DATABASE_URL to run PostgreSQL tests")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	requireVector(t, dsn)
	pool, err := OpenDSN(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	const table = "vector_operator_items"
	_, _ = pool.Exec(ctx, `DROP TABLE IF EXISTS `+table)
	defer func() { _, _ = pool.Exec(context.Background(), `DROP TABLE IF EXISTS `+table) }()
	if _, err := pool.Exec(ctx, `CREATE TABLE `+table+` (id BIGSERIAL PRIMARY KEY, name TEXT, embedding vector(3) NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	rows := []struct {
		name string
		v    Vector
	}{
		{"x", Vector{1, 0, 0}},
		{"y", Vector{0, 1, 0}},
		{"diagonal", Vector{0.7, 0.7, 0}},
	}
	for _, row := range rows {
		if _, err := pool.Exec(ctx, `INSERT INTO `+table+` (name, embedding) VALUES ($1, $2)`, row.name, row.v); err != nil {
			t.Fatal(err)
		}
	}

	for _, test := range []struct {
		metric string
		want   string
	}{
		{"<->", "x"},
		{"<=>", "x"},
		{"<#>", "x"},
	} {
		query := `SELECT name FROM ` + table + ` ORDER BY embedding ` + test.metric + ` $1 LIMIT 1`
		result, err := pool.Query(ctx, query, Vector{1, 0, 0})
		if err != nil {
			t.Fatalf("%s: %v", test.metric, err)
		}
		if !result.Next() {
			result.Close()
			t.Fatalf("%s: no rows", test.metric)
		}
		var name string
		if err := result.Scan(&name); err != nil {
			result.Close()
			t.Fatal(err)
		}
		result.Close()
		if name != test.want {
			t.Errorf("%s closest = %q, want %q", test.metric, name, test.want)
		}
	}

	if _, err := pool.Exec(ctx, `CREATE INDEX `+table+`_embedding_hnsw ON `+table+` USING hnsw (embedding vector_l2_ops)`); err != nil {
		t.Fatal(err)
	}
	result, err := pool.Query(ctx, `SELECT indexname FROM pg_indexes WHERE tablename = $1 AND indexname = $2`, table, table+"_embedding_hnsw")
	if err != nil {
		t.Fatal(err)
	}
	if !result.Next() {
		result.Close()
		t.Fatal("HNSW index was not created")
	}
	result.Close()
}
