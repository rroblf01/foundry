package migrations

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/rroblf01/foundry/v3/db/sqlite"
	"github.com/rroblf01/foundry/v3/orm"
)

type migMTIPlace struct {
	orm.Model
	Name string `foundry:"CharField,max_length=100"`
}

func (migMTIPlace) Meta() orm.Meta { return orm.Meta{TableName: "mig_mti_places"} }

type migMTIRestaurant struct {
	migMTIPlace
	ServesPizza bool `foundry:"BooleanField,default=false"`
}

func (migMTIRestaurant) Meta() orm.Meta { return orm.Meta{TableName: "mig_mti_restaurants"} }

func init() {
	_ = orm.TryRegister[migMTIPlace]()
	_ = orm.TryRegister[migMTIRestaurant]()
}

func TestMultiTableInheritanceAutodetectAndExecute(t *testing.T) {
	parentSchema, err := orm.SchemaFor[migMTIPlace]()
	if err != nil {
		t.Fatal(err)
	}
	childSchema, err := orm.SchemaFor[migMTIRestaurant]()
	if err != nil {
		t.Fatal(err)
	}
	state := NewState()
	// Pass the child first to verify dependency ordering puts the parent first.
	operations := Detect([]orm.SchemaModel{childSchema, parentSchema}, state)
	creates := make([]CreateModel, 0)
	for _, operation := range operations {
		if create, ok := operation.(CreateModel); ok {
			creates = append(creates, create)
		}
	}
	if len(creates) != 2 || creates[0].Table != "mig_mti_places" || creates[1].Table != "mig_mti_restaurants" {
		t.Fatalf("operations = %#v", operations)
	}
	childCreate := creates[1]
	if len(childCreate.Fields) != 2 {
		t.Fatalf("child fields = %+v", childCreate.Fields)
	}
	link := childCreate.Fields[0]
	if link.Column != "mig_mti_place_ptr_id" || !link.PrimaryKey || link.TargetTable != "mig_mti_places" ||
		link.TargetColumn != "id" || link.OnDelete != "CASCADE" {
		t.Fatalf("child link = %+v", link)
	}
	if childCreate.Fields[1].Column != "serves_pizza" {
		t.Fatalf("child second field = %+v", childCreate.Fields[1])
	}
	for _, field := range childCreate.Fields {
		if field.Column == "name" || field.Column == "id" {
			t.Fatalf("child table duplicates parent column %q", field.Column)
		}
	}

	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "mti-migrations.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	ctx := context.Background()
	migration := &Migration{App: "mti", Name: "0001_initial", Operations: operations}
	if _, err := Apply(ctx, connection, []*Migration{migration}); err != nil {
		t.Fatal(err)
	}
	placeColumns, err := connection.Columns("mig_mti_places")
	if err != nil {
		t.Fatal(err)
	}
	if len(placeColumns) != 2 || placeColumns[0].Name != "id" || placeColumns[1].Name != "name" {
		t.Fatalf("parent columns = %+v", placeColumns)
	}
	childColumns, err := connection.Columns("mig_mti_restaurants")
	if err != nil {
		t.Fatal(err)
	}
	if len(childColumns) != 2 || childColumns[0].Name != "mig_mti_place_ptr_id" || childColumns[1].Name != "serves_pizza" {
		t.Fatalf("child columns = %+v", childColumns)
	}
	// Replaying the migration state autodetects no changes.
	stateAfter, err := StateFrom([]*Migration{migration})
	if err != nil {
		t.Fatal(err)
	}
	if remaining := Detect([]orm.SchemaModel{parentSchema, childSchema}, stateAfter); len(remaining) != 0 {
		t.Fatalf("leftover autodetected operations = %#v", remaining)
	}
	// The migrated schema works through the ORM end to end.
	restore := orm.SetDatabase(connection)
	defer restore()
	restaurant := &migMTIRestaurant{ServesPizza: true}
	restaurant.Name = "Mario's"
	if err := orm.Create(ctx, restaurant); err != nil {
		t.Fatal(err)
	}
	loaded, err := orm.Objects[migMTIRestaurant]().Get(ctx, "ID", restaurant.ID)
	if err != nil || loaded.Name != "Mario's" || !loaded.ServesPizza {
		t.Fatalf("loaded migrated MTI row = %+v, %v", loaded, err)
	}
	// Deleting the child cascades/removes the parent row.
	if err := orm.Delete(ctx, loaded); err != nil {
		t.Fatal(err)
	}
	if _, err := orm.Objects[migMTIPlace]().Get(ctx, "ID", restaurant.ID); err == nil {
		t.Fatal("parent row survived child deletion")
	}
}
