package testcase

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/rroblf01/foundry/v3/db/postgres"
	"github.com/rroblf01/foundry/v3/internal/testenv"
	"github.com/rroblf01/foundry/v3/orm"
)

type Note struct {
	orm.Model
	Title string `foundry:"CharField,max_length=100"`
	Views int    `foundry:"IntegerField,default=0"`
}

func (Note) Meta() orm.Meta {
	return orm.Meta{TableName: "testcase_notes", AppLabel: "tests"}
}

func init() { orm.Register[Note]() }

const fixtureJSON = `[
	{"model":"tests.Note","pk":10,"fields":{"Title":"Loaded","Views":7}}
]`

func checkEnvironment(t *testing.T, environment *Environment) {
	t.Helper()
	ctx := environment.Ctx
	if _, err := orm.Objects[Note]().Delete(ctx); err != nil {
		t.Fatalf("clear: %v", err)
	}
	if err := orm.Create(ctx, &Note{Title: "first", Views: 1}); err != nil {
		t.Fatalf("create: %v", err)
	}
	count, err := orm.Objects[Note]().Count(ctx)
	if err != nil || count != 1 {
		t.Fatalf("count = %d, %v", count, err)
	}

	environment.LoadFixtureData(t, []byte(fixtureJSON))
	loaded, err := orm.Objects[Note]().Filter("ID", 10).First(ctx)
	if err != nil {
		t.Fatalf("fixture lookup: %v", err)
	}
	if loaded.Title != "Loaded" || loaded.Views != 7 {
		t.Fatalf("fixture = %+v", loaded)
	}

	environment.Transaction(t, func(ctx context.Context) {
		if err := orm.Create(ctx, &Note{Title: "temporary"}); err != nil {
			t.Errorf("transaction create: %v", err)
		}
		count, err := orm.Objects[Note]().Count(ctx)
		if err != nil || count != 3 {
			t.Errorf("transaction count = %d, %v", count, err)
		}
	})
	count, err = orm.Objects[Note]().Count(ctx)
	if err != nil || count != 2 {
		t.Fatalf("count after rollback = %d, %v", count, err)
	}

	func() {
		defer func() {
			if recovered := recover(); recovered != "boom" {
				t.Errorf("panic = %v", recovered)
			}
		}()
		environment.Transaction(t, func(ctx context.Context) {
			if err := orm.Create(ctx, &Note{Title: "rollback"}); err != nil {
				t.Errorf("panic create: %v", err)
			}
			panic("boom")
		})
	}()
	count, err = orm.Objects[Note]().Count(ctx)
	if err != nil || count != 2 {
		t.Fatalf("count after panic rollback = %d, %v", count, err)
	}
}

func TestSQLiteEnvironment(t *testing.T) {
	environment := New(t)
	checkEnvironment(t, environment)
	if environment.Schema != "" {
		t.Errorf("SQLite environment has schema %q", environment.Schema)
	}
}

func TestLoadFixtures(t *testing.T) {
	environment := New(t)
	path := filepath.Join(t.TempDir(), "notes.json")
	if err := os.WriteFile(path, []byte(fixtureJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	environment.LoadFixtures(t, path)
	loaded, err := orm.Objects[Note]().Filter("ID", 10).First(environment.Ctx)
	if err != nil || loaded.Title != "Loaded" {
		t.Fatalf("loaded = %+v, %v", loaded, err)
	}
}

func TestExplicitMigrationsAndSchemaOptions(t *testing.T) {
	models := []orm.SchemaModel{}
	for _, model := range orm.Schema() {
		if model.Name == "Note" {
			models = append(models, model)
		}
	}
	if len(models) != 1 {
		t.Fatalf("Note schema = %d", len(models))
	}
	environment := New(t, WithModels(models...))
	if err := orm.Create(environment.Ctx, &Note{Title: "partial"}); err != nil {
		t.Fatal(err)
	}
	count, err := orm.Objects[Note]().Count(environment.Ctx)
	if err != nil || count != 1 {
		t.Fatalf("count = %d, %v", count, err)
	}

	empty := New(t, WithoutSchema())
	if _, err := orm.Objects[Note]().Count(empty.Ctx); err == nil {
		t.Fatal("querying a missing table succeeded")
	}
}

func TestPostgresEnvironment(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		testenv.Skip(t, "TEST_DATABASE_URL", "set TEST_DATABASE_URL to run PostgreSQL testcase environments")
	}
	first := New(t, WithPostgres(dsn))
	second := New(t, WithPostgres(dsn))
	if first.Schema == "" || second.Schema == "" || first.Schema == second.Schema {
		t.Fatalf("schemas = %q, %q", first.Schema, second.Schema)
	}
	if err := orm.Create(first.Ctx, &Note{Title: "first"}); err != nil {
		t.Fatal(err)
	}
	count, err := orm.Objects[Note]().Count(second.Ctx)
	if err != nil || count != 0 {
		t.Fatalf("second schema saw %d rows, %v", count, err)
	}
	checkEnvironment(t, first)
}

func TestPostgresSchemaCleanup(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		testenv.Skip(t, "TEST_DATABASE_URL", "set TEST_DATABASE_URL to run PostgreSQL testcase environments")
	}
	var schema string
	t.Run("environment", func(t *testing.T) {
		environment := New(t, WithPostgres(dsn))
		schema = environment.Schema
		if err := orm.Create(environment.Ctx, &Note{Title: "temporary"}); err != nil {
			t.Fatal(err)
		}
	})
	pool, err := postgres.OpenDSN(context.Background(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	rows, err := pool.Query(context.Background(),
		"SELECT count(*) FROM pg_namespace WHERE nspname = "+pool.Dialect().Placeholder(1), schema)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	if !rows.Next() {
		t.Fatal("no count row")
	}
	var count int64
	if err := rows.Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("schema %s survived cleanup", schema)
	}
}

func TestPostgresFromEnvFallsBackToSQLite(t *testing.T) {
	environment := New(t, WithPostgresFromEnv())
	if environment.DB == nil {
		t.Fatal("no database")
	}
}
