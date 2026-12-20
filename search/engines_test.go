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

type searchFTSDoc struct {
	orm.Model
	Title string `foundry:"CharField,max_length=100"`
	Body  string `foundry:"TextField,blank"`
}

func (searchFTSDoc) Meta() orm.Meta { return orm.Meta{TableName: "search_fts_docs"} }

func init() { _ = orm.TryRegister[searchFTSDoc]() }

func TestSQLiteRankedFTS5(t *testing.T) {
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "search-fts.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	restore := orm.SetDatabase(connection)
	defer restore()
	ctx := context.Background()
	for _, statement := range []string{
		`CREATE VIRTUAL TABLE search_fts_docs USING fts5(title, body)`,
		`INSERT INTO search_fts_docs (title, body) VALUES ('Go web framework', 'Build sites in Go')`,
		`INSERT INTO search_fts_docs (title, body) VALUES ('Cooking', 'Bread and butter')`,
		`INSERT INTO search_fts_docs (title, body) VALUES ('Go tutorial', 'Routing and templates')`,
	} {
		if _, err := connection.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	items, err := SQLiteRanked[searchFTSDoc](ctx, "go")
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 || items[0].Title == "" {
		t.Fatalf("SQLiteRanked all fields = %+v", items)
	}
	items, err = SQLiteRanked[searchFTSDoc](ctx, "go", "Title")
	if err != nil || len(items) != 2 {
		t.Fatalf("SQLiteRanked title = %+v, %v", items, err)
	}
	items, err = SQLiteRanked[searchFTSDoc](ctx, "tutorial", "Body", "Title")
	if err != nil || len(items) != 1 || items[0].Title != "Go tutorial" {
		t.Fatalf("SQLiteRanked tutorial = %+v, %v", items, err)
	}
	if _, err := SQLiteRanked[searchFTSDoc](ctx, "go", "ID"); err == nil {
		t.Fatal("SQLiteRanked accepted non-text field")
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
