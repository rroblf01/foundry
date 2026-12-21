package migrations

import (
	"context"
	"errors"
	"os"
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

func orderChildModel(table, parentTable string) orm.SchemaModel {
	return orm.SchemaModel{
		Name: "OrderChild", Table: table, AppLabel: "order",
		Fields: []orm.SchemaField{
			{Name: "ID", Column: "id", Type: "BigAutoField", SQLType: "bigserial", PrimaryKey: true, Auto: true},
			{Name: "Name", Column: "name", Type: "CharField", SQLType: "varchar(100)"},
			{Name: "Parent", Column: "parent_id", Type: "ForeignKey", SQLType: "bigint",
				TargetTable: parentTable, TargetColumn: "id", OnDelete: "CASCADE"},
		},
	}
}

func TestAlterOrderWithRespectToStateAndCodegen(t *testing.T) {
	state := NewState()
	model := orderChildModel("order_children", "order_parents")
	if err := state.Apply([]Operation{CreateModel{
		Name: model.Name, Table: model.Table, Fields: fieldsFromSchema(model),
	}}); err != nil {
		t.Fatal(err)
	}
	operation := AlterOrderWithRespectTo{Model: model.Name, OrderWithRespectTo: "Parent"}
	if err := state.Apply([]Operation{operation}); err != nil {
		t.Fatal(err)
	}
	modelState := state.Models[model.Name]
	if modelState.OrderWithRespectTo != "Parent" {
		t.Fatalf("state order field = %q", modelState.OrderWithRespectTo)
	}
	found := false
	for _, field := range modelState.Fields {
		if field.Column == "_order" && field.Null {
			found = true
		}
	}
	if !found {
		t.Fatalf("state fields = %#v", modelState.Fields)
	}
	source, err := Generate("order", "0002_order", []Operation{operation})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(source), `AlterOrderWithRespectTo{Model: "OrderChild", OrderWithRespectTo: "Parent"}`) {
		t.Errorf("generated source:\n%s", source)
	}
}

func runOrderScenario(t *testing.T, connection db.DB, table, parentTable string, postgresDB bool) {
	t.Helper()
	ctx := context.Background()
	restore := orm.SetDatabase(connection)
	t.Cleanup(restore)
	parentID := "INTEGER PRIMARY KEY"
	if postgresDB {
		parentID = "BIGSERIAL PRIMARY KEY"
	}
	for _, name := range []string{table, parentTable} {
		_, _ = connection.Exec(ctx, "DROP TABLE IF EXISTS "+connection.Dialect().QuoteIdent(name))
	}
	t.Cleanup(func() {
		for _, name := range []string{table, parentTable} {
			_, _ = connection.Exec(context.Background(), "DROP TABLE IF EXISTS "+connection.Dialect().QuoteIdent(name))
		}
	})
	if _, err := connection.Exec(ctx, "CREATE TABLE "+connection.Dialect().QuoteIdent(parentTable)+" (id "+parentID+", name TEXT NOT NULL)"); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_, _ = connection.Exec(context.Background(), "DELETE FROM foundry_migrations WHERE app = $1", "order_test_"+table)
	}()
	if err := ensureRecorder(ctx, connection); err != nil {
		t.Fatal(err)
	}
	_, _ = connection.Exec(ctx, "DELETE FROM foundry_migrations WHERE app = "+connection.Dialect().Placeholder(1), "order_test_"+table)
	model := orderChildModel(table, parentTable)
	app := "order_test_" + table
	create := &Migration{App: app, Name: "0001_initial", Operations: []Operation{CreateModel{
		Name: model.Name, Table: model.Table, Fields: fieldsFromSchema(model),
	}}}
	order := &Migration{App: app, Name: "0002_order", Operations: []Operation{AlterOrderWithRespectTo{
		Model: model.Name, OrderWithRespectTo: "Parent",
	}}}
	if _, err := Apply(ctx, connection, []*Migration{create, order}); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if !indexExists(t, connection, table, orderWithRespectToIndex(table, "parent_id")) {
		t.Fatalf("order unique index missing")
	}
	pg := strings.EqualFold(connection.Dialect().Name(), "postgres")
	insertParent := func(id int) error {
		var err error
		if pg {
			_, err = connection.Exec(ctx, "INSERT INTO "+connection.Dialect().QuoteIdent(parentTable)+" (id,name) VALUES ($1,$2)", id, "parent")
		} else {
			_, err = connection.Exec(ctx, "INSERT INTO "+connection.Dialect().QuoteIdent(parentTable)+" (id,name) VALUES (?,?)", id, "parent")
		}
		return err
	}
	insertChild := func(parent int, order int) error {
		query := "INSERT INTO " + connection.Dialect().QuoteIdent(table) + " (name,parent_id,_order) VALUES ("
		if pg {
			query += "$1,$2,$3)"
			_, err := connection.Exec(ctx, query, "child", parent, order)
			return err
		}
		query += "?,?,?)"
		_, err := connection.Exec(ctx, query, "child", parent, order)
		return err
	}
	if err := insertParent(1); err != nil {
		t.Fatal(err)
	}
	if err := insertParent(2); err != nil {
		t.Fatal(err)
	}
	if err := insertChild(1, 0); err != nil {
		t.Fatal(err)
	}
	if file, ok := connection.(*sqlite.DB); ok {
		_ = file.ScanRoot(1, func(_ int64, values []any) error {
			if len(values) >= 5 && values[0] == "index" {
				t.Logf("after insert index %v root=%v: %v", values[1], values[3], values[4])
			}
			return nil
		})
		_ = file.ScanTable(table, func(rowid int64, values []any) error {
			t.Logf("row %d = %#v", rowid, values)
			return nil
		})
	}
	if err := insertChild(1, 0); !errors.Is(err, errs.ErrIntegrity) {
		t.Fatalf("duplicate (parent,_order) error = %v", err)
	}
	if err := insertChild(2, 0); err != nil {
		t.Fatalf("same order under another parent rejected: %v", err)
	}
}

func TestAlterOrderWithRespectToSQLite(t *testing.T) {
	connection, err := sqlite.Open(t.TempDir() + "/order.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { connection.Close() })
	runOrderScenario(t, connection, "order_children", "order_parents", false)
}

func TestAlterOrderWithRespectToPostgres(t *testing.T) {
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
	runOrderScenario(t, pool, "order_children_pg", "order_parents_pg", true)
}
