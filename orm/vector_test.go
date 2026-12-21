package orm

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v3/db/postgres"
	"github.com/rroblf01/foundry/v3/internal/testenv"
)

type pgVectorDoc struct {
	Model
	Title     string          `foundry:"CharField,max_length=100"`
	Embedding postgres.Vector `foundry:"VectorField"`
}

func (pgVectorDoc) Meta() Meta { return Meta{TableName: "pgvector_docs"} }

func init() { Register[pgVectorDoc]() }

func ensureVectorExtension(t *testing.T) {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	bootstrap, err := postgres.OpenDSN(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer bootstrap.Close()
	if _, err := bootstrap.Exec(ctx, `CREATE EXTENSION IF NOT EXISTS vector`); err != nil {
		testenv.Skip(t, "TEST_DATABASE_URL", "pgvector is unavailable: %v", err)
	}
}

func TestVectorNearestNeighbors(t *testing.T) {
	ensureVectorExtension(t)
	pool := integrationPool(t)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `DROP TABLE IF EXISTS pgvector_docs`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(context.Background(), `DROP TABLE IF EXISTS pgvector_docs`) })
	if _, err := pool.Exec(ctx, `CREATE TABLE pgvector_docs (
		id BIGSERIAL PRIMARY KEY,
		title VARCHAR(100) NOT NULL,
		embedding vector(3) NOT NULL
	)`); err != nil {
		t.Fatal(err)
	}
	for _, doc := range []*pgVectorDoc{
		{Title: "x", Embedding: postgres.Vector{1, 0, 0}},
		{Title: "y", Embedding: postgres.Vector{0, 1, 0}},
		{Title: "diagonal", Embedding: postgres.Vector{0.7, 0.7, 0}},
	} {
		if err := Create(ctx, doc); err != nil {
			t.Fatal(err)
		}
	}

	nearest, err := Objects[pgVectorDoc]().NearestNeighbors("Embedding", []float64{1, 0, 0}, "l2", 2).All(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(nearest) != 2 || nearest[0].Title != "x" {
		t.Fatalf("nearest = %+v", nearest)
	}

	cosine, err := Objects[pgVectorDoc]().NearestNeighbors("Embedding", []float64{1, 0, 0}, "cosine", 1).All(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(cosine) != 1 || cosine[0].Title != "x" {
		t.Fatalf("cosine = %+v", cosine)
	}

	inner, err := Objects[pgVectorDoc]().NearestNeighbors("Embedding", []float64{1, 0, 0}, "inner", 1).All(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(inner) != 1 || inner[0].Title != "x" {
		t.Fatalf("inner = %+v", inner)
	}
}
