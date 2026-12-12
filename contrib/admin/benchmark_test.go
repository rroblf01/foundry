package admin

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/rroblf01/foundry/db/sqlite"
	"github.com/rroblf01/foundry/orm"
)

func BenchmarkAdminChangelist(b *testing.B) {
	connection, err := sqlite.Open(filepath.Join(b.TempDir(), "benchmark.db"))
	if err != nil {
		b.Fatal(err)
	}
	defer connection.Close()
	restore := orm.SetDatabase(connection)
	defer restore()
	ctx := context.Background()
	if _, err := connection.Exec(ctx,
		`CREATE TABLE admin_items (id INTEGER PRIMARY KEY, name TEXT NOT NULL, active INTEGER NOT NULL, created TEXT NOT NULL)`); err != nil {
		b.Fatal(err)
	}
	items := make([]adminItem, 10000)
	for i := range items {
		items[i].Name = "item"
		items[i].Active = i%2 == 0
	}
	if err := orm.BulkCreate(ctx, items); err != nil {
		b.Fatal(err)
	}
	admin, ok := Lookup("admin", "adminitem")
	if !ok {
		b.Fatal("adminItem is not registered")
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		rows, total, err := admin.listRows(ctx, listQuery{
			Limit:   50,
			Offset:  500,
			Columns: admin.Options.ListDisplay,
		})
		if err != nil {
			b.Fatal(err)
		}
		if total != 10000 || len(rows) != 50 {
			b.Fatalf("rows = %d, total = %d", len(rows), total)
		}
	}
}
