package migrations

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/rroblf01/foundry/v3/db/postgres"
	"github.com/rroblf01/foundry/v3/db/sqlite"
	"github.com/rroblf01/foundry/v3/internal/testenv"
	"github.com/rroblf01/foundry/v3/orm"
)

type alterFieldItem struct {
	orm.Model
	Code string `foundry:"CharField,max_length=10"`
	Note string `foundry:"TextField,null"`
}

func (alterFieldItem) Meta() orm.Meta { return orm.Meta{TableName: "alter_field_items"} }

func init() { _ = orm.TryRegister[alterFieldItem]() }

func alterFieldMigrations(t *testing.T, app string) (*Migration, *Migration, orm.SchemaModel) {
	t.Helper()
	schema, err := orm.SchemaFor[alterFieldItem]()
	if err != nil {
		t.Fatal(err)
	}
	fields := fieldsFromSchema(schema)
	for i := range fields {
		if fields[i].Name == "Code" {
			fields[i].HasDefault = true
			fields[i].Default = "old"
		}
	}
	create := &Migration{App: app, Name: "0001_initial", Operations: []Operation{CreateModel{
		Name: schema.Name, Table: schema.Table, Fields: fields, PrimaryKey: schema.PrimaryKey,
	}}}
	var altered FieldDef
	for _, field := range fields {
		if field.Name == "Code" {
			altered = field
		}
	}
	altered.SQLType = "VARCHAR(40)"
	altered.MaxLength = 40
	altered.HasDefault = true
	altered.Default = "new"
	altered.Null = false
	alter := &Migration{App: app, Name: "0002_alter", Operations: []Operation{AlterField{
		Model: schema.Name, Field: altered,
	}}}
	return create, alter, schema
}

func TestAlterFieldSQLitePreservesOptions(t *testing.T) {
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "alter_field.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	restore := orm.SetDatabase(connection)
	defer restore()
	ctx := context.Background()
	create, alter, schema := alterFieldMigrations(t, "alter_field_sqlite")
	if _, err := Apply(ctx, connection, []*Migration{create, alter}); err != nil {
		t.Fatal(err)
	}
	columns, err := connection.Columns(schema.Table)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, column := range columns {
		if column.Name != "code" {
			continue
		}
		found = true
		if column.DeclType != "TEXT" || !column.NotNull || column.DefaultSQL != "'new'" {
			t.Fatalf("column = %+v", column)
		}
	}
	if !found {
		t.Fatal("code column missing")
	}
	if _, err := connection.Exec(ctx, `INSERT INTO "alter_field_items" ("note") VALUES ('note')`); err != nil {
		t.Fatal(err)
	}
	item, err := orm.Objects[alterFieldItem]().First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if item.Code != "new" {
		t.Fatalf("default = %q", item.Code)
	}
}

func TestAlterFieldPostgresPreservesOptions(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		testenv.Skip(t, "TEST_DATABASE_URL", "set TEST_DATABASE_URL to run PostgreSQL migration tests")
	}
	ctx := context.Background()
	pool, err := postgres.OpenDSN(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	restore := orm.SetDatabase(pool)
	defer restore()
	_, _ = pool.Exec(ctx, `DROP TABLE IF EXISTS alter_field_items`)
	_, _ = pool.Exec(ctx, `DELETE FROM foundry_migrations WHERE app = 'alter_field_pg'`)
	create, alter, _ := alterFieldMigrations(t, "alter_field_pg")
	if _, err := Apply(ctx, pool, []*Migration{create, alter}); err != nil {
		t.Fatal(err)
	}
	rows, err := pool.Query(ctx, `SELECT data_type, is_nullable, column_default FROM information_schema.columns WHERE table_name = 'alter_field_items' AND column_name = 'code'`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	if !rows.Next() {
		t.Fatal("column metadata missing")
	}
	var dataType, nullable, defaultValue string
	if err := rows.Scan(&dataType, &nullable, &defaultValue); err != nil {
		t.Fatal(err)
	}
	if dataType != "character varying" || nullable != "NO" {
		t.Fatalf("column metadata = %q / %q", dataType, nullable)
	}
	if defaultValue != "'new'::character varying" && defaultValue != "'new'" {
		t.Fatalf("default = %q", defaultValue)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO alter_field_items (note) VALUES ('note')`); err != nil {
		t.Fatal(err)
	}
	item, err := orm.Objects[alterFieldItem]().First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if item.Code != "new" {
		t.Fatalf("default = %q", item.Code)
	}
	_, _ = pool.Exec(ctx, `DROP TABLE IF EXISTS alter_field_items`)
}
