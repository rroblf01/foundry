package migrations

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/rroblf01/foundry/v3/db/sqlite"
	"github.com/rroblf01/foundry/v3/orm"
)

func TestSQLiteUniqueConstraintsAreEnforced(t *testing.T) {
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "unique.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	restore := orm.SetDatabase(connection)
	defer restore()
	create := &Migration{
		App: "uniquesqlite", Name: "0001_initial",
		Operations: []Operation{CreateModel{
			Name:  "UniqueItem",
			Table: "unique_items",
			Fields: []FieldDef{
				{Name: "ID", Column: "id", Type: "BigAutoField", SQLType: "BIGSERIAL", PrimaryKey: true, Auto: true},
				{Name: "Code", Column: "code", Type: "CharField", SQLType: "VARCHAR(20)", MaxLength: 20, Unique: true},
				{Name: "Tenant", Column: "tenant", Type: "CharField", SQLType: "VARCHAR(20)", MaxLength: 20},
				{Name: "Slot", Column: "slot", Type: "IntegerField", SQLType: "INTEGER"},
			},
			UniqueTogether: [][]string{{"Tenant", "Slot"}},
		}},
	}
	ctx := context.Background()
	if _, err := Apply(ctx, connection, []*Migration{create}); err != nil {
		t.Fatal(err)
	}
	if _, err := connection.Exec(ctx, `INSERT INTO unique_items (code, tenant, slot) VALUES ('a', 't1', 1)`); err != nil {
		t.Fatal(err)
	}
	if _, err := connection.Exec(ctx, `INSERT INTO unique_items (code, tenant, slot) VALUES ('a', 't1', 2)`); err == nil {
		t.Fatal("duplicate unique column accepted")
	}
	if _, err := connection.Exec(ctx, `INSERT INTO unique_items (code, tenant, slot) VALUES ('b', 't1', 1)`); err == nil {
		t.Fatal("duplicate unique_together accepted")
	}
	if _, err := connection.Exec(ctx, `INSERT INTO unique_items (code, tenant, slot) VALUES ('b', 't1', 2)`); err != nil {
		t.Fatalf("distinct pair rejected: %v", err)
	}
}
