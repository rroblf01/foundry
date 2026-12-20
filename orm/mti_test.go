package orm

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/rroblf01/foundry/v3/db/sqlite"
)

type MtiPlace struct {
	Model
	Name       string `foundry:"CharField,max_length=100"`
	Population int    `foundry:"IntegerField,default=0"`
}

func (MtiPlace) Meta() Meta { return Meta{TableName: "mti_places"} }

type MtiRestaurant struct {
	MtiPlace
	ServesPizza bool `foundry:"BooleanField,default=false"`
}

func (MtiRestaurant) Meta() Meta { return Meta{TableName: "mti_restaurants"} }

func init() {
	_ = TryRegister[MtiPlace]()
	_ = TryRegister[MtiRestaurant]()
}

func setupMTI(t *testing.T) *sqlite.DB {
	t.Helper()
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "mti.db"))
	if err != nil {
		t.Fatal(err)
	}
	restore := SetDatabase(connection)
	t.Cleanup(func() {
		_ = connection.Close()
		restore()
	})
	ctx := context.Background()
	for _, statement := range []string{
		`CREATE TABLE mti_places (id INTEGER PRIMARY KEY, name TEXT NOT NULL, population INTEGER NOT NULL DEFAULT 0)`,
		`CREATE TABLE mti_restaurants (mti_place_ptr_id INTEGER PRIMARY KEY REFERENCES mti_places (id) ON DELETE CASCADE, serves_pizza INTEGER NOT NULL DEFAULT 0)`,
	} {
		if _, err := connection.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	return connection
}

