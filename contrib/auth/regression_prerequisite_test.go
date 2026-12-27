package auth

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/rroblf01/foundry/v3/db/sqlite"
	"github.com/rroblf01/foundry/v3/migrations"
)

func TestApplyFakeSkipsPrerequisiteDDL(t *testing.T) {
	DisconnectPermissionSync()
	t.Cleanup(ConnectPermissionSync)
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "fake_prereq.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	ctx := context.Background()
	migration := &migrations.Migration{App: "fake_prereq", Name: "0001_initial", Operations: []migrations.Operation{
		migrations.RunSQL{SQL: "CREATE TABLE fake_prereq_items (id INTEGER PRIMARY KEY)"},
	}}
	if _, err := migrations.ApplyWithOptions(ctx, connection, []*migrations.Migration{migration}, migrations.ApplyOptions{Fake: true}); err != nil {
		t.Fatal(err)
	}
	if _, ok := connection.Table("fake_prereq_items"); ok {
		t.Fatal("fake migration executed its DDL")
	}
	if _, ok := connection.Table("auth_user"); ok {
		t.Fatal("fake migration executed prerequisite DDL")
	}
}

func TestUnapplyDoesNotDropPrerequisiteOwnedTable(t *testing.T) {
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "unapply_prereq.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	ctx := context.Background()
	migration := &migrations.Migration{App: "unapply_prereq", Name: "0001_initial", Operations: []migrations.Operation{
		migrations.CreateModel{Name: "User", Table: "auth_user", Fields: []migrations.FieldDef{
			{Name: "ID", Column: "id", Type: "BigAutoField", SQLType: "bigserial", PrimaryKey: true, Auto: true},
			{Name: "Username", Column: "username", Type: "CharField", SQLType: "text"},
		}},
		migrations.CreateModel{Name: "UnapplyItem", Table: "unapply_prereq_items", Fields: []migrations.FieldDef{
			{Name: "ID", Column: "id", Type: "BigAutoField", SQLType: "bigserial", PrimaryKey: true, Auto: true},
		}},
	}}
	if _, err := migrations.Apply(ctx, connection, []*migrations.Migration{migration}); err != nil {
		t.Fatal(err)
	}
	if _, ok := connection.Table("auth_user"); !ok {
		t.Fatal("auth_user missing after forward apply")
	}
	if _, err := migrations.Unapply(ctx, connection, []*migrations.Migration{migration}, migration.App); err != nil {
		t.Fatal(err)
	}
	if _, ok := connection.Table("auth_user"); !ok {
		t.Fatal("Unapply dropped prerequisite-owned auth_user")
	}
	if _, ok := connection.Table("unapply_prereq_items"); ok {
		t.Fatal("Unapply did not drop the migration-owned table")
	}
}
