package orm

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/rroblf01/foundry/v3/db"
	"github.com/rroblf01/foundry/v3/db/mysql"
	"github.com/rroblf01/foundry/v3/db/postgres"
	"github.com/rroblf01/foundry/v3/db/sqlite"
)

type bulkStock struct {
	Model
	Sku  string `foundry:"CharField,max_length=40,unique"`
	Qty  int    `foundry:"IntegerField"`
	Note string `foundry:"CharField,max_length=40"`
}

func (bulkStock) Meta() Meta { return Meta{TableName: "bulk_stocks", Ordering: []string{"sku"}} }

func init() { _ = TryRegister[bulkStock]() }

func checkBulkOptions(t *testing.T, connection db.DB, serial string) {
	t.Helper()
	t.Cleanup(SetDatabase(connection))
	ctx := context.Background()
	for _, statement := range []string{
		`DROP TABLE IF EXISTS bulk_stocks`,
		`CREATE TABLE bulk_stocks (id ` + serial + `, sku VARCHAR(40) NOT NULL UNIQUE, qty INTEGER NOT NULL, note VARCHAR(40) NOT NULL)`,
	} {
		if _, err := connection.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	state := func(want string) {
		t.Helper()
		items, err := Objects[bulkStock]().All(ctx)
		if err != nil {
			t.Fatal(err)
		}
		got := ""
		for _, item := range items {
			got += fmt.Sprintf("%s:%d:%s ", item.Sku, item.Qty, item.Note)
		}
		if got != want {
			t.Errorf("rows = %q, want %q", got, want)
		}
	}
	first := []bulkStock{{Sku: "a", Qty: 1, Note: "old"}, {Sku: "b", Qty: 2, Note: "old"}, {Sku: "c", Qty: 3, Note: "old"}}
	if err := BulkCreate(ctx, first, BulkOptions{BatchSize: 2}); err != nil {
		t.Fatal(err)
	}
	for _, item := range first {
		stored, err := Objects[bulkStock]().Get(ctx, "sku", item.Sku)
		if err != nil || stored.ID != item.ID {
			t.Errorf("id of %s = %d, stored %+v, %v", item.Sku, item.ID, stored, err)
		}
	}
	again := []bulkStock{{Sku: "a", Qty: 10, Note: "new"}, {Sku: "d", Qty: 4, Note: "new"}}
	if err := BulkCreate(ctx, again); err == nil {
		t.Error("duplicate sku must fail")
	}
	if err := BulkCreate(ctx, again, BulkOptions{IgnoreConflicts: true}); err != nil {
		t.Fatal(err)
	}
	state("a:1:old b:2:old c:3:old d:4:new ")
	upsert := []bulkStock{{Sku: "b", Qty: 20, Note: "new"}, {Sku: "e", Qty: 5, Note: "new"}}
	if err := BulkCreate(ctx, upsert, BulkOptions{UpdateFields: []string{"Qty"}, UniqueFields: []string{"Sku"}}); err != nil {
		t.Fatal(err)
	}
	state("a:1:old b:20:old c:3:old d:4:new e:5:new ")
	// A failing batch rolls back the earlier ones.
	failing := []bulkStock{{Sku: "f"}, {Sku: "g"}, {Sku: "a"}}
	if err := BulkCreate(ctx, failing, BulkOptions{BatchSize: 2}); err == nil {
		t.Error("batched duplicate must fail")
	}
	state("a:1:old b:20:old c:3:old d:4:new e:5:new ")
	for _, invalid := range []BulkOptions{
		{UpdateFields: []string{"Qty"}},
		{UniqueFields: []string{"Sku"}},
		{IgnoreConflicts: true, UpdateFields: []string{"Qty"}, UniqueFields: []string{"Sku"}},
		{UpdateFields: []string{"Nope"}, UniqueFields: []string{"Sku"}},
	} {
		if err := BulkCreate(ctx, upsert, invalid); err == nil {
			t.Errorf("options %+v must be rejected", invalid)
		}
	}
}

func TestBulkCreateOptions(t *testing.T) {
	ctx := context.Background()
	t.Run("sqlite", func(t *testing.T) {
		connection, err := sqlite.Open(filepath.Join(t.TempDir(), "bulk.db"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = connection.Close() })
		checkBulkOptions(t, connection, "INTEGER PRIMARY KEY")
	})
	t.Run("postgres", func(t *testing.T) {
		url := os.Getenv("TEST_DATABASE_URL")
		if url == "" {
			t.Skip("TEST_DATABASE_URL not set")
		}
		connection, err := postgres.OpenDSN(ctx, url)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = connection.Close() })
		checkBulkOptions(t, connection, "BIGSERIAL PRIMARY KEY")
	})
	t.Run("mysql", func(t *testing.T) {
		url := os.Getenv("TEST_MYSQL_URL")
		if url == "" {
			t.Skip("TEST_MYSQL_URL not set")
		}
		connection, err := mysql.OpenDSN(ctx, url)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = connection.Close() })
		checkBulkOptions(t, connection, "BIGINT AUTO_INCREMENT PRIMARY KEY")
	})
}
