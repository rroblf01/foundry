package migrations

import (
	"context"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3/db/sqlite"
	"github.com/rroblf01/foundry/v3/orm"
)

type migCFKTenant struct {
	orm.Model
	Tenant string `foundry:"CharField,max_length=40"`
	Code   string `foundry:"CharField,max_length=40"`
	Name   string `foundry:"CharField,max_length=80"`
}

func (migCFKTenant) Meta() orm.Meta {
	return orm.Meta{TableName: "mig_cfk_tenants", PrimaryKey: []string{"Tenant", "Code"}}
}

type migCFKChild struct {
	orm.Model
	Ref  orm.FK[migCFKTenant] `foundry:"ForeignKey,on_delete=CASCADE"`
	Name string               `foundry:"CharField,max_length=80"`
}

func (migCFKChild) Meta() orm.Meta { return orm.Meta{TableName: "mig_cfk_children"} }

func init() {
	_ = orm.TryRegister[migCFKTenant]()
	_ = orm.TryRegister[migCFKChild]()
}

func TestCompositeForeignKeyMigrationSchema(t *testing.T) {
	tenantSchema, err := orm.SchemaFor[migCFKTenant]()
	if err != nil {
		t.Fatal(err)
	}
	childSchema, err := orm.SchemaFor[migCFKChild]()
	if err != nil {
		t.Fatal(err)
	}
	var ref orm.SchemaField
	for _, field := range childSchema.Fields {
		if field.Name == "Ref" {
			ref = field
		}
	}
	if ref.TargetTable != "mig_cfk_tenants" || !reflect.DeepEqual(ref.TargetColumns, []string{"tenant", "code"}) ||
		ref.SQLType != "text" || ref.TargetColumn != "" {
		t.Fatalf("composite relation schema = %+v", ref)
	}
	operations := Detect([]orm.SchemaModel{tenantSchema, childSchema}, NewState())
	// Verify generated code includes TargetColumns and round-trips through state.
	foundChild := false
	for _, op := range operations {
		if create, ok := op.(CreateModel); ok && create.Table == "mig_cfk_children" {
			foundChild = true
		}
	}
	if !foundChild {
		t.Fatalf("operations = %#v", operations)
	}
	source, err := Generate("cfk", "0001_initial", operations)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(source), `TargetColumns: []string{"tenant", "code"}`) {
		t.Fatalf("generated migration missing TargetColumns:\n%s", source)
	}
	state := NewState()
	for _, op := range operations {
		if err := state.Apply([]Operation{op}); err != nil {
			t.Fatal(err)
		}
	}
	// Applying to SQLite creates all columns and stores the encoded composite key.
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "mig-cfk.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	ctx := context.Background()
	migration := &Migration{App: "cfk", Name: "0001_initial", Operations: operations}
	if _, err := Apply(ctx, connection, []*Migration{migration}); err != nil {
		t.Fatalf("apply migration: %v", err)
	}
	restore := orm.SetDatabase(connection)
	defer restore()
	tenant := &migCFKTenant{Tenant: "acme", Code: "a1", Name: "Acme"}
	if err := orm.Create(ctx, tenant); err != nil {
		t.Fatal(err)
	}
	child := &migCFKChild{Name: "child"}
	if err := child.Ref.Set(tenant); err != nil {
		t.Fatal(err)
	}
	if err := orm.Create(ctx, child); err != nil {
		t.Fatal(err)
	}
	loaded, err := orm.Objects[migCFKChild]().SelectRelated("Ref").Get(ctx, "ID", child.ID)
	if err != nil || loaded.Ref.Value == nil || loaded.Ref.Value.Name != "Acme" {
		t.Fatalf("loaded migrated child = %+v, %v", loaded, err)
	}
}
