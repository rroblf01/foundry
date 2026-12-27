package migrations

import (
	"context"
	"go/parser"
	"go/token"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v3/db/sqlite"
	"github.com/rroblf01/foundry/v3/orm"
)

type regressionName string

func TestGenerateDefaultTypesAndTimeImport(t *testing.T) {
	model := orm.SchemaModel{
		Name:     "DefaultTypes",
		Table:    "reg_default_types",
		AppLabel: "reg",
		Fields: []orm.SchemaField{
			{Name: "ID", Column: "id", Type: "BigAutoField", SQLType: "bigserial", PrimaryKey: true, Auto: true},
			{Name: "At", Column: "at", Type: "DateTimeField", SQLType: "timestamp with time zone", HasDefault: true,
				Default: time.Date(2026, 1, 2, 3, 4, 5, 123, time.UTC)},
			{Name: "Count", Column: "count", Type: "IntegerField", SQLType: "integer", HasDefault: true, Default: int32(7)},
			{Name: "Data", Column: "data", Type: "BinaryField", SQLType: "bytea", HasDefault: true, Default: []byte{0, 1, 2}},
			{Name: "Label", Column: "label", Type: "CharField", SQLType: "varchar(20)", HasDefault: true, Default: regressionName("x")},
		},
	}
	operations := Detect([]orm.SchemaModel{model}, NewState())
	source, err := Generate("reg", "0001_initial", operations)
	if err != nil {
		t.Fatal(err)
	}
	text := string(source)
	for _, want := range []string{`"time"`, `time.Date(2026, time.Month(1), 2, 3, 4, 5, 123, time.UTC)`, `Default: 7`, `[]byte("\x00\x01\x02")`, `Default: "x"`} {
		if !strings.Contains(text, want) {
			t.Errorf("generated source missing %q:\n%s", want, text)
		}
	}
	if _, err := parser.ParseFile(token.NewFileSet(), "0001_initial.go", source, 0); err != nil {
		t.Fatalf("generated source does not parse: %v\n%s", err, source)
	}

	if got := sqlLiteralFor("", int32(7)); got != "7" {
		t.Errorf("int32 literal = %q", got)
	}
	if got := sqlLiteralFor("", uint64(8)); got != "8" {
		t.Errorf("uint64 literal = %q", got)
	}
	if got := sqlLiteralFor("", float32(1.5)); got != "1.5" {
		t.Errorf("float32 literal = %q", got)
	}
	if got := sqlLiteralFor("", regressionName("abc")); got != "'abc'" {
		t.Errorf("named string literal = %q", got)
	}
	if got := sqlLiteralFor("sqlite", []byte{0xab, 0xcd}); got != "X'abcd'" {
		t.Errorf("sqlite blob literal = %q", got)
	}
	if got := sqlLiteralFor("postgres", []byte{0xab, 0xcd}); got != `'\xabcd'::bytea` {
		t.Errorf("postgres blob literal = %q", got)
	}
}

func TestAddFieldEnforcesNotNullSQLite(t *testing.T) {
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "add_notnull.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	ctx := context.Background()
	base := &Migration{App: "add_notnull", Name: "0001_initial", Operations: []Operation{
		CreateModel{Name: "Thing", Table: "add_notnull_items", Fields: []FieldDef{
			{Name: "ID", Column: "id", Type: "BigAutoField", SQLType: "bigserial", PrimaryKey: true, Auto: true},
		}},
	}}
	added := &Migration{App: "add_notnull", Name: "0002_code", Operations: []Operation{
		AddField{Model: "Thing", Field: FieldDef{Name: "Code", Column: "code", Type: "CharField", SQLType: "varchar(20)",
			HasDefault: true, Default: "x"}},
	}}
	if _, err := Apply(ctx, connection, []*Migration{base, added}); err != nil {
		t.Fatal(err)
	}
	columns, err := connection.Columns("add_notnull_items")
	if err != nil {
		t.Fatal(err)
	}
	for _, column := range columns {
		if column.Name == "code" && !column.NotNull {
			t.Fatalf("AddField column is nullable: %+v", column)
		}
	}
}

