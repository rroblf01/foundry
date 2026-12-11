package orm

import (
	"context"
	"path/filepath"
	"sort"
	"testing"

	"github.com/rroblf01/foundry/db/sqlite"
)

type exprAuthor struct {
	Model
	Name string `foundry:"CharField,max_length=100"`
}

func (exprAuthor) Meta() Meta { return Meta{TableName: "expr_authors", Ordering: []string{"id"}} }

type exprPost struct {
	Model
	Title  string         `foundry:"CharField,max_length=100"`
	Views  int            `foundry:"IntegerField"`
	Author FK[exprAuthor] `foundry:"ForeignKey,on_delete=CASCADE"`
}

func (exprPost) Meta() Meta { return Meta{TableName: "expr_posts", Ordering: []string{"id"}} }

func exprFixture(t *testing.T) (context.Context, *sqlite.DB) {
	t.Helper()
	ctx := context.Background()
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "expressions.db"))
	if err != nil {
		t.Fatal(err)
	}
	restore := SetDatabase(connection)
	t.Cleanup(func() { restore(); connection.Close() })
	for _, statement := range []string{
		`CREATE TABLE expr_authors (id INTEGER PRIMARY KEY, name TEXT NOT NULL)`,
		`CREATE TABLE expr_posts (id INTEGER PRIMARY KEY, title TEXT NOT NULL, views INTEGER NOT NULL, author_id INTEGER NOT NULL)`,
	} {
		if _, err := connection.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	if err := TryRegister[exprAuthor](); err != nil {
		t.Fatal(err)
	}
	if err := TryRegister[exprPost](); err != nil {
		t.Fatal(err)
	}
	alice := &exprAuthor{Name: "Alice"}
	bob := &exprAuthor{Name: "Bob"}
	for _, author := range []*exprAuthor{alice, bob} {
		if err := Create(ctx, author); err != nil {
			t.Fatal(err)
		}
	}
	posts := []*exprPost{
		{Title: "a1", Views: 5, Author: FK[exprAuthor]{Value: alice, ID: alice.ID}},
		{Title: "a2", Views: 20, Author: FK[exprAuthor]{Value: alice, ID: alice.ID}},
		{Title: "b1", Views: 10, Author: FK[exprAuthor]{Value: bob, ID: bob.ID}},
	}
	for _, post := range posts {
		if err := Create(ctx, post); err != nil {
			t.Fatal(err)
		}
	}
	return ctx, connection
}

func TestCaseCastCoalesceFuncSQLite(t *testing.T) {
	ctx, _ := exprFixture(t)
	rows, err := Objects[exprPost]().AnnotateExpressions(ctx,
		As(Case(When(Q("Views__gte", 10), "high")).Otherwise("low"), "band"),
		As(Cast(F("Views"), "TEXT"), "views_text"),
		As(Coalesce(F("Title"), "missing"), "title"),
		As(Func("UPPER", F("Title")), "upper"),
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 {
		t.Fatalf("rows = %+v", rows)
	}
	bands := make([]string, 0, 3)
	for _, row := range rows {
		bands = append(bands, row["band"].(string))
		if row["title"] == "" || row["upper"] == "" {
			t.Fatalf("row = %+v", row)
		}
	}
	sort.Strings(bands)
	if bands[0] != "high" || bands[1] != "high" || bands[2] != "low" {
		t.Fatalf("bands = %v", bands)
	}
}

func TestSubqueryWithOuterRefSQLite(t *testing.T) {
	ctx, _ := exprFixture(t)
	subquery := Subquery[exprPost]{
		Query: Objects[exprPost]().Filter("Author", OuterRef{Column: "id"}).OrderBy("-Views"),
		Field: "Views",
	}
	rows, err := Objects[exprAuthor]().AnnotateExpressions(ctx, As(subquery, "max_views"))
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("rows = %+v", rows)
	}
	values := make([]int64, 0, 2)
	for _, row := range rows {
		values = append(values, row["max_views"].(int64))
	}
	sort.Slice(values, func(i, j int) bool { return values[i] < values[j] })
	if values[0] != 10 || values[1] != 20 {
		t.Fatalf("values = %v", values)
	}
}