func TestMultiTableInheritanceCRUD(t *testing.T) {
	connection := setupMTI(t)
	ctx := context.Background()
	restaurant := &MtiRestaurant{ServesPizza: true}
	restaurant.Name = "Luigi's"
	restaurant.Population = 42
	if err := Create(ctx, restaurant); err != nil {
		t.Fatal(err)
	}
	if restaurant.ID == 0 {
		t.Fatal("MTI create did not assign shared primary key")
	}
	// Both tables contain the split row.
	rows, err := connection.Query(ctx, `SELECT id, name, population FROM mti_places WHERE id = ?`, restaurant.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !rows.Next() {
		t.Fatal("parent row missing")
	}
	var id, population int64
	var name string
	if err := rows.Scan(&id, &name, &population); err != nil {
		t.Fatal(err)
	}
	rows.Close()
	if id != restaurant.ID || name != "Luigi's" || population != 42 {
		t.Fatalf("parent row = %d %q %d", id, name, population)
	}
	rows, err = connection.Query(ctx, `SELECT mti_place_ptr_id, serves_pizza FROM mti_restaurants WHERE mti_place_ptr_id = ?`, restaurant.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !rows.Next() {
		t.Fatal("child row missing")
	}
	var link int64
	var serves int64
	if err := rows.Scan(&link, &serves); err != nil {
		t.Fatal(err)
	}
	rows.Close()
	if link != restaurant.ID || serves != 1 {
		t.Fatalf("child row = %d %d", link, serves)
	}

	// Query with inherited and child filters, ordering and values.
	loaded, err := Objects[MtiRestaurant]().Get(ctx, "ID", restaurant.ID)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Name != "Luigi's" || loaded.Population != 42 || !loaded.ServesPizza {
		t.Fatalf("loaded = %+v", loaded)
	}
	filtered, err := Objects[MtiRestaurant]().Filter("Name", "Luigi's", "ServesPizza", true).All(ctx)
	if err != nil || len(filtered) != 1 || filtered[0].Population != 42 {
		t.Fatalf("filtered = %+v, %v", filtered, err)
	}
	count, err := Objects[MtiRestaurant]().Filter("Population__gte", 40).Count(ctx)
	if err != nil || count != 1 {
		t.Fatalf("count = %d, %v", count, err)
	}
	values, err := Objects[MtiRestaurant]().Values(ctx, "Name", "ServesPizza")
	if err != nil || len(values) != 1 || values[0]["name"] != "Luigi's" {
		t.Fatalf("values = %+v, %v", values, err)
	}
	// Saving updates both parent and child columns, and refresh reloads both.
	loaded.Name = "Luigi's Trattoria"
	loaded.Population = 55
	loaded.ServesPizza = false
	if err := Save(ctx, loaded); err != nil {
		t.Fatal(err)
	}
	if err := loaded.RefreshFromDB(ctx); err != nil {
		t.Fatal(err)
	}
	if loaded.Name != "Luigi's Trattoria" || loaded.Population != 55 || loaded.ServesPizza {
		t.Fatalf("refreshed = %+v", loaded)
	}
	parent, err := Objects[MtiPlace]().Get(ctx, "ID", loaded.ID)
	if err != nil || parent.Name != "Luigi's Trattoria" || parent.Population != 55 {
		t.Fatalf("parent after save = %+v, %v", parent, err)
	}
	// Bulk queryset update touches both inherited and child columns.
	second := &MtiRestaurant{ServesPizza: true}
	second.Name = "Bulk Place"
	second.Population = 7
	if err := Objects[MtiRestaurant]().Create(ctx, second); err != nil {
		t.Fatal(err)
	}
	updated, err := Objects[MtiRestaurant]().Filter("Name", "unused").Update(ctx, "ServesPizza", false)
	if err != nil || updated != 0 {
		t.Fatalf("empty bulk update = %d, %v", updated, err)
	}
	if _, err := Objects[MtiPlace]().Filter("Name", "Bulk Place").Update(ctx, "Name", "Bulk Renamed"); err != nil {
		t.Fatal(err)
	}
	reloadedSecond, err := Objects[MtiRestaurant]().Get(ctx, "ID", second.ID)
	if err != nil || reloadedSecond.Name != "Bulk Renamed" {
		t.Fatalf("bulk updated child = %+v, %v", reloadedSecond, err)
	}
	if count, err := Objects[MtiRestaurant]().Filter("Name__startswith", "Bulk").Delete(ctx); err != nil || count != 1 {
		t.Fatalf("bulk delete count = %d, %v", count, err)
	}
	if _, err := Objects[MtiPlace]().Get(ctx, "ID", second.ID); err == nil {
		t.Fatal("bulk delete left parent row")
	}
	// Deleting the child removes both rows.
	if err := Delete(ctx, loaded); err != nil {
		t.Fatal(err)
	}
	if loaded.ID != 0 {
		t.Fatalf("delete did not clear ID: %d", loaded.ID)
	}
	if _, err := Objects[MtiPlace]().Get(ctx, "ID", id); err == nil {
		t.Fatal("parent row still exists after child delete")
	}
	if _, err := Objects[MtiRestaurant]().Get(ctx, "ID", id); err == nil {
		t.Fatal("child row still exists after delete")
	}
}

func TestMultiTableInheritanceSchemaSpread(t *testing.T) {
	schema, err := SchemaFor[MtiRestaurant]()
	if err != nil {
		t.Fatal(err)
	}
	if schema.Table != "mti_restaurants" {
		t.Fatalf("table = %q", schema.Table)
	}
	if len(schema.Fields) == 0 || schema.Fields[0].Column != "mti_place_ptr_id" || !schema.Fields[0].PrimaryKey {
		t.Fatalf("first schema field = %+v", schema.Fields)
	}
	if schema.Fields[0].TargetTable != "mti_places" || schema.Fields[0].TargetColumn != "id" || schema.Fields[0].OnDelete != "CASCADE" {
		t.Fatalf("parent link = %+v", schema.Fields[0])
	}
	inherited, persisted := 0, 0
	for _, field := range schema.Fields {
		if field.Inherited {
			inherited++
			if field.PrimaryKey {
				t.Fatalf("inherited field marked primary key: %+v", field)
			}
		} else {
			persisted++
		}
	}
	if inherited != 3 || persisted != 2 {
		t.Fatalf("schema fields inherited=%d persisted=%d: %+v", inherited, persisted, schema.Fields)
	}
}
