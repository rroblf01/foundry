package migrations

import (
	"context"
	"errors"
	"os"
	"os/exec"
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

type migRun struct {
	orm.Model
	Name string `foundry:"CharField,max_length=100"`
}

func (migRun) Meta() orm.Meta { return orm.Meta{TableName: "mig_runs"} }

func init() { _ = orm.TryRegister[migRun]() }

func constraintModel(name, table string) orm.SchemaModel {
	return orm.SchemaModel{
		Name: name, Table: table, AppLabel: "mig_constraint",
		Fields: []orm.SchemaField{
			{Name: "ID", Column: "id", Type: "BigAutoField", SQLType: "bigserial", PrimaryKey: true, Auto: true},
			{Name: "Value", Column: "value", Type: "CharField", SQLType: "varchar(100)"},
		},
	}
}

func runRunPythonScenario(t *testing.T, connection db.DB, app string) {
	t.Helper()
	ctx := context.Background()
	restore := orm.SetDatabase(connection)
	t.Cleanup(restore)
	schema, err := orm.SchemaFor[migRun]()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := connection.Exec(ctx, "DROP TABLE IF EXISTS "+connection.Dialect().QuoteIdent(schema.Table)); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = connection.Exec(context.Background(), "DROP TABLE IF EXISTS "+connection.Dialect().QuoteIdent(schema.Table))
	})
	if err := ensureRecorder(ctx, connection); err != nil {
		t.Fatal(err)
	}
	_, _ = connection.Exec(ctx, "DELETE FROM foundry_migrations WHERE app = "+connection.Dialect().Placeholder(1), app)
	create := &Migration{App: app, Name: "0001_initial", Operations: []Operation{CreateModel{
		Name: schema.Name, Table: schema.Table, Fields: fieldsFromSchema(schema),
	}}}
	run := &Migration{App: app, Name: "0002_python", Operations: []Operation{RunPython{
		Forward: func(ctx context.Context) error {
			return orm.Create(ctx, &migRun{Name: "from python"})
		},
	}}}
	if _, err := Apply(ctx, connection, []*Migration{create, run}); err != nil {
		t.Fatalf("runpython: %v", err)
	}
	item, err := orm.Objects[migRun]().Filter("Name", "from python").First(ctx)
	if err != nil || item.ID == 0 {
		t.Fatalf("runpython row = %+v, %v", item, err)
	}

	failApp := app + "_fail"
	_, _ = connection.Exec(ctx, "DELETE FROM foundry_migrations WHERE app = "+connection.Dialect().Placeholder(1), failApp)
	fail := &Migration{App: failApp, Name: "0001_fail", Operations: []Operation{RunPython{
		Forward: func(context.Context) error { return errors.New("python failed") },
	}}}
	if _, err := Apply(ctx, connection, []*Migration{fail}); err == nil {
		t.Fatal("failing RunPython applied")
	}
}

func TestRunPythonSQLite(t *testing.T) {
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "runpython.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { connection.Close() })
	runRunPythonScenario(t, connection, "runpython_sqlite")
}

func TestRunPythonPostgres(t *testing.T) {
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
	runRunPythonScenario(t, pool, "runpython_pg")
}

func runConstraintScenario(t *testing.T, connection db.DB, app, table string) {
	t.Helper()
	ctx := context.Background()
	restore := orm.SetDatabase(connection)
	t.Cleanup(restore)
	model := constraintModel("ConstraintItem"+strings.Title(app), table)
	if _, err := connection.Exec(ctx, "DROP TABLE IF EXISTS "+connection.Dialect().QuoteIdent(table)); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = connection.Exec(context.Background(), "DROP TABLE IF EXISTS "+connection.Dialect().QuoteIdent(table))
	})
	if err := ensureRecorder(ctx, connection); err != nil {
		t.Fatal(err)
	}
	_, _ = connection.Exec(ctx, "DELETE FROM foundry_migrations WHERE app = "+connection.Dialect().Placeholder(1), app)
	create := &Migration{App: app, Name: "0001_initial", Operations: []Operation{CreateModel{
		Name: model.Name, Table: model.Table, Fields: fieldsFromSchema(model),
	}}}
	unique := &Migration{App: app, Name: "0002_unique", Operations: []Operation{AddConstraint{
		Model:      model.Name,
		Constraint: UniqueConstraint{Name: table + "_value_uniq", Fields: []string{"value"}},
	}}}
	if _, err := Apply(ctx, connection, []*Migration{create, unique}); err != nil {
		t.Fatalf("add unique: %v", err)
	}
	insert := func(value string) error {
		_, err := connection.Exec(ctx, "INSERT INTO "+connection.Dialect().QuoteIdent(table)+
			" (value) VALUES ("+connection.Dialect().Placeholder(1)+")", value)
		return err
	}
	if err := insert("same"); err != nil {
		t.Fatal(err)
	}
	if err := insert("same"); !errors.Is(err, errs.ErrIntegrity) {
		t.Fatalf("unique constraint error = %v", err)
	}
	removeUnique := &Migration{App: app, Name: "0003_drop_unique", Operations: []Operation{RemoveConstraint{
		Model: model.Name, Name: table + "_value_uniq",
	}}}
	if _, err := Apply(ctx, connection, []*Migration{create, unique, removeUnique}); err != nil {
		t.Fatalf("remove unique: %v", err)
	}
	if err := insert("same"); err != nil {
		t.Fatalf("unique constraint not removed: %v", err)
	}
}

