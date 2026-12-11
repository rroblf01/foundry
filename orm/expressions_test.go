package orm

import (
	"context"
	"path/filepath"
	"sort"
	"testing"
	"time"

	"github.com/rroblf01/foundry/db/sqlite"
)

type exprAuthor struct {
	Model
	Name string `foundry:"CharField,max_length=100"`
}

func (exprAuthor) Meta() Meta { return Meta{TableName: "expr_authors", Ordering: []string{"id"}} }

type exprPost struct {
	Model
	Title   string         `foundry:"CharField,max_length=100"`
	Views   int            `foundry:"IntegerField"`
	Created time.Time      `foundry:"DateTimeField"`
	Author  FK[exprAuthor] `foundry:"ForeignKey,on_delete=CASCADE"`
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
		`CREATE TABLE expr_posts (id INTEGER PRIMARY KEY, title TEXT NOT NULL, views INTEGER NOT NULL, created TEXT NOT NULL, author_id INTEGER NOT NULL)`,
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
		{Title: "a1", Views: 5, Created: time.Date(2026, 1, 10, 10, 0, 0, 0, time.UTC), Author: FK[exprAuthor]{Value: alice, ID: alice.ID}},
		{Title: "a2", Views: 20, Created: time.Date(2026, 2, 10, 10, 0, 0, 0, time.UTC), Author: FK[exprAuthor]{Value: alice, ID: alice.ID}},
		{Title: "b1", Views: 10, Created: time.Date(2026, 2, 20, 10, 0, 0, 0, time.UTC), Author: FK[exprAuthor]{Value: bob, ID: bob.ID}},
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

func TestWindowFunctionsAndTruncSQLite(t *testing.T) {
	ctx, _ := exprFixture(t)
	rows, err := Objects[exprPost]().AnnotateExpressions(ctx,
		As(Cast(F("Title"), "TEXT"), "title"),
		As(RowNumber().PartitionBy("Author").OrderByWindow("-Views"), "rn"),
		As(WindowFunc("SUM", F("Views")).PartitionBy("Author"), "total"),
		As(Lag(F("Views"), 1).PartitionBy("Author").OrderByWindow("Views"), "previous"),
		As(Trunc("Created", "month"), "month"),
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 {
		t.Fatalf("rows = %+v", rows)
	}
	byTitle := make(map[string]map[string]any)
	for _, row := range rows {
		byTitle[row["title"].(string)] = row
	}
	if byTitle["a2"]["rn"] != int64(1) || byTitle["a1"]["rn"] != int64(2) || byTitle["b1"]["rn"] != int64(1) {
		t.Fatalf("row numbers = %+v", byTitle)
	}
	if byTitle["a1"]["total"] != float64(25) || byTitle["b1"]["total"] != float64(10) {
		t.Fatalf("totals = %+v", byTitle)
	}
	if byTitle["a1"]["previous"] != nil || byTitle["a2"]["previous"] != int64(5) {
		t.Fatalf("lag = %+v", byTitle)
	}
	month, ok := byTitle["a2"]["month"].(time.Time)
	if !ok || month.Month() != time.February || month.Day() != 1 {
		t.Fatalf("trunc = %#v", byTitle["a2"]["month"])
	}
}

func TestRegexAndDateLookupsSQLite(t *testing.T) {
	ctx, _ := exprFixture(t)
	if count, err := Objects[exprPost]().Filter("Title__regex", "^a[12]$").Count(ctx); err != nil || count != 2 {
		t.Fatalf("regex count = %d, %v", count, err)
	}
	if count, err := Objects[exprPost]().Filter("Title__iregex", "^A1$").Count(ctx); err != nil || count != 1 {
		t.Fatalf("iregex count = %d, %v", count, err)
	}
	cases := []struct {
		lookup string
		value  any
		want   int64
	}{
		{"Created__month", 2, 2},
		{"Created__hour", 10, 3},
		{"Created__quarter", 1, 3},
		{"Created__iso_year", 2026, 3},
		{"Created__day_of_year", 10, 1},
		{"Created__iso_week", 2, 1},
	}
	for _, test := range cases {
		count, err := Objects[exprPost]().Filter(test.lookup, test.value).Count(ctx)
		if err != nil || count != test.want {
			t.Errorf("%s = %d, %v; want %d", test.lookup, count, err, test.want)
		}
	}
	if count, err := Objects[exprPost]().Filter("Created__date", time.Date(2026, 2, 10, 0, 0, 0, 0, time.UTC)).Count(ctx); err != nil || count != 1 {
		t.Errorf("date lookup = %d, %v", count, err)
	}
}