func TestOrderWithRespectToDetectionNoRemoveField(t *testing.T) {
	model := orderChildModel("reg_order_children", "reg_order_parents")
	model.OrderWithRespectTo = "Parent"
	state := NewState()
	operations := Detect([]orm.SchemaModel{model}, state)
	if err := state.Apply(operations); err != nil {
		t.Fatal(err)
	}
	remaining := Detect([]orm.SchemaModel{model}, state)
	if len(remaining) != 0 {
		t.Fatalf("OrderWithRespectTo was not idempotent: %#v", remaining)
	}
}

func TestPreviewNonInitialMigration(t *testing.T) {
	app := "reg_preview_" + strings.ReplaceAll(t.Name(), "/", "_")
	Register(app, "0001_initial", []Operation{CreateModel{Name: "Item", Table: "reg_preview_items", Fields: []FieldDef{
		{Name: "ID", Column: "id", Type: "BigAutoField", SQLType: "bigserial", PrimaryKey: true, Auto: true},
	}}})
	Register(app, "0002_add", []Operation{AddField{Model: "Item", Field: FieldDef{Name: "Extra", Column: "extra", Type: "CharField", SQLType: "varchar(10)", Null: true}}})
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "preview.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	var target *Migration
	for _, migration := range ForApp(app) {
		if migration.Name == "0002_add" {
			target = migration
		}
	}
	if target == nil {
		t.Fatal("target migration missing")
	}
	output, err := Preview(connection, target)
	if err != nil {
		t.Fatalf("Preview non-initial migration: %v", err)
	}
	if len(output) == 0 || !strings.Contains(strings.Join(output, "\n"), "AddField") {
		t.Fatalf("preview output = %v", output)
	}
}

func TestApplyAppFilterIncludesDependencies(t *testing.T) {
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "app_deps.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	ctx := context.Background()
	base := &Migration{App: "reg_base_app", Name: "0001_initial", Operations: []Operation{
		CreateModel{Name: "Base", Table: "reg_base_items", Fields: []FieldDef{
			{Name: "ID", Column: "id", Type: "BigAutoField", SQLType: "bigserial", PrimaryKey: true, Auto: true},
		}},
	}}
	child := &Migration{App: "reg_child_app", Name: "0001_initial", Operations: []Operation{
		CreateModel{Name: "Child", Table: "reg_child_items", Fields: []FieldDef{
			{Name: "ID", Column: "id", Type: "BigAutoField", SQLType: "bigserial", PrimaryKey: true, Auto: true},
			{Name: "Base", Column: "base_id", Type: "ForeignKey", SQLType: "bigint",
				TargetTable: "reg_base_items", TargetColumn: "id", OnDelete: "CASCADE"},
		}},
	}, Dependencies: []Dependency{{App: "reg_base_app", Name: "0001_initial"}}}
	applied, err := ApplyWithOptions(ctx, connection, []*Migration{base, child}, ApplyOptions{App: "reg_child_app"})
	if err != nil {
		t.Fatal(err)
	}
	if len(applied) != 2 {
		t.Fatalf("applied = %+v", applied)
	}
	if _, ok := connection.Table("reg_base_items"); !ok {
		t.Fatal("dependency table from another app was not created")
	}
	if _, ok := connection.Table("reg_child_items"); !ok {
		t.Fatal("target app table was not created")
	}
}

func TestDeleteUnmanagedModelDoesNotDropTable(t *testing.T) {
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "unmanaged.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	ctx := context.Background()
	if _, err := connection.Exec(ctx, "CREATE TABLE reg_external (id INTEGER PRIMARY KEY)"); err != nil {
		t.Fatal(err)
	}
	create := &Migration{App: "reg_unmanaged", Name: "0001_initial", Operations: []Operation{
		CreateModel{Name: "External", Table: "reg_external", Unmanaged: true, Fields: []FieldDef{
			{Name: "ID", Column: "id", Type: "BigAutoField", SQLType: "bigserial", PrimaryKey: true, Auto: true},
		}},
	}}
	remove := &Migration{App: "reg_unmanaged", Name: "0002_delete", Operations: []Operation{DeleteModel{Name: "External"}}}
	if _, err := Apply(ctx, connection, []*Migration{create, remove}); err != nil {
		t.Fatal(err)
	}
	if _, ok := connection.Table("reg_external"); !ok {
		t.Fatal("unmanaged external table was dropped")
	}
}

