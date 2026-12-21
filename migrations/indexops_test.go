package migrations

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v3/db"
	"github.com/rroblf01/foundry/v3/db/postgres"
	"github.com/rroblf01/foundry/v3/db/sqlite"
	"github.com/rroblf01/foundry/v3/internal/testenv"
	"github.com/rroblf01/foundry/v3/orm"
)

func indexExists(t *testing.T, connection db.DB, table, name string) bool {
	t.Helper()
	if file, ok := connection.(*sqlite.DB); ok {
		found := false
		if err := file.ScanRoot(1, func(_ int64, values []any) error {
			if len(values) >= 3 && values[0] == "index" && values[1] == name && values[2] == table {
				found = true
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		return found
	}
	rows, err := connection.Query(context.Background(),
		"SELECT indexname FROM pg_indexes WHERE tablename = $1 AND indexname = $2", table, name)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	return rows.Next()
}

func runIndexOpsScenario(t *testing.T, connection db.DB, app, table string) {
	t.Helper()
	ctx := context.Background()
	restore := orm.SetDatabase(connection)
	t.Cleanup(restore)
	model := constraintModel("IndexOps"+strings.Title(app), table)
	newTable := table + "_renamed"
	if _, err := connection.Exec(ctx, "DROP TABLE IF EXISTS "+connection.Dialect().QuoteIdent(table)); err != nil {
		t.Fatal(err)
	}
	_, _ = connection.Exec(ctx, "DROP TABLE IF EXISTS "+connection.Dialect().QuoteIdent(newTable))
	t.Cleanup(func() {
		_, _ = connection.Exec(context.Background(), "DROP TABLE IF EXISTS "+connection.Dialect().QuoteIdent(newTable))
		_, _ = connection.Exec(context.Background(), "DROP TABLE IF EXISTS "+connection.Dialect().QuoteIdent(table))
	})
	if err := ensureRecorder(ctx, connection); err != nil {
		t.Fatal(err)
	}
	_, _ = connection.Exec(ctx, "DELETE FROM foundry_migrations WHERE app = "+connection.Dialect().Placeholder(1), app)

	operations := []Operation{
		CreateModel{Name: model.Name, Table: model.Table, Fields: fieldsFromSchema(model)},
		AddIndex{Model: model.Name, Index: IndexDef{Name: table + "_value_idx", Fields: []string{"value"}}},
		RenameIndex{Model: model.Name, OldName: table + "_value_idx", NewName: table + "_value_renamed_idx"},
		RemoveIndex{Model: model.Name, Name: table + "_value_renamed_idx"},
		AlterModelTable{Model: model.Name, Table: newTable},
		AlterModelOptions{Model: model.Name, Options: map[string]any{"verbose_name": "Indexed"}},
		SeparateDatabaseAndState{
			DatabaseOperations: []Operation{CreateIndex{Table: newTable, Name: newTable + "_sep_idx", Fields: []string{"value"}}},
			StateOperations:    []Operation{AddIndex{Model: model.Name, Index: IndexDef{Name: newTable + "_sep_idx", Fields: []string{"value"}}}},
		},
	}
	migrations := make([]*Migration, 0, len(operations))
	for i, operation := range operations {
		name := strings.ReplaceAll(model.Name, " ", "") + "_" + string(rune('a'+i))
		migrations = append(migrations, &Migration{App: app, Name: name, Operations: []Operation{operation}})
	}
	if _, err := Apply(ctx, connection, migrations); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if !tableExists(t, connection, newTable) || tableExists(t, connection, table) {
		t.Fatalf("table rename failed (old=%v new=%v)", tableExists(t, connection, table), tableExists(t, connection, newTable))
	}
	if !indexExists(t, connection, newTable, newTable+"_sep_idx") {
		t.Fatalf("separate database operation did not create index")
	}
	var state *State
	// Replay the same migrations to inspect the resulting state.
	state = NewState()
	for _, migration := range migrations {
		if err := state.Apply(migration.Operations); err != nil {
			t.Fatalf("replay state: %v", err)
		}
	}
	modelState := state.Models[model.Name]
	if modelState == nil || modelState.Table != newTable {
		t.Fatalf("state table = %#v", modelState)
	}
	if modelState.Options["verbose_name"] != "Indexed" {
		t.Fatalf("state options = %#v", modelState.Options)
	}
	if len(modelState.Indexes) != 1 || modelState.Indexes[0].Name != newTable+"_sep_idx" {
		t.Fatalf("state indexes = %#v", modelState.Indexes)
	}
}

func TestIndexOperationsSQLite(t *testing.T) {
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "indexops.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { connection.Close() })
	runIndexOpsScenario(t, connection, "indexops_sqlite", "index_ops_items")
}

func TestIndexOperationsPostgres(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		testenv.Skip(t, "TEST_DATABASE_URL", "set TEST_DATABASE_URL to run PostgreSQL migration tests")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	pool, err := postgres.OpenDSN(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pool.Close() })
	runIndexOpsScenario(t, pool, "indexops_pg", "index_ops_items_pg")
}

func TestTrigramIndexPostgres(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		testenv.Skip(t, "TEST_DATABASE_URL", "set TEST_DATABASE_URL to run PostgreSQL migration tests")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	pool, err := postgres.OpenDSN(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pool.Close() })
	if _, err := pool.Exec(ctx, `CREATE EXTENSION IF NOT EXISTS pg_trgm`); err != nil {
		testenv.Skip(t, "TEST_DATABASE_URL", "pg_trgm is unavailable: %v", err)
	}
	const table = "trgm_docs"
	_, _ = pool.Exec(ctx, `DROP TABLE IF EXISTS `+table)
	t.Cleanup(func() { _, _ = pool.Exec(context.Background(), `DROP TABLE IF EXISTS `+table) })
	if err := ensureRecorder(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `DELETE FROM foundry_migrations WHERE app = $1`, "trgm_index_app"); err != nil {
		t.Fatal(err)
	}
	migration := &Migration{
		App:  "trgm_index_app",
		Name: "0001_initial",
		Operations: []Operation{
			CreateModel{Name: "TrigramDoc", Table: table, Fields: []FieldDef{
				{Name: "ID", Column: "id", Type: "AutoField", SQLType: "BIGSERIAL", PrimaryKey: true, Auto: true},
				{Name: "Title", Column: "title", Type: "CharField", SQLType: "TEXT"},
			}},
			CreateIndex{
				Table: table, Name: table + "_title_trgm", Fields: []string{"title"},
				Using: "gin", OpClasses: []string{"gin_trgm_ops"},
			},
		},
	}
	if _, err := Apply(ctx, pool, []*Migration{migration}); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if !indexExists(t, pool, table, table+"_title_trgm") {
		t.Fatal("trigram GIN index was not created")
	}
	if _, err := pool.Exec(ctx, `INSERT INTO `+table+` (title) VALUES ('Django trigrams'), ('PostgreSQL')`); err != nil {
		t.Fatal(err)
	}
	rows, err := pool.Query(ctx, `SELECT title FROM `+table+` WHERE title % $1`, "django")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	if !rows.Next() {
		t.Fatal("trigram operator returned no rows")
	}
}
