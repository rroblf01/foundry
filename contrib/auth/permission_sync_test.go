package auth

import (
	"context"
	"os"
	"testing"

	"github.com/rroblf01/foundry/v3/db/postgres"
	"github.com/rroblf01/foundry/v3/internal/testenv"
	"github.com/rroblf01/foundry/v3/orm"
)

type signalSyncItem struct {
	orm.Model
	Name string `foundry:"CharField,max_length=100"`
}

func (signalSyncItem) Meta() orm.Meta {
	return orm.Meta{TableName: "signal_sync_items", AppLabel: "signalsync"}
}

func init() { _ = orm.TryRegister[signalSyncItem]() }

func assertSignalPermissions(t *testing.T, ctx context.Context) {
	t.Helper()
	contentType, err := orm.Objects[ContentType]().Filter("AppLabel", "signalsync").Filter("ModelName", "signalsyncitem").First(ctx)
	if err != nil || contentType.ID == 0 {
		t.Fatalf("content type = %+v, %v", contentType, err)
	}
	for _, action := range []string{"add", "change", "delete", "view"} {
		codename := action + "_signalsyncitem"
		if _, err := orm.Objects[Permission]().Filter("AppLabel", "signalsync").Filter("Codename", codename).First(ctx); err != nil {
			t.Fatalf("permission %s missing: %v", codename, err)
		}
	}
}

func TestSignalTriggeredPermissionSync(t *testing.T) {
	connection, ctx := setup(t)
	if _, err := connection.Exec(ctx, `CREATE TABLE IF NOT EXISTS signal_sync_items (
		id INTEGER PRIMARY KEY, name TEXT NOT NULL
	)`); err != nil {
		t.Fatal(err)
	}
	if _, err := connection.Exec(ctx, `DELETE FROM auth_permission WHERE app_label = 'signalsync'`); err != nil {
		t.Fatal(err)
	}
	if _, err := connection.Exec(ctx, `DELETE FROM auth_content_type WHERE app_label = 'signalsync'`); err != nil {
		t.Fatal(err)
	}
	item := signalSyncItem{Name: "first"}
	if err := orm.Create(ctx, &item); err != nil {
		t.Fatal(err)
	}
	assertSignalPermissions(t, ctx)
	before, err := orm.Objects[Permission]().Filter("AppLabel", "signalsync").Count(ctx)
	if err != nil || before != 4 {
		t.Fatalf("permissions = %d, %v", before, err)
	}
	item.Name = "second"
	if err := orm.Save(ctx, &item); err != nil {
		t.Fatal(err)
	}
	after, err := orm.Objects[Permission]().Filter("AppLabel", "signalsync").Count(ctx)
	if err != nil || after != before {
		t.Fatalf("idempotent permissions = %d -> %d, %v", before, after, err)
	}
}

func TestSignalTriggeredPermissionSyncPostgres(t *testing.T) {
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
	restore := orm.SetDatabase(pool)
	defer restore()
	if err := Install(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `CREATE TABLE IF NOT EXISTS signal_sync_items (
		id BIGSERIAL PRIMARY KEY, name TEXT NOT NULL
	)`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `DELETE FROM auth_permission WHERE app_label = 'signalsync'`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `DELETE FROM auth_content_type WHERE app_label = 'signalsync'`); err != nil {
		t.Fatal(err)
	}
	item := signalSyncItem{Name: "postgres"}
	if err := orm.Create(ctx, &item); err != nil {
		t.Fatal(err)
	}
	assertSignalPermissions(t, ctx)
}

// Saving must not run DDL inside the caller's transaction: MySQL would commit it.
func TestPermissionSyncStaysOutOfTransactions(t *testing.T) {
	connection, ctx := setup(t)
	ConnectPermissionSync()
	if _, err := connection.Exec(ctx, `CREATE TABLE IF NOT EXISTS signal_sync_items (
		id INTEGER PRIMARY KEY, name TEXT NOT NULL
	)`); err != nil {
		t.Fatal(err)
	}
	if _, err := connection.Exec(ctx, `DELETE FROM auth_content_type WHERE app_label = 'signalsync'`); err != nil {
		t.Fatal(err)
	}
	count := func() int64 {
		n, err := orm.Objects[ContentType]().Filter("AppLabel", "signalsync").Count(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	if err := orm.Atomic(ctx, func(ctx context.Context) error {
		return orm.Create(ctx, &signalSyncItem{Name: "inside"})
	}); err != nil {
		t.Fatal(err)
	}
	if n := count(); n != 0 {
		t.Fatalf("synchronised inside a transaction: %d content types", n)
	}
	if err := orm.Create(ctx, &signalSyncItem{Name: "outside"}); err != nil {
		t.Fatal(err)
	}
	if n := count(); n != 1 {
		t.Fatalf("content types = %d, want 1", n)
	}
}