func TestConstraintsSQLite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "constraints.db")
	connection, err := sqlite.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { connection.Close() })
	runConstraintScenario(t, connection, "constraints_sqlite", "constraint_items_sqlite")
}

func TestConstraintsPostgres(t *testing.T) {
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
	runConstraintScenario(t, pool, "constraints_pg", "constraint_items_pg")
}

func TestCheckConstraintSQLite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "check.db")
	connection, err := sqlite.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	model := constraintModel("CheckItem", "check_items")
	create := &Migration{App: "check_sqlite", Name: "0001_initial", Operations: []Operation{CreateModel{
		Name: model.Name, Table: model.Table, Fields: fieldsFromSchema(model),
	}}}
	check := &Migration{App: "check_sqlite", Name: "0002_check", Operations: []Operation{AddConstraint{
		Model: model.Name, Constraint: CheckConstraint{Name: "check_items_value_check", Check: "value <> 'bad'"},
	}}}
	if err := ensureRecorder(ctx, connection); err != nil {
		t.Fatal(err)
	}
	_, _ = connection.Exec(ctx, "DROP TABLE IF EXISTS check_items")
	_, _ = connection.Exec(ctx, "DELETE FROM foundry_migrations WHERE app = $1", "check_sqlite")
	if _, err := Apply(ctx, connection, []*Migration{create, check}); err != nil {
		t.Fatalf("check migration: %v", err)
	}
	table, _ := connection.Table("check_items")
	if !strings.Contains(strings.ToUpper(table.SQL), "CHECK") {
		t.Fatalf("CHECK missing from SQL: %s", table.SQL)
	}
	if err := connection.AlterColumnType(ctx, "check_items", "value", "TEXT"); err != nil {
		t.Fatalf("rewrite with check: %v", err)
	}
	table, _ = connection.Table("check_items")
	if !strings.Contains(strings.ToUpper(table.SQL), "CHECK") {
		t.Fatalf("CHECK lost after rewrite: %s", table.SQL)
	}
	if err := connection.Close(); err != nil {
		t.Fatal(err)
	}
	if output, err := exec.Command("sqlite3", path, `INSERT INTO check_items (value) VALUES ('bad')`).CombinedOutput(); err == nil {
		t.Fatalf("CHECK constraint did not reject bad value: %s", output)
	}
	if output, err := exec.Command("sqlite3", path, `INSERT INTO check_items (value) VALUES ('good')`).CombinedOutput(); err != nil {
		t.Fatalf("CHECK rejected valid value: %v: %s", err, output)
	}
}

func TestCheckConstraintPostgres(t *testing.T) {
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
	restore := orm.SetDatabase(pool)
	t.Cleanup(restore)
	model := constraintModel("CheckItemPostgres", "check_items_pg")
	_, _ = pool.Exec(ctx, `DROP TABLE IF EXISTS check_items_pg`)
	t.Cleanup(func() { _, _ = pool.Exec(context.Background(), `DROP TABLE IF EXISTS check_items_pg`) })
	if err := ensureRecorder(ctx, pool); err != nil {
		t.Fatal(err)
	}
	_, _ = pool.Exec(ctx, "DELETE FROM foundry_migrations WHERE app = $1", "check_pg")
	create := &Migration{App: "check_pg", Name: "0001_initial", Operations: []Operation{CreateModel{
		Name: model.Name, Table: model.Table, Fields: fieldsFromSchema(model),
	}}}
	check := &Migration{App: "check_pg", Name: "0002_check", Operations: []Operation{AddConstraint{
		Model: model.Name, Constraint: CheckConstraint{Name: "check_items_value_check", Check: "value <> 'bad'"},
	}}}
	if _, err := Apply(ctx, pool, []*Migration{create, check}); err != nil {
		t.Fatalf("add check: %v", err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO check_items_pg (value) VALUES ('bad')`); !errors.Is(err, errs.ErrIntegrity) {
		t.Fatalf("check constraint error = %v", err)
	}
	remove := &Migration{App: "check_pg", Name: "0003_remove_check", Operations: []Operation{RemoveConstraint{
		Model: model.Name, Name: "check_items_value_check",
	}}}
	if _, err := Apply(ctx, pool, []*Migration{create, check, remove}); err != nil {
		t.Fatalf("remove check: %v", err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO check_items_pg (value) VALUES ('bad')`); err != nil {
		t.Fatalf("check constraint not removed: %v", err)
	}
}
