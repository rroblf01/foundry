package migrations

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v3/apps"
	"github.com/rroblf01/foundry/v3/db"
	"github.com/rroblf01/foundry/v3/db/mysql"
	"github.com/rroblf01/foundry/v3/db/postgres"
	"github.com/rroblf01/foundry/v3/internal/cli"
	"github.com/rroblf01/foundry/v3/internal/testenv"
	"github.com/rroblf01/foundry/v3/orm"
)

func migrationTableExists(ctx context.Context, connection db.DB, table string) (bool, error) {
	return tableExistsForMigration(ctx, connection, table)
}

func fakeMigration(app, table string) *Migration {
	return &Migration{
		App:  app,
		Name: "0001_initial",
		Operations: []Operation{CreateModel{
			Name:  "Fake" + strings.ReplaceAll(table, "_", ""),
			Table: table,
			Fields: []FieldDef{
				{Name: "ID", Column: "id", Type: "BigAutoField", SQLType: "BIGINT", PrimaryKey: true, Auto: true},
				{Name: "Name", Column: "name", Type: "CharField", SQLType: "VARCHAR(100)", MaxLength: 100},
			},
		}},
	}
}

func TestApplyFake(t *testing.T) {
	connection := sqliteMigrationDB(t)
	ctx := context.Background()
	app := fmt.Sprintf("fake_sqlite_%d", time.Now().UnixNano())
	migration := fakeMigration(app, "fake_sqlite_items")
	applied, err := ApplyWithOptions(ctx, connection, []*Migration{migration}, ApplyOptions{Fake: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(applied) != 1 || !applied[0].Faked || applied[0].Name != app+".0001_initial" {
		t.Fatalf("applied = %+v", applied)
	}
	exists, err := migrationTableExists(ctx, connection, "fake_sqlite_items")
	if err != nil || exists {
		t.Fatalf("table exists after fake = %v, %v", exists, err)
	}
	records, err := Applied(ctx, connection)
	if err != nil || !records[app+".0001_initial"] {
		t.Fatalf("records = %v, %v", records, err)
	}
}

func TestApplyFakeInitial(t *testing.T) {
	connection := sqliteMigrationDB(t)
	ctx := context.Background()
	app := fmt.Sprintf("fake_initial_sqlite_%d", time.Now().UnixNano())
	migration := fakeMigration(app, "fake_initial_items")
	if _, err := connection.Exec(ctx, `CREATE TABLE fake_initial_items (id INTEGER PRIMARY KEY, name TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	applied, err := ApplyWithOptions(ctx, connection, []*Migration{migration}, ApplyOptions{FakeInitial: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(applied) != 1 || !applied[0].Faked {
		t.Fatalf("applied = %+v", applied)
	}
	records, err := Applied(ctx, connection)
	if err != nil || !records[app+".0001_initial"] {
		t.Fatalf("records = %v, %v", records, err)
	}
}

func TestMigrationLock(t *testing.T) {
	connection := sqliteMigrationDB(t)
	ctx := context.Background()
	lock := &MigrationLock{DB: connection, TTL: time.Hour}
	release, err := lock.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := lock.Acquire(ctx); !errors.Is(err, ErrLocked) {
		t.Fatalf("second acquire = %v", err)
	}
	release()
	second, err := lock.Acquire(ctx)
	if err != nil {
		t.Fatalf("acquire after release = %v", err)
	}
	second()

	stale := &MigrationLock{DB: connection, TTL: time.Millisecond}
	release, err = stale.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	_ = release
	time.Sleep(5 * time.Millisecond)
	replacement, err := stale.Acquire(ctx)
	if err != nil {
		t.Fatalf("stale lock was not replaced: %v", err)
	}
	replacement()
}

func TestApplyFakePostgres(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		testenv.Skip(t, "TEST_DATABASE_URL", "set TEST_DATABASE_URL to run PostgreSQL fake tests")
	}
	ctx := context.Background()
	pool, err := postgres.OpenDSN(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	testFakeBackend(t, pool, "fake_pg_items")
}

func TestApplyFakeMySQL(t *testing.T) {
	dsn := os.Getenv("TEST_MYSQL_URL")
	if dsn == "" {
		testenv.Skip(t, "TEST_MYSQL_URL", "set TEST_MYSQL_URL to run MySQL fake tests")
	}
	ctx := context.Background()
	pool, err := mysql.OpenDSN(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	testFakeBackend(t, pool, "fake_mysql_items")
}

func testFakeBackend(t *testing.T, connection db.DB, table string) {
	t.Helper()
	ctx := context.Background()
	app := fmt.Sprintf("fake_%s_%d", connection.Dialect().Name(), time.Now().UnixNano())
	_, _ = connection.Exec(ctx, "DROP TABLE IF EXISTS "+table)
	migration := fakeMigration(app, table)
	applied, err := ApplyWithOptions(ctx, connection, []*Migration{migration}, ApplyOptions{Fake: true})
	if err != nil || len(applied) != 1 || !applied[0].Faked {
		t.Fatalf("fake = %+v, %v", applied, err)
	}
	exists, err := migrationTableExists(ctx, connection, table)
	if err != nil || exists {
		t.Fatalf("table exists = %v, %v", exists, err)
	}

	app = fmt.Sprintf("fake_initial_%s_%d", connection.Dialect().Name(), time.Now().UnixNano())
	if _, err := connection.Exec(ctx, "CREATE TABLE "+table+" (id BIGINT PRIMARY KEY, name TEXT NOT NULL)"); err != nil {
		t.Fatal(err)
	}
	migration = fakeMigration(app, table)
	applied, err = ApplyWithOptions(ctx, connection, []*Migration{migration}, ApplyOptions{FakeInitial: true})
	if err != nil || len(applied) != 1 || !applied[0].Faked {
		t.Fatalf("fake initial = %+v, %v", applied, err)
	}
	_, _ = connection.Exec(ctx, "DROP TABLE IF EXISTS "+table)
}

func TestOptimizeMigrationCommand(t *testing.T) {
	dir := t.TempDir()
	app := fmt.Sprintf("example.com/optapp%d", time.Now().UnixNano())
	label := fmt.Sprintf("optapp%d", time.Now().UnixNano())
	if err := apps.Register(apps.Config{Name: app, Label: label, Path: dir}); err != nil {
		t.Fatal(err)
	}
	operations := []Operation{
		AddField{Model: "Thing", Field: FieldDef{Name: "Temp", Column: "temp", Type: "CharField", SQLType: "VARCHAR(20)", Null: true}},
		RemoveField{Model: "Thing", Field: "Temp"},
		AddField{Model: "Thing", Field: FieldDef{Name: "Name", Column: "name", Type: "CharField", SQLType: "VARCHAR(100)"}},
	}
	Register(label, "0001_initial", operations)
	source, err := GenerateWithDependencies(label, "0001_initial", operations, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := WriteFile(dir, "0001_initial.go", source); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	env := &cli.Env{Out: &out}
	if err := runOptimizeMigration(context.Background(), env, []string{label, "0001_initial"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "Optimized") {
		t.Fatalf("output = %q", out.String())
	}
	if _, err := os.Stat(filepath.Join(dir, "migrations", "0001_initial.go.bak")); err != nil {
		t.Fatalf("backup missing: %v", err)
	}
	optimized, err := os.ReadFile(filepath.Join(dir, "migrations", "0001_initial.go"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(optimized), `"Temp"`) {
		t.Fatalf("temporary field was not optimized:\n%s", optimized)
	}
	if err := runOptimizeMigration(context.Background(), env, []string{label, "0001_initial"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "No optimization needed") {
		t.Fatalf("second output = %q", out.String())
	}
	if err := runOptimizeMigration(context.Background(), env, []string{label, "0001_initial", "--check"}); err != nil {
		t.Fatal(err)
	}
	if err := runOptimizeMigration(context.Background(), env, []string{"missing", "0001"}); err == nil {
		t.Fatal("unknown app accepted")
	}
	if err := runOptimizeMigration(context.Background(), env, []string{label, "0009"}); err == nil {
		t.Fatal("unknown migration accepted")
	}
}

func TestMigrateCommandFakeFlags(t *testing.T) {
	connection := sqliteMigrationDB(t)
	restore := orm.SetDatabase(connection)
	defer restore()
	env := &cli.Env{Out: io.Discard}
	if err := runMigrate(context.Background(), env, []string{"--fake", "--plan"}); err == nil {
		t.Fatal("--fake --plan accepted")
	}
	if err := runMigrate(context.Background(), env, []string{"--fake-initial", "--rollback", "1"}); err == nil {
		t.Fatal("--fake-initial --rollback accepted")
	}
	if err := runMigrate(context.Background(), env, []string{"--fake", "missingapp"}); err == nil {
		t.Fatal("unknown app accepted")
	}
}

func TestMigrateCommandFake(t *testing.T) {
	connection := sqliteMigrationDB(t)
	restore := orm.SetDatabase(connection)
	defer restore()
	app := fmt.Sprintf("cmd_fake_%d", time.Now().UnixNano())
	table := "cmd_fake_items"
	migration := fakeMigration(app, table)
	Register(app, migration.Name, migration.Operations)
	var out bytes.Buffer
	env := &cli.Env{Out: &out}
	if err := runMigrate(context.Background(), env, []string{app, "--fake"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "Faked "+app+".0001_initial") {
		t.Fatalf("output = %q", out.String())
	}
	exists, err := tableExistsForMigration(context.Background(), connection, table)
	if err != nil || exists {
		t.Fatalf("table exists after command fake = %v, %v", exists, err)
	}
	out.Reset()
	if err := runMigrate(context.Background(), env, []string{app, "--fake-initial"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "No migrations to apply") {
		t.Fatalf("second output = %q", out.String())
	}
}