func TestRemoveFieldWithIndexCleanupAndUnapplyRenameIndex(t *testing.T) {
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "remove_index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	ctx := context.Background()
	create := &Migration{App: "reg_remove_idx", Name: "0001_initial", Operations: []Operation{
		CreateModel{Name: "User", Table: "reg_remove_users", Fields: []FieldDef{
			{Name: "ID", Column: "id", Type: "BigAutoField", SQLType: "bigserial", PrimaryKey: true, Auto: true},
			{Name: "Email", Column: "email", Type: "CharField", SQLType: "varchar(100)"},
		}, Indexes: []IndexDef{{Name: "reg_remove_email_idx", Fields: []string{"email"}}}},
	}}
	remove := &Migration{App: "reg_remove_idx", Name: "0002_remove_email", Operations: []Operation{
		RemoveField{Model: "User", Field: "Email"},
		DeleteIndex{Table: "reg_remove_users", Name: "reg_remove_email_idx"},
	}}
	if _, err := Apply(ctx, connection, []*Migration{create, remove}); err != nil {
		t.Fatal(err)
	}

	renameApp := "reg_rename_idx"
	createIdx := &Migration{App: renameApp, Name: "0001_initial", Operations: []Operation{
		CreateModel{Name: "Item", Table: "reg_rename_items", Fields: []FieldDef{
			{Name: "ID", Column: "id", Type: "BigAutoField", SQLType: "bigserial", PrimaryKey: true, Auto: true},
			{Name: "Code", Column: "code", Type: "CharField", SQLType: "varchar(20)"},
		}, Indexes: []IndexDef{{Name: "reg_old_idx", Fields: []string{"code"}}}},
	}}
	rename := &Migration{App: renameApp, Name: "0002_rename_idx", Operations: []Operation{
		RenameIndex{Model: "Item", OldName: "reg_old_idx", NewName: "reg_new_idx"},
	}}
	if _, err := Apply(ctx, connection, []*Migration{createIdx, rename}); err != nil {
		t.Fatal(err)
	}
	name, err := Unapply(ctx, connection, []*Migration{createIdx, rename}, renameApp)
	if err != nil || name != "reg_rename_idx.0002_rename_idx" {
		t.Fatalf("unapply rename index = %q, %v", name, err)
	}
}

func TestGenerateOperationMetadata(t *testing.T) {
	operations := []Operation{
		RunSQL{SQL: "CREATE INDEX x ON t (a)", ReverseSQL: "DROP INDEX x"},
		CreateIndex{Table: "t", Name: "x", Fields: []string{"a"}, Using: "gin", OpClasses: []string{"gin_trgm_ops"}},
	}
	source, err := GenerateWithDependencies("meta", "0001_initial", operations, []Dependency{{App: "dep", Name: "0001_initial"}})
	if err != nil {
		t.Fatal(err)
	}
	text := string(source)
	for _, want := range []string{`ReverseSQL: "DROP INDEX x"`, `Using: "gin"`, `OpClasses: []string{"gin_trgm_ops"}`, `Dependency{App: "dep", Name: "0001_initial"}`} {
		if !strings.Contains(text, want) {
			t.Errorf("generated source missing %q:\n%s", want, text)
		}
	}
	squashed, err := GenerateSquashedWithDependencies("meta", "0002_squashed", []string{"meta.0001_initial"}, operations, []Dependency{{App: "dep", Name: "0001_initial"}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(squashed), `Dependency{App: "dep", Name: "0001_initial"}`) || !strings.Contains(string(squashed), "RegisterReplacing") {
		t.Fatalf("squashed source = %s", squashed)
	}
}
