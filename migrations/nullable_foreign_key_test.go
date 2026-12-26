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

func TestFieldColumnTypeNormalizesRelationSerial(t *testing.T) {
	cases := []struct {
		dialect string
		field   FieldDef
		want    string
	}{
		{
			dialect: "postgres",
			field:   FieldDef{Type: "ForeignKey", SQLType: "bigserial", TargetTable: "parents", TargetColumn: "id", Null: true},
			want:    "bigint",
		},
		{
			dialect: "postgres",
			field:   FieldDef{Type: "OneToOne", SQLType: "serial", TargetTable: "parents", TargetColumn: "id"},
			want:    "integer",
		},
		{
			dialect: "postgres",
			field:   FieldDef{Type: "BigAutoField", SQLType: "bigserial", PrimaryKey: true, Auto: true},
			want:    "bigserial",
		},
	}
	for _, tc := range cases {
		if got := fieldColumnType(tc.dialect, tc.field); got != tc.want {
			t.Errorf("fieldColumnType(%s, %+v) = %q, want %q", tc.dialect, tc.field, got, tc.want)
		}
	}
}

func TestDetectRelationSQLTypeAcceptsLegacySerial(t *testing.T) {
	current := []orm.SchemaModel{{
		Name:     "Child",
		Table:    "legacy_children",
		AppLabel: "legacy",
		Fields: []orm.SchemaField{
			{Name: "ID", Column: "id", Type: "BigAutoField", SQLType: "bigserial", PrimaryKey: true, Auto: true},
			{Name: "Parent", Column: "parent_id", Type: "ForeignKey", SQLType: "bigint", Null: true,
				TargetTable: "legacy_parents", TargetColumn: "id", OnDelete: "CASCADE"},
		},
	}}
	state := NewState()
	if err := state.Apply([]Operation{CreateModel{
		Name:  "Child",
		Table: "legacy_children",
		Fields: []FieldDef{
			{Name: "ID", Column: "id", Type: "BigAutoField", SQLType: "bigserial", PrimaryKey: true, Auto: true},
			{Name: "Parent", Column: "parent_id", Type: "ForeignKey", SQLType: "bigserial", Null: true,
				TargetTable: "legacy_parents", TargetColumn: "id", OnDelete: "CASCADE"},
		},
	}}); err != nil {
		t.Fatal(err)
	}
	if operations := Detect(current, state); len(operations) != 0 {
		t.Fatalf("legacy serial relation detected as change: %v", operations)
	}
}

func TestNullableForeignKeyMigrationSQLite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nullable_fk.db")
	connection, err := sqlite.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	ctx := context.Background()
	migration := nullableForeignKeyMigration("nullable_fk_sqlite")
	if _, err := Apply(ctx, connection, []*Migration{migration}); err != nil {
		t.Fatal(err)
	}
	columns, err := connection.Columns("nullable_fk_children")
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, column := range columns {
		if column.Name != "parent_id" {
			continue
		}
		found = true
		if column.NotNull {
			t.Fatalf("parent_id was created NOT NULL: %+v", column)
		}
	}
	if !found {
		t.Fatal("parent_id column missing")
	}
}

func nullableForeignKeyMigration(app string) *Migration {
	return &Migration{
		App:  app,
		Name: "0001_initial",
		Operations: []Operation{
			CreateModel{
				Name:  "NullableFKParent",
				Table: "nullable_fk_parents",
				Fields: []FieldDef{
					{Name: "ID", Column: "id", Type: "BigAutoField", SQLType: "bigserial", PrimaryKey: true, Auto: true},
					{Name: "Name", Column: "name", Type: "TextField", SQLType: "text"},
				},
			},
			CreateModel{
				Name:  "NullableFKChild",
				Table: "nullable_fk_children",
				Fields: []FieldDef{
					{Name: "ID", Column: "id", Type: "BigAutoField", SQLType: "bigserial", PrimaryKey: true, Auto: true},
					{Name: "Parent", Column: "parent_id", Type: "ForeignKey", SQLType: "bigserial", Null: true,
						TargetTable: "nullable_fk_parents", TargetColumn: "id", OnDelete: "CASCADE"},
				},
			},
		},
	}
}

func TestNullableForeignKeyMigrationPostgres(t *testing.T) {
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
	for _, table := range []string{"nullable_fk_children", "nullable_fk_parents"} {
		_, _ = pool.Exec(ctx, "DROP TABLE IF EXISTS "+table)
	}
	_, _ = pool.Exec(ctx, `DELETE FROM foundry_migrations WHERE app = 'nullable_fk_pg'`)
	t.Cleanup(func() {
		for _, table := range []string{"nullable_fk_children", "nullable_fk_parents"} {
			_, _ = pool.Exec(context.Background(), "DROP TABLE IF EXISTS "+table)
		}
		_, _ = pool.Exec(context.Background(), `DELETE FROM foundry_migrations WHERE app = 'nullable_fk_pg'`)
	})
	if _, err := Apply(ctx, pool, []*Migration{nullableForeignKeyMigration("nullable_fk_pg")}); err != nil {
		t.Fatal(err)
	}
	rows, err := pool.Query(ctx, `SELECT data_type, is_nullable FROM information_schema.columns
		WHERE table_name = 'nullable_fk_children' AND column_name = 'parent_id'`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	if !rows.Next() {
		t.Fatal("parent_id metadata missing")
	}
	var dataType, isNullable string
	if err := rows.Scan(&dataType, &isNullable); err != nil {
		t.Fatal(err)
	}
	if dataType != "bigint" || isNullable != "YES" {
		t.Fatalf("parent_id metadata = %s / %s, want bigint / YES", dataType, isNullable)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO nullable_fk_parents (id, name) VALUES (1, 'parent')`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO nullable_fk_children (id, parent_id) VALUES (1, NULL)`); err != nil {
		t.Fatalf("nullable foreign key rejected NULL: %v", err)
	}
}
