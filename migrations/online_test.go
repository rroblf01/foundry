package migrations

import (
	"context"
	"errors"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v3/db/postgres"
	"github.com/rroblf01/foundry/v3/internal/query"
	"github.com/rroblf01/foundry/v3/internal/testenv"
)

func TestConcurrentIndexGenerationAndSQLiteRejection(t *testing.T) {
	source, err := GenerateWithDependencies("shop", "0002_idx", []Operation{
		CreateIndex{Table: "shop_items", Name: "shop_items_name_idx", Fields: []string{"name"}, Concurrently: true},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(source), "Concurrently: true") {
		t.Fatalf("generated source missing Concurrently: %s", source)
	}
	connection := sqliteMigrationDB(t)
	ctx := context.Background()
	if _, err := connection.Exec(ctx, `CREATE TABLE shop_items (id INTEGER PRIMARY KEY, name TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	migration := &Migration{App: "shop", Name: "0001_idx", Operations: []Operation{
		CreateIndex{Table: "shop_items", Name: "shop_items_name_idx", Fields: []string{"name"}, Concurrently: true},
	}}
	if _, err := Apply(ctx, connection, []*Migration{migration}); err == nil || !strings.Contains(err.Error(), "PostgreSQL") {
		t.Fatalf("SQLite concurrent index error = %v", err)
	}
	// PostgreSQL compiler output.
	sql, _, err := query.Compile(postgresDialectForTest{}, &query.CreateIndex{
		Table: "t", Name: "i", Columns: []string{"c"}, Concurrently: true,
	})
	if err != nil || !strings.Contains(sql, "CREATE INDEX CONCURRENTLY") {
		t.Fatalf("postgres concurrent index SQL = %q, %v", sql, err)
	}
}

type postgresDialectForTest struct{}

func (postgresDialectForTest) Name() string                  { return "postgres" }
func (postgresDialectForTest) Placeholder(n int) string      { return "$" + strconv.Itoa(n) }
func (postgresDialectForTest) QuoteIdent(name string) string { return `"` + name + `"` }
func (postgresDialectForTest) SupportsReturning() bool       { return true }
func (postgresDialectForTest) LikeOperator(bool) string      { return "LIKE" }

func TestMigrationLockWait(t *testing.T) {
	connection := sqliteMigrationDB(t)
	ctx := context.Background()
	holder := &MigrationLock{DB: connection, TTL: time.Hour}
	release, err := holder.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	waiter := &MigrationLock{DB: connection, TTL: time.Hour, Wait: 150 * time.Millisecond}
	short := &MigrationLock{DB: connection, TTL: time.Hour, Wait: 10 * time.Millisecond}
	if _, err := short.Acquire(ctx); !errors.Is(err, ErrLocked) {
		t.Fatalf("short wait error = %v", err)
	}
	done := make(chan error, 1)
	go func() {
		time.Sleep(40 * time.Millisecond)
		release()
		got, err := waiter.Acquire(ctx)
		if err == nil {
			got()
		}
		done <- err
	}()
	if err := <-done; err != nil {
		t.Fatalf("waited acquire = %v", err)
	}
	// Cancellation interrupts a wait.
	release, err = holder.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	waitCtx, cancel := context.WithTimeout(ctx, 20*time.Millisecond)
	defer cancel()
	long := &MigrationLock{DB: connection, TTL: time.Hour, Wait: time.Second}
	if _, err := long.Acquire(waitCtx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("canceled wait = %v", err)
	}
}

func TestConcurrentIndexPostgres(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		testenv.Skip(t, "TEST_DATABASE_URL", "set TEST_DATABASE_URL to run PostgreSQL concurrent index tests")
	}
	ctx := context.Background()
	pool, err := postgres.OpenDSN(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if _, err := pool.Exec(ctx, `DROP TABLE IF EXISTS migration_online_items`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(context.Background(), `DROP TABLE IF EXISTS migration_online_items`) })
	base := &Migration{App: "online", Name: "0000_base", Operations: []Operation{
		CreateModel{
			Name: "MigrationOnlineItem", Table: "migration_online_items",
			Fields: []FieldDef{
				{Name: "ID", Column: "id", Type: "BigAutoField", SQLType: "bigserial", PrimaryKey: true, Auto: true},
				{Name: "Name", Column: "name", Type: "CharField", SQLType: "varchar(100)"},
			},
		},
	}}
	migration := &Migration{App: "online", Name: "0001_index", Operations: []Operation{
		CreateIndex{Table: "migration_online_items", Name: "migration_online_items_name_idx", Fields: []string{"name"}, Concurrently: true},
	}}
	if _, err := Apply(ctx, pool, []*Migration{base, migration}); err != nil {
		t.Fatalf("apply concurrent index: %v", err)
	}
	// Applying an atomic migration with statement timeout works on PostgreSQL.
	second := &Migration{App: "online", Name: "0002_second", Operations: []Operation{
		RunSQL{SQL: `CREATE TABLE migration_online_second (id INTEGER PRIMARY KEY)`},
	}}
	if _, err := ApplyWithOptions(ctx, pool, []*Migration{base, migration, second}, ApplyOptions{StatementTimeout: 5 * time.Second}); err != nil {
		t.Fatalf("apply with statement timeout: %v", err)
	}
	if _, err := pool.Exec(ctx, `DROP TABLE IF EXISTS migration_online_second`); err != nil {
		t.Fatal(err)
	}
}
