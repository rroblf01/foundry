package orm

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
)

// records renders the named keys of each record, "|" between records.
func records(rows []map[string]any, keys ...string) string {
	out := make([]string, len(rows))
	for i, row := range rows {
		values := make([]string, len(keys))
		for j, key := range keys {
			switch value := row[key].(type) {
			case nil:
				values[j] = "-"
			case []byte:
				values[j] = strings.TrimSuffix(string(value), ".0000")
			default:
				values[j] = fmt.Sprint(value)
			}
		}
		out[i] = strings.Join(values, " ")
	}
	return strings.Join(out, "|")
}

func TestGroupByAcrossRelations(t *testing.T) {
	relationBackends(t, func(t *testing.T) {
		ctx := context.Background()
		books := func() *QuerySet[revBook] { return Objects[revBook]().Exclude("Author__isnull", true) }
		check := func(name string, qs *QuerySet[revBook], want string, keys []string, aggregates ...Agg) {
			t.Helper()
			rows, err := qs.Annotate(ctx, aggregates...)
			if err != nil {
				t.Errorf("%s: %v", name, err)
				return
			}
			if got := records(rows, keys...); got != want {
				t.Errorf("%s = %q, want %q", name, got, want)
			}
		}
		counted := CountAgg("id").As("n")
		check("by related field", books().GroupBy("Author__name").OrderBy("Author__name"),
			"ada 2|bob 1", []string{"Author__name", "n"}, counted)
		check("order by aggregate", books().GroupBy("Author__name").OrderBy("-n"),
			"ada 2|bob 1", []string{"Author__name", "n"}, counted)
		check("order by aggregate ascending", books().GroupBy("Author__name").OrderBy("n", "Author__name"),
			"bob 1|ada 2", []string{"Author__name", "n"}, counted)
		check("reverse", books().GroupBy("Author__name").OrderBy("n").Reverse(),
			"ada 2|bob 1", []string{"Author__name", "n"}, counted)
		check("order by a field the grouped key determines", books().GroupBy("Author").OrderBy("-Author__name"),
			"2 1|1 2", []string{"author_id", "n"}, counted)
		check("having aggregate", books().GroupBy("Author__name").Having("n__gt", 1),
			"ada 2", []string{"Author__name", "n"}, counted)
		check("having group field", books().GroupBy("Author__name").Having("Author__name", "bob", "n__in", []int{1, 2}),
			"bob 1", []string{"Author__name", "n"}, counted)
		check("aggregate across relations", books().GroupBy("Author__name").OrderBy("Author__name"),
			"ada 7 2 1|bob 3 1 1", []string{"Author__name", "stars", "books", "authors"},
			Sum("revreview__stars").As("stars"), CountAgg("pk").As("books"), CountDistinct("Author__name").Where(Q("title__in", []string{"one", "two", "three"})).As("authors"))
	})
}

func TestGroupByToManyAndDistinct(t *testing.T) {
	relationBackends(t, func(t *testing.T) {
		ctx := context.Background()
		rows, err := Objects[revAuthor]().GroupBy("name").OrderBy("name").
			Annotate(ctx, CountAgg("books").As("books"), CountDistinct("books__Tags__label").As("labels"), CountAgg("books__Tags").As("tags"))
		if err != nil {
			t.Fatal(err)
		}
		// Joins multiply rows, as in Django: ada's first book has two tags.
		if got := records(rows, "name", "books", "labels", "tags"); got != "ada 3 2 2|bob 1 1 1|cid 0 0 0" {
			t.Errorf("rows = %q", got)
		}
		rows, err = Objects[revAuthor]().GroupBy("name").Having("n", 0).
			Annotate(ctx, CountAgg("books").As("n"))
		if err != nil || records(rows, "name") != "cid" {
			t.Errorf("having zero = %v, %v", rows, err)
		}
		rows, err = Objects[revBook]().GroupBy("Tags__label").OrderBy("Tags__label__nulls_last").
			Annotate(ctx, CountAgg("id").As("n"))
		if err != nil || records(rows, "Tags__label", "n") != "go 1|sql 2|- 2" {
			t.Errorf("group by m2m path = %q, %v", records(rows, "Tags__label", "n"), err)
		}
		total, err := Objects[revAuthor]().Aggregate(ctx, CountDistinct("books__Author__name").As("n"), Sum("books__revreview__stars").As("s"))
		if err != nil || records([]map[string]any{total}, "n", "s") != "2 10" {
			t.Errorf("aggregate over path = %v, %v", total, err)
		}
		filtered, err := Objects[revBook]().Aggregate(ctx, CountAgg("").Where(Q("title", "one")).As("n"))
		if err != nil || records([]map[string]any{filtered}, "n") != "1" {
			t.Errorf("filtered count = %v, %v", filtered, err)
		}
	})
}

