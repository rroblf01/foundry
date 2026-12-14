package migrations

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v2/db/sqlite"
	"github.com/rroblf01/foundry/v2/orm"
)

func unapplyDB(t *testing.T) *sqlite.DB {
	t.Helper()
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "unapply.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = connection.Close() })
	restore := orm.SetDatabase(connection)
	t.Cleanup(restore)
	return connection
}

func TestUnapplyRunsBackward(t *testing.T) {
	connection := unapplyDB(t)
	ctx := context.Background()
	forward, backward := 0, 0
	migration := &Migration{
		App: "unapplypython", Name: "0001_data",
		Operations: []Operation{RunPython{
			Forward:  func(context.Context) error { forward++; return nil },
			Backward: func(context.Context) error { backward++; return nil },
		}},
	}
	if _, err := Apply(ctx, connection, []*Migration{migration}); err != nil {
		t.Fatal(err)
	}
	if forward != 1 {
		t.Fatalf("forward calls = %d", forward)
	}
	name, err := Unapply(ctx, connection, []*Migration{migration}, "unapplypython")
	if err != nil {
		t.Fatal(err)
	}
	if name != "unapplypython.0001_data" || backward != 1 {
		t.Fatalf("unapplied = %q, backward = %d", name, backward)
	}
	if name, err := Unapply(ctx, connection, []*Migration{migration}, "unapplypython"); err != nil || name != "" {
		t.Fatalf("second unapply = %q, %v", name, err)
	}
}

func TestUnapplyReversesSchemaAndSQL(t *testing.T) {
	connection := unapplyDB(t)
	ctx := context.Background()
	create := &Migration{
		App: "unapplyschema", Name: "0001_initial",
		Operations: []Operation{CreateModel{
			Name:  "UnapplyThing",
			Table: "unapply_things",
			Fields: []FieldDef{
				{Name: "ID", Column: "id", Type: "BigAutoField", SQLType: "BIGSERIAL", PrimaryKey: true, Auto: true},
				{Name: "Name", Column: "name", Type: "CharField", SQLType: "VARCHAR(50)", MaxLength: 50},
			},
		}},
	}
	add := &Migration{
		App: "unapplyschema", Name: "0002_add",
		Dependencies: []Dependency{{App: "unapplyschema", Name: "0001_initial"}},
		Operations: []Operation{
			AddField{Model: "UnapplyThing", Field: FieldDef{Name: "Code", Column: "code", Type: "CharField", SQLType: "VARCHAR(20)", MaxLength: 20, Null: true}},
			RunSQL{SQL: `CREATE TABLE unapply_extra (id INTEGER PRIMARY KEY)`, ReverseSQL: `DROP TABLE unapply_extra`},
		},
	}
	all := []*Migration{create, add}
	if _, err := Apply(ctx, connection, all); err != nil {
		t.Fatal(err)
	}
	if _, err := Unapply(ctx, connection, all, "unapplyschema"); err != nil {
		t.Fatal(err)
	}
	columns, err := connection.Columns("unapply_things")
	if err != nil {
		t.Fatal(err)
	}
	for _, column := range columns {
		if column.Name == "code" {
			t.Fatal("AddField was not reversed")
		}
	}
	if _, err := connection.Exec(ctx, `SELECT * FROM unapply_extra`); err == nil {
		t.Fatal("RunSQL ReverseSQL was not executed")
	}
	if _, err := Unapply(ctx, connection, all, "unapplyschema"); err != nil {
		t.Fatal(err)
	}
	if _, err := connection.Exec(ctx, `SELECT * FROM unapply_things`); err == nil {
		t.Fatal("CreateModel was not reversed")
	}
}

func TestElidableRunPythonIsSquashedOut(t *testing.T) {
	app := "elidableapp"
	Register(app, "0001_a", []Operation{
		RunPython{Forward: Noop, Elidable: true},
		RunPython{Forward: Noop},
	})
	operations := SquashOperations(app)
	if len(operations) != 1 {
		t.Fatalf("operations = %v", operations)
	}
	if _, ok := operations[0].(RunPython); !ok {
		t.Fatalf("kept operation = %T", operations[0])
	}
}

func TestOptimizeDropsAddRemovePairs(t *testing.T) {
	operations := optimizeOperations([]Operation{
		AddField{Model: "M", Field: FieldDef{Name: "A"}},
		AddField{Model: "M", Field: FieldDef{Name: "B"}},
		RemoveField{Model: "M", Field: "A"},
		AddIndex{Model: "M", Index: IndexDef{Name: "idx"}},
		RemoveIndex{Model: "M", Name: "idx"},
	})
	if len(operations) != 1 {
		t.Fatalf("operations = %v", operations)
	}
	if field, ok := operations[0].(AddField); !ok || field.Field.Name != "B" {
		t.Fatalf("kept = %#v", operations[0])
	}
}

