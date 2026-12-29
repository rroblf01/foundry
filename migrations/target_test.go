package migrations

import (
	"context"
	"path/filepath"
	"slices"
	"testing"

	"github.com/rroblf01/foundry/v3/db/sqlite"
)

func TestMigrateTo(t *testing.T) {
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "target.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	ctx := context.Background()
	table := func(app, name, table string, dependencies ...Dependency) *Migration {
		return &Migration{App: app, Name: name, Dependencies: dependencies, Operations: []Operation{
			CreateModel{Name: table, Table: table, Fields: []FieldDef{
				{Name: "ID", Column: "id", Type: "BigAutoField", SQLType: "bigserial", PrimaryKey: true, Auto: true},
			}},
		}}
	}
	all := []*Migration{
		table("shop", "0001_initial", "shop_a"),
		table("shop", "0002_b", "shop_b", Dependency{App: "shop", Name: "0001_initial"}),
		table("shop", "0003_c", "shop_c", Dependency{App: "shop", Name: "0002_b"}),
		table("cart", "0001_initial", "cart_a", Dependency{App: "shop", Name: "0002_b"}),
	}
	run := func(target string, wantApplied, wantUnapplied []string) {
		t.Helper()
		newly, unapplied, err := MigrateTo(ctx, connection, all, "shop", target, ApplyOptions{})
		if err != nil {
			t.Fatalf("%s: %v", target, err)
		}
		var names []string
		for _, migration := range newly {
			names = append(names, migration.Name)
		}
		if !slices.Equal(names, wantApplied) || !slices.Equal(unapplied, wantUnapplied) {
			t.Fatalf("%s: applied %v, unapplied %v", target, names, unapplied)
		}
	}
	run("0002", []string{"shop.0001_initial", "shop.0002_b"}, nil)
	if _, err := Apply(ctx, connection, all); err != nil {
		t.Fatal(err)
	}
	// Going back also reverts the other app that depends on a removed migration.
	run("0001_initial", nil, []string{"cart.0001_initial", "shop.0003_c", "shop.0002_b"})
	run("zero", nil, []string{"shop.0001_initial"})
	run("zero", nil, nil)
	for _, bad := range []string{"0009", "000"} {
		if _, _, err := MigrateTo(ctx, connection, all, "shop", bad, ApplyOptions{}); err == nil {
			t.Errorf("target %q accepted", bad)
		}
	}
}
