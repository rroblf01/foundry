package search

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/rroblf01/foundry/v3/db/postgres"
	"github.com/rroblf01/foundry/v3/db/sqlite"
	"github.com/rroblf01/foundry/v3/internal/testenv"
	"github.com/rroblf01/foundry/v3/orm"
)

type searchDoc struct {
	orm.Model
	Title string `foundry:"CharField,max_length=200"`
	Body  string `foundry:"TextField,blank"`
}

func (searchDoc) Meta() orm.Meta { return orm.Meta{TableName: "search_docs", Ordering: []string{"ID"}} }

func init() { _ = orm.TryRegister[searchDoc]() }

func seedSearch(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	for _, doc := range []*searchDoc{
		{Title: "Go web framework", Body: "Build a Django-like site in Go"},
		{Title: "Cooking", Body: "Bread and butter"},
		{Title: "Go tutorial", Body: "Routing, templates and the ORM"},
	} {
		if err := orm.Create(ctx, doc); err != nil {
			t.Fatal(err)
		}
	}
}

func TestFilterSQLite(t *testing.T) {
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "search.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	restore := orm.SetDatabase(connection)
	defer restore()
	ctx := context.Background()
	if _, err := connection.Exec(ctx, `CREATE TABLE search_docs (id INTEGER PRIMARY KEY, title TEXT NOT NULL, body TEXT NOT NULL DEFAULT '')`); err != nil {
		t.Fatal(err)
	}
	seedSearch(t)

	items, err := Filter(orm.Objects[searchDoc](), "go", "Title", "Body").All(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 {
		t.Fatalf("items = %+v", items)
	}
	items, err = Filter(orm.Objects[searchDoc](), "bread", "Title", "Body").All(ctx)
	if err != nil || len(items) != 1 || items[0].Title != "Cooking" {
		t.Fatalf("bread = %+v, %v", items, err)
	}
	items, err = Filter(orm.Objects[searchDoc](), "", "Title").All(ctx)
	if err != nil || len(items) != 3 {
		t.Fatalf("empty = %+v, %v", items, err)
	}
	items, err = Filter(orm.Objects[searchDoc](), "go").All(ctx)
	if err != nil || len(items) != 2 {
		t.Fatalf("default fields = %+v, %v", items, err)
	}
}

func TestPostgresRanked(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		testenv.Skip(t, "TEST_DATABASE_URL", "set TEST_DATABASE_URL to run PostgreSQL search tests")
	}
	ctx := context.Background()
	pool, err := postgres.OpenDSN(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	restore := orm.SetDatabase(pool)
	defer restore()
	if _, err := pool.Exec(ctx, `CREATE TABLE IF NOT EXISTS search_docs (
		id BIGSERIAL PRIMARY KEY,
		title TEXT NOT NULL,
		body TEXT NOT NULL DEFAULT ''
	)`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `DELETE FROM search_docs`); err != nil {
		t.Fatal(err)
	}
	seedSearch(t)

	items, err := PostgresRanked[searchDoc](ctx, "go tutorial")
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].Title != "Go tutorial" {
		t.Fatalf("ranked = %+v", items)
	}
	items, err = PostgresRanked[searchDoc](ctx, "go", "Title")
	if err != nil || len(items) != 2 {
		t.Fatalf("title search = %+v, %v", items, err)
	}
	count, err := PostgresCount[searchDoc](ctx, "go")
	if err != nil || count != 2 {
		t.Fatalf("count = %d, %v", count, err)
	}
	if _, err := PostgresRanked[searchDoc](ctx, "go", "Missing"); err == nil {
		t.Fatal("unknown field accepted")
	}
	if _, err := PostgresRanked[searchDoc](ctx, "go", "ID"); err == nil {
		t.Fatal("non-text field accepted")
	}
	if _, err := PostgresRanked[searchDoc](ctx, ""); err != nil {
		t.Fatal(err)
	}
}