func TestGroupByErrors(t *testing.T) {
	relationBackends(t, func(t *testing.T) {
		ctx := context.Background()
		count := CountAgg("id").As("n")
		cases := map[string]*QuerySet[revBook]{
			"order by an ungrouped field":      Objects[revBook]().GroupBy("title").OrderBy("Author__name"),
			"order by an unknown name":         Objects[revBook]().GroupBy("title").OrderBy("nope"),
			"having an unknown name":           Objects[revBook]().GroupBy("title").Having("nope__gt", 1),
			"having without group":             Objects[revBook]().Having("n__gt", 1),
			"order through a to-many relation": Objects[revBook]().GroupBy("id").OrderBy("Tags__label"),
			"unknown path":                     Objects[revBook]().GroupBy("Author__nope"),
		}
		for name, qs := range cases {
			if _, err := qs.Annotate(ctx, count); err == nil {
				t.Errorf("%s must fail", name)
			}
		}
		if _, err := Objects[revBook]().GroupBy("title").Annotate(ctx, CountAgg("id").As("title")); err == nil {
			t.Error("an aggregate cannot reuse a group key")
		}
	})
}

func TestRollupAcrossRelations(t *testing.T) {
	relationBackends(t, func(t *testing.T) {
		ctx := context.Background()
		connection, err := database(ctx, "")
		if err != nil {
			t.Fatal(err)
		}
		if connection.Dialect().Name() == "mysql" {
			t.Skip("MySQL has no GROUPING SETS")
		}
		// Both tables have an "id": rolling one up must not blank the other.
		rows, err := Objects[revBook]().Exclude("Author__isnull", true).
			GroupByRollup("Author__name", "title").Annotate(ctx, CountAgg("id").As("n"))
		if err != nil {
			t.Fatal(err)
		}
		got := strings.Split(records(rows, "Author__name", "title", "n"), "|")
		slices.Sort(got)
		want := []string{"- - 3", "ada - 2", "ada one 1", "ada two 1", "bob - 1", "bob three 1"}
		if !slices.Equal(got, want) {
			t.Errorf("rollup = %q", got)
		}
		grouped, err := Objects[revBook]().Exclude("Author__isnull", true).GroupBy("Author__name").
			AnnotateExpressions(ctx, As(Func("MAX", F("title")), "last"))
		if err != nil || len(grouped) != 2 {
			t.Errorf("annotate expressions = %v, %v", grouped, err)
		}
	})
}

func TestGroupByCount(t *testing.T) {
	relationBackends(t, func(t *testing.T) {
		ctx := context.Background()
		books := Objects[revBook]().Exclude("Author__isnull", true)
		for name, test := range map[string]struct {
			qs   *QuerySet[revBook]
			want int64
		}{
			"groups":       {books.GroupBy("Author__name"), 2},
			"ordered":      {books.GroupBy("Author__name").OrderBy("-n"), 2},
			"having field": {books.GroupBy("Author__name").Having("Author__name", "bob"), 1},
			"sliced":       {books.GroupBy("Author__name").Offset(1), 1},
			"rollup":       {books.GroupByRollup("Author__name"), 3},
		} {
			// MySQL has no GROUPING SETS.
			if name == "rollup" && strings.HasSuffix(t.Name(), "mysql") {
				continue
			}
			got, err := test.qs.Count(ctx)
			if err != nil || got != test.want {
				t.Errorf("%s: Count() = %d, %v, want %d", name, got, err, test.want)
			}
		}
	})
}
