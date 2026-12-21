package migrations

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3/db/postgres"
	"github.com/rroblf01/foundry/v3/db/sqlite"
	"github.com/rroblf01/foundry/v3/internal/testenv"
	"github.com/rroblf01/foundry/v3/orm"
)

func metadataSchemas() []orm.SchemaModel {
	parent := orm.SchemaModel{
		Name: "MetaParent", Table: "meta_parents", AppLabel: "meta",
		Fields: []orm.SchemaField{
			{Name: "ID", Column: "id", Type: "BigAutoField", SQLType: "bigserial", PrimaryKey: true, Auto: true},
			{Name: "Name", Column: "name", Type: "CharField", SQLType: "varchar(100)"},
		},
	}
	child := orm.SchemaModel{
		Name: "MetaChild", Table: "meta_children", AppLabel: "meta",
		Fields: []orm.SchemaField{
			{Name: "ID", Column: "id", Type: "BigAutoField", SQLType: "bigserial", PrimaryKey: true, Auto: true},
			{Name: "Parent", Column: "parent_id", Type: "ForeignKey", SQLType: "bigint", TargetTable: "meta_parents", TargetColumn: "id", OnDelete: "CASCADE"},
			{Name: "Code", Column: "code", Type: "CharField", SQLType: "varchar(20)"},
			{Name: "Age", Column: "age", Type: "IntegerField", SQLType: "integer"},
		},
		Constraints: []orm.Constraint{
			{Name: "meta_child_age_check", Check: "age >= 0"},
			{Name: "meta_child_code_unique", Fields: []string{"parent_id", "code"}},
		},
		GetLatestBy:           "ID",
		Permissions:           []orm.Permission{{Codename: "export", Name: "Can export"}},
		DefaultPermissions:    []string{"add", "view"},
		DefaultPermissionsSet: true,
		OrderWithRespectTo:    "Parent",
	}
	return []orm.SchemaModel{parent, child}
}

func orderedMetadataOperations() []Operation {
	operations := Detect(metadataSchemas(), NewState())
	var parents, children []Operation
	for _, operation := range operations {
		if create, ok := operation.(CreateModel); ok && create.Name == "MetaParent" {
			parents = append(parents, operation)
			continue
		}
		children = append(children, operation)
	}
	return append(parents, children...)
}

func TestDetectMetaOptionsAndConstraints(t *testing.T) {
	operations := Detect(metadataSchemas(), NewState())
	var constraints, orders, options int
	for _, operation := range operations {
		switch operation.(type) {
		case AddConstraint:
			constraints++
		case AlterOrderWithRespectTo:
			orders++
		case AlterModelOptions:
			options++
		}
	}
	if constraints != 2 || orders != 1 || options != 1 {
		t.Fatalf("operations = %#v", operations)
	}
}

func TestApplyMetaOptionsAndConstraintsSQLite(t *testing.T) {
	ctx := context.Background()
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "meta.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	operations := orderedMetadataOperations()
	migration := &Migration{App: "meta", Name: "0001_initial", Operations: operations}
	if _, err := Apply(ctx, connection, []*Migration{migration}); err != nil {
		t.Fatal(err)
	}
	statements := []string{
		`INSERT INTO meta_parents (id, name) VALUES (1, 'parent')`,
		`INSERT INTO meta_children (id, parent_id, code, age, _order) VALUES (1, 1, 'ok', 1, 0)`,
	}
	for _, statement := range statements {
		if _, err := connection.Exec(ctx, statement); err != nil {
			t.Fatalf("%s: %v", statement, err)
		}
	}
	table, ok := connection.Table("meta_children")
	if !ok || !strings.Contains(strings.ToUpper(table.SQL), "CHECK") {
		t.Fatalf("check constraint missing from SQL: %+v", table)
	}
	if _, err := connection.Exec(ctx, `INSERT INTO meta_children (id, parent_id, code, age, _order) VALUES (3, 1, 'ok', 2, 2)`); err == nil {
		t.Fatal("unique constraint was not enforced")
	}
}

func TestApplyMetaOptionsAndConstraintsPostgres(t *testing.T) {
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
	_, _ = pool.Exec(ctx, "DROP TABLE IF EXISTS meta_children")
	_, _ = pool.Exec(ctx, "DROP TABLE IF EXISTS meta_parents")
	_, _ = pool.Exec(ctx, "DELETE FROM foundry_migrations WHERE app = $1", "meta_pg")
	operations := orderedMetadataOperations()
	migration := &Migration{App: "meta_pg", Name: "0001_initial", Operations: operations}
	if _, err := Apply(ctx, pool, []*Migration{migration}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), "DROP TABLE IF EXISTS meta_children")
		_, _ = pool.Exec(context.Background(), "DROP TABLE IF EXISTS meta_parents")
	})
	if _, err := pool.Exec(ctx, `INSERT INTO meta_parents (id, name) VALUES (1, 'parent')`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO meta_children (id, parent_id, code, age, _order) VALUES (1, 1, 'ok', 1, 0)`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO meta_children (id, parent_id, code, age, _order) VALUES (2, 1, 'bad', -1, 1)`); err == nil {
		t.Fatal("PostgreSQL check constraint was not enforced")
	}
	if _, err := pool.Exec(ctx, `INSERT INTO meta_children (id, parent_id, code, age, _order) VALUES (3, 1, 'ok', 2, 2)`); err == nil {
		t.Fatal("PostgreSQL unique constraint was not enforced")
	}
}

func TestUnmanagedModelAndTablespaceMetadata(t *testing.T) {
	unmanaged := orm.SchemaModel{
		Name: "MetaUnmanaged", Table: "meta_unmanaged", AppLabel: "meta",
		Fields: []orm.SchemaField{
			{Name: "ID", Column: "id", Type: "BigAutoField", SQLType: "bigserial", PrimaryKey: true, Auto: true},
			{Name: "Name", Column: "name", Type: "CharField", SQLType: "varchar(100)"},
		},
		Unmanaged:    true,
		DbTablespace: "fast",
	}
	operations := Detect([]orm.SchemaModel{unmanaged}, NewState())
	created := false
	options := false
	for _, operation := range operations {
		switch typed := operation.(type) {
		case CreateModel:
			created = typed.Unmanaged
		case AlterModelOptions:
			options = typed.Options["managed"] == false && typed.Options["db_tablespace"] == "fast"
		}
	}
	if !created || !options {
		t.Fatalf("operations = %#v", operations)
	}

	ctx := context.Background()
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "unmanaged.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	migration := &Migration{App: "meta_unmanaged", Name: "0001_initial", Operations: operations}
	if _, err := Apply(ctx, connection, []*Migration{migration}); err != nil {
		t.Fatal(err)
	}
	if _, ok := connection.Table("meta_unmanaged"); ok {
		t.Fatal("unmanaged model created a database table")
	}
}
