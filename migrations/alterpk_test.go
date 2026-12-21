package migrations

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v3/db"
	"github.com/rroblf01/foundry/v3/db/postgres"
	"github.com/rroblf01/foundry/v3/db/sqlite"
	"github.com/rroblf01/foundry/v3/errs"
	"github.com/rroblf01/foundry/v3/internal/testenv"
	"github.com/rroblf01/foundry/v3/orm"
)

func alterPKModel() orm.SchemaModel {
	return orm.SchemaModel{
		Name:       "AlterPK",
		Table:      "alter_pk_items",
		AppLabel:   "alterpk",
		PrimaryKey: []string{"tenant", "code"},
		Fields: []orm.SchemaField{
			{Name: "Tenant", Column: "tenant", Type: "CharField", SQLType: "varchar(20)"},
			{Name: "Code", Column: "code", Type: "CharField", SQLType: "varchar(20)"},
			{Name: "Value", Column: "value", Type: "CharField", SQLType: "varchar(50)"},
		},
	}
}

func TestAlterPrimaryKeyDetectionAndCodegen(t *testing.T) {
	initial := alterPKModel()
	state := NewState()
	operations := Detect([]orm.SchemaModel{initial}, state)
	if len(operations) != 1 {
		t.Fatalf("initial operations = %v", operations)
	}
	if err := state.Apply(operations); err != nil {
		t.Fatal(err)
	}

	changed := initial
	changed.PrimaryKey = []string{"tenant"}
	operations = Detect([]orm.SchemaModel{changed}, state)
	if len(operations) != 1 {
		t.Fatalf("change operations = %v", operations)
	}
	alter, ok := operations[0].(AlterPrimaryKey)
	if !ok || len(alter.PrimaryKey) != 1 || alter.PrimaryKey[0] != "tenant" {
		t.Fatalf("operation = %#v", operations[0])
	}
	if err := state.Apply(operations); err != nil {
		t.Fatal(err)
	}
	if got := Detect([]orm.SchemaModel{changed}, state); len(got) != 0 {
		t.Fatalf("no changes expected, got %v", got)
	}
	source, err := Generate("alterpk", "0002_pk", operations)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(source), `AlterPrimaryKey{Model: "AlterPK", PrimaryKey: []string{"tenant"}}`) {
		t.Errorf("generated source missing AlterPrimaryKey:\n%s", source)
	}
}

func runAlterPrimaryKeySQLite(t *testing.T, connection db.DB, initial orm.SchemaModel) {
	t.Helper()
	ctx := context.Background()
	app := "alterpk_sqlite"
	if _, err := connection.Exec(ctx, "DROP TABLE IF EXISTS "+connection.Dialect().QuoteIdent(initial.Table)); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = connection.Exec(context.Background(), "DROP TABLE IF EXISTS "+connection.Dialect().QuoteIdent(initial.Table))
	})
	if err := ensureRecorder(ctx, connection); err != nil {
		t.Fatal(err)
	}
	_, _ = connection.Exec(ctx, "DELETE FROM foundry_migrations WHERE app = "+connection.Dialect().Placeholder(1), app)
	create := &Migration{App: app, Name: "0001_initial", Operations: []Operation{CreateModel{
		Name: initial.Name, Table: initial.Table, Fields: fieldsFromSchema(initial), PrimaryKey: initial.PrimaryKey,
	}}}
	if _, err := Apply(ctx, connection, []*Migration{create}); err != nil {
		t.Fatalf("create: %v", err)
	}
	alter := &Migration{App: app, Name: "0002_alter", Operations: []Operation{AlterPrimaryKey{
		Model: initial.Name, PrimaryKey: []string{"tenant"},
	}}}
	if _, err := Apply(ctx, connection, []*Migration{create, alter}); err != nil {
		t.Fatalf("alter: %v", err)
	}
	if file, ok := connection.(*sqlite.DB); ok {
		table, _ := file.Table(initial.Table)
		if !strings.Contains(table.SQL, `foundry:PRIMARY KEY=["tenant"]`) {
			t.Fatalf("SQLite primary key not altered: %s", table.SQL)
		}
		if strings.Contains(table.SQL, `"tenant", "code"`) {
			t.Fatalf("SQLite composite primary key was not removed: %s", table.SQL)
		}
		if strings.Contains(table.SQL, "TEXT PRIMARY KEY") {
			t.Fatalf("SQLite text primary key must use an explicit unique index: %s", table.SQL)
		}
	}
}

func TestAlterPrimaryKeySQLite(t *testing.T) {
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "alter_pk.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { connection.Close() })
	runAlterPrimaryKeySQLite(t, connection, alterPKModel())
}

func TestAlterPrimaryKeyPostgres(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		testenv.Skip(t, "TEST_DATABASE_URL", "set TEST_DATABASE_URL to run PostgreSQL migration tests")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	pool, err := postgres.OpenDSN(ctx, dsn)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { pool.Close() })
	initial := alterPKModel()
	initial.Table = "alter_pk_items_pg"
	initial.Name = "AlterPKPostgres"
	if _, err := pool.Exec(ctx, `DROP TABLE IF EXISTS "alter_pk_items_pg"`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DROP TABLE IF EXISTS "alter_pk_items_pg"`)
	})
	if err := ensureRecorder(ctx, pool); err != nil {
		t.Fatal(err)
	}
	_, _ = pool.Exec(ctx, "DELETE FROM foundry_migrations WHERE app = $1", "alterpk_pg")
	create := &Migration{App: "alterpk_pg", Name: "0001_initial", Operations: []Operation{CreateModel{
		Name: initial.Name, Table: initial.Table, Fields: fieldsFromSchema(initial), PrimaryKey: initial.PrimaryKey,
	}}}
	alter := &Migration{App: "alterpk_pg", Name: "0002_alter", Operations: []Operation{AlterPrimaryKey{
		Model: initial.Name, PrimaryKey: []string{"tenant"},
	}}}
	if _, err := Apply(ctx, pool, []*Migration{create, alter}); err != nil {
		t.Fatalf("apply: %v", err)
	}
	insert := `INSERT INTO "alter_pk_items_pg" ("tenant", "code", "value") VALUES ($1, $2, $3)`
	if _, err := pool.Exec(ctx, insert, "acme", "a", "first"); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, insert, "acme", "b", "duplicate tenant"); !errors.Is(err, errs.ErrIntegrity) {
		t.Fatalf("duplicate tenant error = %v", err)
	}
	if _, err := pool.Exec(ctx, insert, "other", "a", "other tenant"); err != nil {
		t.Fatalf("new tenant rejected: %v", err)
	}
}
