package auth

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/rroblf01/foundry/v3/db/postgres"
	"github.com/rroblf01/foundry/v3/db/sqlite"
	"github.com/rroblf01/foundry/v3/internal/testenv"
	"github.com/rroblf01/foundry/v3/migrations"
)

func prerequisiteMigration() *migrations.Migration {
	return &migrations.Migration{
		App:  "prereqauth",
		Name: "0001_initial",
		Operations: []migrations.Operation{
			migrations.CreateModel{
				Name:  "PrereqAuthItem",
				Table: "prereq_auth_items",
				Fields: []migrations.FieldDef{
					{Name: "ID", Column: "id", Type: "BigAutoField", SQLType: "bigserial", PrimaryKey: true, Auto: true},
					{Name: "User", Column: "user_id", Type: "ForeignKey", SQLType: "bigint",
						TargetTable: "auth_user", TargetColumn: "id", OnDelete: "CASCADE"},
				},
			},
		},
	}
}

func TestPrerequisiteOwnsAuthTables(t *testing.T) {
	tables := make(map[string]bool)
	for _, table := range migrations.PrerequisiteTables() {
		tables[table] = true
	}
	for _, table := range installTableNames {
		if !tables[table] {
			t.Errorf("prerequisite tables missing %q: %v", table, migrations.PrerequisiteTables())
		}
	}
}

func TestMigrationSkipsPrerequisiteOwnedTables(t *testing.T) {
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "skip-prereq.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	migration := &migrations.Migration{
		App:  "prereqskip",
		Name: "0001_initial",
		Operations: []migrations.Operation{
			migrations.CreateModel{
				Name:  "User",
				Table: "auth_user",
				Fields: []migrations.FieldDef{
					{Name: "ID", Column: "id", Type: "BigAutoField", SQLType: "bigserial", PrimaryKey: true, Auto: true},
					{Name: "Username", Column: "username", Type: "CharField", SQLType: "text"},
				},
			},
			migrations.CreateJoinTable{
				Model: "User",
				JoinTable: migrations.JoinTableDef{
					Name: "UserGroups", Table: "auth_user_groups", OwnerTable: "auth_user", OwnerColumn: "user_id",
					OwnerPrimaryKey: "id", OwnerColumnType: "bigint", TargetTable: "auth_group", TargetColumn: "group_id",
					TargetPrimaryKey: "id", TargetColumnType: "bigint",
				},
			},
			migrations.CreateModel{
				Name:  "PrereqSkipItem",
				Table: "prereq_skip_items",
				Fields: []migrations.FieldDef{
					{Name: "ID", Column: "id", Type: "BigAutoField", SQLType: "bigserial", PrimaryKey: true, Auto: true},
				},
			},
		},
	}
	if _, err := migrations.Apply(context.Background(), connection, []*migrations.Migration{migration}); err != nil {
		t.Fatal(err)
	}
	if _, ok := connection.Table("auth_user"); !ok {
		t.Fatal("auth_user missing after migration")
	}
	if _, ok := connection.Table("prereq_skip_items"); !ok {
		t.Fatal("application table missing after migration")
	}
}

func TestMigrateInstallsAuthPrerequisitesSQLite(t *testing.T) {
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "prereq.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	if _, ok := connection.Table("auth_user"); ok {
		t.Fatal("auth_user unexpectedly exists before migration")
	}
	if _, err := migrations.Apply(context.Background(), connection, []*migrations.Migration{prerequisiteMigration()}); err != nil {
		t.Fatal(err)
	}
	if _, ok := connection.Table("auth_user"); !ok {
		t.Fatal("auth_user was not created before applying migrations")
	}
	if _, ok := connection.Table("prereq_auth_items"); !ok {
		t.Fatal("application table was not created")
	}
}

func TestMigrateInstallsAuthPrerequisitesPostgres(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		testenv.Skip(t, "TEST_DATABASE_URL", "set TEST_DATABASE_URL to run PostgreSQL auth tests")
	}
	ctx := context.Background()
	pool, err := postgres.OpenDSN(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	var exists bool
	rows, err := pool.Query(ctx, `SELECT to_regclass('public.auth_user') IS NOT NULL`)
	if err != nil {
		t.Fatal(err)
	}
	if rows.Next() {
		if err := rows.Scan(&exists); err != nil {
			rows.Close()
			t.Fatal(err)
		}
	}
	rows.Close()
	if exists {
		t.Skip("auth_user already exists; prerequisite creation is covered by the SQLite test")
	}
	_, _ = pool.Exec(ctx, `DROP TABLE IF EXISTS prereq_auth_items`)
	_, _ = pool.Exec(ctx, `DELETE FROM foundry_migrations WHERE app = 'prereqauth'`)
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DROP TABLE IF EXISTS prereq_auth_items`)
		_, _ = pool.Exec(context.Background(), `DELETE FROM foundry_migrations WHERE app = 'prereqauth'`)
	})
	if _, err := migrations.Apply(ctx, pool, []*migrations.Migration{prerequisiteMigration()}); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO prereq_auth_items (user_id) VALUES (999999)`); err == nil {
		t.Fatal("foreign key to auth_user was not enforced")
	}
}
