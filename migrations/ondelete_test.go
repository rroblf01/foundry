package migrations

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/rroblf01/foundry/v3/db/sqlite"
)

func TestMigrationNormalizesOnDeleteActionsSQLite(t *testing.T) {
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "ondelete.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	ctx := context.Background()

	parent := CreateModel{
		Name:  "OnDeleteParent",
		Table: "od_parents",
		Fields: []FieldDef{
			{Name: "ID", Column: "id", Type: "BigAutoField", SQLType: "bigserial", PrimaryKey: true, Auto: true},
		},
	}
	child := CreateModel{
		Name:  "OnDeleteChild",
		Table: "od_children",
		Fields: []FieldDef{
			{Name: "ID", Column: "id", Type: "BigAutoField", SQLType: "bigserial", PrimaryKey: true, Auto: true},
			{Name: "Protect", Column: "protect_id", Type: "ForeignKey", SQLType: "bigint",
				TargetTable: "od_parents", TargetColumn: "id", OnDelete: "PROTECT"},
			{Name: "Nullable", Column: "nullable_id", Type: "ForeignKey", SQLType: "bigint",
				TargetTable: "od_parents", TargetColumn: "id", OnDelete: "CASCADE"},
		},
	}
	first := &Migration{App: "ondelete_migration_test", Name: "0001_initial", Operations: []Operation{parent, child}}
	second := &Migration{App: "ondelete_migration_test", Name: "0002_add", Operations: []Operation{
		AddField{Model: "OnDeleteChild", Field: FieldDef{
			Name: "Extra", Column: "extra_id", Type: "ForeignKey", SQLType: "bigint", Null: true,
			TargetTable: "od_parents", TargetColumn: "id", OnDelete: "SET_DEFAULT",
		}},
		AlterField{Model: "OnDeleteChild", Field: FieldDef{
			Name: "Nullable", Column: "nullable_id", Type: "ForeignKey", SQLType: "bigint", Null: true,
			TargetTable: "od_parents", TargetColumn: "id", OnDelete: "SET_NULL",
		}},
	}}
	if _, err := Apply(ctx, connection, []*Migration{first, second}); err != nil {
		t.Fatal(err)
	}

	columns, err := connection.Columns("od_children")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"protect_id":  "RESTRICT",
		"nullable_id": "SET NULL",
		"extra_id":    "SET DEFAULT",
	}
	for _, column := range columns {
		expected, ok := want[column.Name]
		if !ok {
			continue
		}
		if column.References == nil || column.References.OnDelete != expected {
			t.Errorf("%s reference = %+v, want OnDelete %q", column.Name, column.References, expected)
		}
		delete(want, column.Name)
	}
	if len(want) != 0 {
		t.Fatalf("missing columns: %v", want)
	}
}