func TestRunPythonStubIncludesBackward(t *testing.T) {
	source, err := GenerateRunPythonStub("stubapp", "0001_runpython")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Forward: func", "Backward: func", "TODO: undo"} {
		if !strings.Contains(string(source), want) {
			t.Errorf("stub missing %q:\n%s", want, source)
		}
	}
}

func TestSquashWithoutOptimization(t *testing.T) {
	app := "nooptimizeapp"
	Register(app, "0001_a", []Operation{AddField{Model: "M", Field: FieldDef{Name: "A"}}})
	Register(app, "0002_b", []Operation{RemoveField{Model: "M", Field: "A"}})
	if operations := SquashOperationsWith(app, true); len(operations) != 0 {
		t.Fatalf("optimized = %v", operations)
	}
	if operations := SquashOperationsWith(app, false); len(operations) != 2 {
		t.Fatalf("unoptimized = %v", operations)
	}
}

func TestUnapplyAlterOrderWithRespectTo(t *testing.T) {
	connection := unapplyDB(t)
	ctx := context.Background()
	if _, err := connection.Exec(ctx, `CREATE TABLE unapply_order_parents (id INTEGER PRIMARY KEY, name TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	model := orderChildModel("unapply_order_children", "unapply_order_parents")
	create := &Migration{
		App: "unapplyorder", Name: "0001_initial",
		Operations: []Operation{CreateModel{
			Name: model.Name, Table: model.Table, Fields: fieldsFromSchema(model),
		}},
	}
	order := &Migration{
		App: "unapplyorder", Name: "0002_order",
		Dependencies: []Dependency{{App: "unapplyorder", Name: "0001_initial"}},
		Operations: []Operation{AlterOrderWithRespectTo{
			Model: model.Name, OrderWithRespectTo: "Parent",
		}},
	}
	all := []*Migration{create, order}
	if _, err := Apply(ctx, connection, all); err != nil {
		t.Fatal(err)
	}
	columns, err := connection.Columns(model.Table)
	if err != nil {
		t.Fatal(err)
	}
	hasOrder := false
	for _, column := range columns {
		if column.Name == "_order" {
			hasOrder = true
		}
	}
	if !hasOrder {
		t.Fatal("_order column missing before unapply")
	}
	if _, err := Unapply(ctx, connection, all, "unapplyorder"); err != nil {
		t.Fatal(err)
	}
	columns, err = connection.Columns(model.Table)
	if err != nil {
		t.Fatal(err)
	}
	for _, column := range columns {
		if column.Name == "_order" {
			t.Fatal("_order column survived unapply")
		}
	}
	if _, err := Apply(ctx, connection, all); err != nil {
		t.Fatalf("reapply: %v", err)
	}
	columns, err = connection.Columns(model.Table)
	if err != nil {
		t.Fatal(err)
	}
	hasOrder = false
	for _, column := range columns {
		if column.Name == "_order" {
			hasOrder = true
		}
	}
	if !hasOrder {
		t.Fatal("_order column missing after reapply")
	}
}

func TestUnapplyStepsAcrossApps(t *testing.T) {
	connection := unapplyDB(t)
	ctx := context.Background()
	var order []string
	first := &Migration{
		App: "rollbacka", Name: "0001_initial",
		Operations: []Operation{RunPython{
			Forward: Noop,
			Backward: func(context.Context) error {
				order = append(order, "a")
				return nil
			},
		}},
	}
	second := &Migration{
		App: "rollbackb", Name: "0001_initial",
		Operations: []Operation{RunPython{
			Forward: Noop,
			Backward: func(context.Context) error {
				order = append(order, "b")
				return nil
			},
		}},
	}
	all := []*Migration{first, second}
	if _, err := Apply(ctx, connection, all); err != nil {
		t.Fatal(err)
	}
	names, err := UnapplySteps(ctx, connection, all, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(names) != 2 || names[0] != "rollbackb.0001_initial" || names[1] != "rollbacka.0001_initial" {
		t.Fatalf("names = %v", names)
	}
	if len(order) != 2 || order[0] != "b" || order[1] != "a" {
		t.Fatalf("backward order = %v", order)
	}
	if applied, err := Applied(ctx, connection); err != nil || len(applied) != 0 {
		t.Fatalf("applied = %v, %v", applied, err)
	}
	if _, err := Apply(ctx, connection, all); err != nil {
		t.Fatal(err)
	}
	name, err := UnapplyLast(ctx, connection, all)
	if err != nil || name != "rollbackb.0001_initial" {
		t.Fatalf("unapply last = %q, %v", name, err)
	}
}
