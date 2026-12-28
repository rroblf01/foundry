package orm

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/rroblf01/foundry/v3/db/sqlite"
)

type benchmarkItem struct {
	Model
	Name   string `foundry:"CharField,max_length=100"`
	Active bool   `foundry:"BooleanField,default=true"`
}

func (benchmarkItem) Meta() Meta { return Meta{TableName: "benchmark_items"} }

func init() { _ = TryRegister[benchmarkItem]() }

func benchmarkDatabase(b *testing.B) *sqlite.DB {
	b.Helper()
	connection, err := sqlite.Open(filepath.Join(b.TempDir(), "orm-bench.db"))
	if err != nil {
		b.Fatal(err)
	}
	previous := dbOverride
	dbOverride = connection
	b.Cleanup(func() {
		dbOverride = previous
		_ = connection.Close()
	})
	if _, err := connection.Exec(context.Background(),
		`CREATE TABLE benchmark_items (id INTEGER PRIMARY KEY, name TEXT NOT NULL, active INTEGER NOT NULL)`); err != nil {
		b.Fatal(err)
	}
	return connection
}

func seedBenchmarkItems(b *testing.B, connection *sqlite.DB, count int) {
	b.Helper()
	ctx := context.Background()
	for i := 0; i < count; i++ {
		item := &benchmarkItem{Name: fmt.Sprintf("Item %03d", i), Active: i%2 == 0}
		if err := Create(ctx, item); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkORMCreate(b *testing.B) {
	connection := benchmarkDatabase(b)
	ctx := context.Background()
	b.ResetTimer()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		item := &benchmarkItem{Name: fmt.Sprintf("New %d", i), Active: true}
		if err := Create(ctx, item); err != nil {
			b.Fatal(err)
		}
	}
	_ = connection
}

func BenchmarkORMFilter(b *testing.B) {
	connection := benchmarkDatabase(b)
	seedBenchmarkItems(b, connection, 100)
	ctx := context.Background()
	b.ResetTimer()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		items, err := Objects[benchmarkItem]().Filter("Name__icontains", "Item 01").Limit(10).All(ctx)
		if err != nil || len(items) == 0 {
			b.Fatalf("items=%d err=%v", len(items), err)
		}
	}
}

func BenchmarkORMAggregate(b *testing.B) {
	connection := benchmarkDatabase(b)
	seedBenchmarkItems(b, connection, 100)
	ctx := context.Background()
	b.ResetTimer()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		count, err := Objects[benchmarkItem]().Filter("Active", true).Count(ctx)
		if err != nil || count == 0 {
			b.Fatalf("count=%d err=%v", count, err)
		}
	}
}

func BenchmarkORMFirst(b *testing.B) {
	connection := benchmarkDatabase(b)
	seedBenchmarkItems(b, connection, 100)
	ctx := context.Background()
	b.ResetTimer()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		if _, err := Objects[benchmarkItem]().OrderBy("-Name").First(ctx); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkORMScanPlan(b *testing.B) {
	connection := benchmarkDatabase(b)
	seedBenchmarkItems(b, connection, 100)
	ctx := context.Background()
	b.ResetTimer()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		items, err := Objects[benchmarkItem]().OrderBy("ID").Limit(100).All(ctx)
		if err != nil || len(items) != 100 {
			b.Fatalf("items=%d err=%v", len(items), err)
		}
	}
}
