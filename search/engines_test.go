package search

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/rroblf01/foundry/v3/db/sqlite"
	"github.com/rroblf01/foundry/v3/orm"
)

func TestSearchRankPortable(t *testing.T) {
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "search-ranked.db"))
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
	if _, err := connection.Exec(ctx, `INSERT INTO search_docs (id, title, body) VALUES (1, 'Other', 'go go go'), (2, 'Go tutorial', 'nothing'), (3, 'Nothing', 'go')`); err != nil {
		t.Fatal(err)
	}
	rankedItems, err := PortableRanked[searchDoc](ctx, "go", "Title", "Body")
	if err != nil || len(rankedItems) != 3 || rankedItems[0].ID != 1 {
		t.Fatalf("PortableRanked = %+v, %v", rankedItems, err)
	}
	all, err := PortableRanked[searchDoc](ctx, "", "Title")
	if err != nil || len(all) != 3 {
		t.Fatalf("PortableRanked empty term = %+v, %v", all, err)
	}
	if _, err := PortableRanked[searchDoc](ctx, "go", "Missing"); err == nil {
		t.Fatal("PortableRanked accepted unknown field")
	}
	items := []searchDoc{
		{Model: orm.Model{ID: 1}, Title: "Other", Body: "go go go"},
		{Model: orm.Model{ID: 2}, Title: "Go tutorial", Body: "nothing"},
		{Model: orm.Model{ID: 3}, Title: "Nothing", Body: "go"},
	}
	ranked := Rank(items, "go tutorial", "Title", "Body")
	if len(ranked) != 3 || ranked[0].ID != 2 {
		t.Fatalf("ranked order = %+v", ranked)
	}
	unchanged := Rank(items, "   ", "Title")
	if unchanged[0].ID != 1 || unchanged[1].ID != 2 {
		t.Fatalf("blank term order = %+v", unchanged)
	}
	single := Rank(items[:1], "go", "Title")
	if len(single) != 1 || single[0].ID != 1 {
		t.Fatalf("single item = %+v", single)
	}
}

func TestSearchEngineValidationAndDialectChecks(t *testing.T) {
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "search-engine.db"))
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
	if _, err := PostgresRankedConfig[searchDoc](ctx, "english; drop", "go"); err == nil {
		t.Fatal("invalid dictionary accepted")
	}
	if _, err := PostgresCountConfig[searchDoc](ctx, "1bad", "go"); err == nil {
		t.Fatal("invalid dictionary accepted")
	}
	if _, err := PostgresRankedConfig[searchDoc](ctx, "english", "go", "Missing"); err == nil {
		t.Fatal("dictionary validation skipped?")
	}
	if _, err := PostgresRankedConfig[searchDoc](ctx, "english", "go"); err == nil {
		t.Fatal("PostgresRankedConfig accepted SQLite")
	}
	if _, err := PostgresCountConfig[searchDoc](ctx, "english", "go"); err == nil {
		t.Fatal("PostgresCountConfig accepted SQLite")
	}
	if _, err := MySQLRanked[searchDoc](ctx, "go"); err == nil {
		t.Fatal("MySQLRanked accepted SQLite")
	}
	if _, err := MySQLCount[searchDoc](ctx, "go"); err == nil {
		t.Fatal("MySQLCount accepted SQLite")
	}
	if _, err := PostgresRankedConfig[searchDoc](ctx, "english", "go", "ID"); err == nil {
		t.Fatal("non-text field accepted")
	}
	if _, err := PostgresCountConfig[searchDoc](ctx, "", "go", "ID"); err == nil {
		t.Fatal("non-text field accepted")
	}
	if _, err := MySQLRanked[searchDoc](ctx, "go", "ID"); err == nil {
		t.Fatal("non-text field accepted")
	}
	if _, err := MySQLCount[searchDoc](ctx, "go", "ID"); err == nil {
		t.Fatal("non-text field accepted")
	}
}
