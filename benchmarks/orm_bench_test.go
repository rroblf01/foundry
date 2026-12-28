package benchmarks

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/rroblf01/foundry/v3/contrib/auth"
	"github.com/rroblf01/foundry/v3/db/sqlite"
	"github.com/rroblf01/foundry/v3/orm"
)

type benchListingCategory struct {
	orm.Model
	Name string `foundry:"CharField,max_length=120"`
	Slug string `foundry:"SlugField,max_length=120"`
}

func (benchListingCategory) Meta() orm.Meta {
	return orm.Meta{TableName: "bench_listing_categories"}
}

type benchListing struct {
	orm.Model
	Title       string                       `foundry:"CharField,max_length=200"`
	Price       int64                        `foundry:"BigIntegerField"`
	Description string                       `foundry:"TextField"`
	Category    orm.FK[benchListingCategory] `foundry:"ForeignKey,on_delete=CASCADE"`
}

func (benchListing) Meta() orm.Meta { return orm.Meta{TableName: "bench_listings"} }

func init() {
	_ = orm.TryRegister[benchListingCategory]()
	_ = orm.TryRegister[benchListing]()
}

func benchmarkORMDatabase(b testing.TB) (context.Context, *sqlite.DB) {
	b.Helper()
	connection, err := sqlite.Open(filepath.Join(b.TempDir(), "benchmark.db"))
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { _ = connection.Close() })
	ctx := orm.WithDatabase(context.Background(), connection)
	statements := []string{
		`CREATE TABLE auth_user (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			username TEXT NOT NULL, password TEXT NOT NULL, email TEXT NOT NULL DEFAULT '',
			first_name TEXT NOT NULL DEFAULT '', last_name TEXT NOT NULL DEFAULT '',
			is_staff INTEGER NOT NULL DEFAULT 0, is_active INTEGER NOT NULL DEFAULT 1,
			is_superuser INTEGER NOT NULL DEFAULT 0, date_joined TEXT NOT NULL, last_login TEXT
		)`,
		`CREATE TABLE bench_listing_categories (id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT NOT NULL, slug TEXT NOT NULL)`,
		`CREATE TABLE bench_listings (id INTEGER PRIMARY KEY AUTOINCREMENT, title TEXT NOT NULL, price INTEGER NOT NULL, description TEXT NOT NULL, category_id INTEGER NOT NULL)`,
	}
	for _, statement := range statements {
		if _, err := connection.Exec(ctx, statement); err != nil {
			b.Fatal(err)
		}
	}
	for i := 0; i < 100; i++ {
		if _, err := connection.Exec(ctx,
			`INSERT INTO auth_user (username, password, email, first_name, last_name, is_staff, is_active, is_superuser, date_joined)
			 VALUES (?, ?, ?, ?, ?, 0, 1, 0, ?)`,
			fmt.Sprintf("user-%03d", i), "!", fmt.Sprintf("user%03d@example.com", i),
			"First", "Last", "2024-01-01 00:00:00"); err != nil {
			b.Fatal(err)
		}
	}
	for i := 0; i < 20; i++ {
		if _, err := connection.Exec(ctx,
			`INSERT INTO bench_listing_categories (name, slug) VALUES (?, ?)`,
			fmt.Sprintf("Category %02d", i), fmt.Sprintf("category-%02d", i)); err != nil {
			b.Fatal(err)
		}
	}
	for i := 0; i < 100; i++ {
		if _, err := connection.Exec(ctx,
			`INSERT INTO bench_listings (title, price, description, category_id) VALUES (?, ?, ?, ?)`,
			fmt.Sprintf("Listing %03d", i), 1000+i, "Representative listing description for benchmark scanning.", (i%20)+1); err != nil {
			b.Fatal(err)
		}
	}
	return ctx, connection
}

func BenchmarkORMAuthUserScan(b *testing.B) {
	ctx, _ := benchmarkORMDatabase(b)
	users, err := orm.Objects[auth.User]().OrderBy("ID").Limit(100).All(ctx)
	if err != nil || len(users) != 100 {
		b.Fatalf("users=%d err=%v", len(users), err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		users, err := orm.Objects[auth.User]().OrderBy("ID").Limit(100).All(ctx)
		if err != nil || len(users) != 100 {
			b.Fatalf("users=%d err=%v", len(users), err)
		}
	}
}

func BenchmarkORMListingSelectRelatedOnly(b *testing.B) {
	ctx, _ := benchmarkORMDatabase(b)
	listings, err := orm.Objects[benchListing]().SelectRelated("Category").Only("Title", "Price", "Category").OrderBy("ID").Limit(100).All(ctx)
	if err != nil || len(listings) != 100 {
		b.Fatalf("listings=%d err=%v", len(listings), err)
	}
	if listings[0].Category.Value == nil {
		b.Fatal("SelectRelated did not populate Category")
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		listings, err := orm.Objects[benchListing]().SelectRelated("Category").Only("Title", "Price", "Category").OrderBy("ID").Limit(100).All(ctx)
		if err != nil || len(listings) != 100 {
			b.Fatalf("listings=%d err=%v", len(listings), err)
		}
	}
}

func BenchmarkORMScanObserverDisabled(b *testing.B) {
	ctx, _ := benchmarkORMDatabase(b)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		items, err := orm.Objects[benchListing]().OrderBy("ID").Limit(100).All(ctx)
		if err != nil || len(items) != 100 {
			b.Fatalf("items=%d err=%v", len(items), err)
		}
	}
}
