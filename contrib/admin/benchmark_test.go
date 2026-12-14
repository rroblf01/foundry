package admin

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/rroblf01/foundry/v2/db"
	"github.com/rroblf01/foundry/v2/db/sqlite"
	"github.com/rroblf01/foundry/v2/internal/query"
	"github.com/rroblf01/foundry/v2/orm"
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

func BenchmarkAdminChangelistMillion(b *testing.B) {
	connection, err := sqlite.Open(filepath.Join(b.TempDir(), "benchmark-million.db"))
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
	const total = 1_000_000
	const batchSize = 10_000
	batch := make([]adminItem, batchSize)
	for start := 0; start < total; start += batchSize {
		for i := range batch {
			batch[i] = adminItem{Name: fmt.Sprintf("item-%d", start+i), Active: (start+i)%2 == 0}
		}
		if err := orm.BulkCreate(ctx, batch); err != nil {
			b.Fatal(err)
		}
	}
	admin, ok := Lookup("admin", "adminitem")
	if !ok {
		b.Fatal("adminItem is not registered")
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		rows, count, err := admin.listRows(ctx, listQuery{
			Limit:   50,
			Offset:  500_000,
			Columns: admin.Options.ListDisplay,
		})
		if err != nil {
			b.Fatal(err)
		}
		if count != total || len(rows) != 50 {
			b.Fatalf("rows = %d, total = %d", len(rows), count)
		}
	}
}

type countingDB struct {
	*sqlite.DB
	queries int
	execs   int
}

func (c *countingDB) ExecSelect(ctx context.Context, statement *query.Select) (db.Rows, error) {
	c.queries++
	return c.DB.ExecSelect(ctx, statement)
}

func (c *countingDB) Query(ctx context.Context, query string, args ...any) (db.Rows, error) {
	c.queries++
	return c.DB.Query(ctx, query, args...)
}

func (c *countingDB) Exec(ctx context.Context, query string, args ...any) (db.Result, error) {
	c.execs++
	return c.DB.Exec(ctx, query, args...)
}

func TestAdminChangelistQueryBudget(t *testing.T) {
	_, _, ctx := newAdmin(t)
	connection, err := orm.Connection(ctx, "default")
	if err != nil {
		t.Fatal(err)
	}
	counting := &countingDB{DB: connection.(*sqlite.DB)}
	restore := orm.SetDatabase(counting)
	defer restore()
	createItem(t, ctx, "Budget", true)
	counting.queries = 0
	counting.execs = 0
	admin, ok := Lookup("admin", "adminitem")
	if !ok {
		t.Fatal("adminItem is not registered")
	}
	rows, total, err := admin.listRows(ctx, listQuery{Limit: 20, Columns: admin.Options.ListDisplay})
	if err != nil {
		t.Fatal(err)
	}
	if total != 1 || len(rows) != 1 {
		t.Fatalf("rows = %d, total = %d", len(rows), total)
	}
	if counting.queries > 2 {
		t.Fatalf("changelist issued %d queries, budget is 2", counting.queries)
	}
}
