package orm

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

func TestRelatedOrderingAndValues(t *testing.T) {
	relationBackends(t, func(t *testing.T) {
		ctx := context.Background()
		books := func() *QuerySet[revBook] { return Objects[revBook]() }
		titles := func(qs *QuerySet[revBook]) string {
			t.Helper()
			items, err := qs.All(ctx)
			if err != nil {
				t.Fatal(err)
			}
			names := make([]string, len(items))
			for i, item := range items {
				names[i] = item.Title
			}
			return strings.Join(names, ",")
		}
		// NULL placement differs per backend, so keep the orphan last.
		ordered := books().Exclude("Author__isnull", true).OrderBy("-Author__name", "title")
		if got := titles(ordered); got != "three,one,two" {
			t.Errorf("order by related = %q", got)
		}
		if got := titles(ordered.Reverse()); got != "two,one,three" {
			t.Errorf("reverse = %q", got)
		}
		if got := titles(books().OrderBy("Author__name__nulls_last", "title")); got != "one,two,three,orphan" {
			t.Errorf("nulls last = %q", got)
		}
		if count, err := ordered.Count(ctx); err != nil || count != 3 {
			t.Errorf("count = %d, %v", count, err)
		}
		// An ordering through a to-many relation must not inflate counts.
		if count, err := Objects[revAuthor]().OrderBy("books__title").Count(ctx); err != nil || count != 3 {
			t.Errorf("count with reverse ordering = %d, %v", count, err)
		}
		first, err := ordered.First(ctx)
		if err != nil || first.Title != "three" {
			t.Errorf("first = %+v, %v", first, err)
		}
		if random, err := books().OrderBy("?").All(ctx); err != nil || len(random) != 4 {
			t.Errorf("random = %d, %v", len(random), err)
		}

		rows, err := books().Filter("title", "one").Values(ctx, "title", "Author__name", "Author__pk")
		if err != nil || len(rows) != 1 {
			t.Fatalf("values = %v, %v", rows, err)
		}
		if got := fmt.Sprintf("%s %s %d", text(rows[0]["title"]), text(rows[0]["Author__name"]), rows[0]["author_id"]); got != "one ada 1" {
			t.Errorf("values row = %q (%v)", got, rows[0])
		}
		names, err := Pluck[string](ctx, books().OrderBy("id"), "Author__name")
		if err != nil || len(names) != 4 || names[0] != "ada" {
			t.Errorf("pluck = %v, %v", names, err)
		}
		tagged, err := books().OrderBy("title", "Tags__label").ValuesList(ctx, "title", "Tags__label")
		if err != nil || len(tagged) != 5 || text(tagged[0][0]) != "one" {
			t.Fatalf("m2m values = %v, %v", tagged, err)
		}
		reverse, err := Objects[revAuthor]().Filter("name", "bob").ValuesList(ctx, "name", "books__title", "books__revreview__stars")
		if err != nil || len(reverse) != 1 || text(reverse[0][1]) != "three" || fmt.Sprint(reverse[0][2]) != "3" {
			t.Errorf("reverse values = %v, %v", reverse, err)
		}
		if byPK := titles(books().OrderBy("-pk")); byPK != "orphan,three,two,one" {
			t.Errorf("order by pk = %q", byPK)
		}
		pks, err := books().Filter("title", "one").Values(ctx, "pk")
		if err != nil || len(pks) != 1 || fmt.Sprint(pks[0]["pk"]) != "1" {
			t.Errorf("values pk = %v, %v", pks, err)
		}
		if _, err := books().OrderBy("Author__name").GroupBy("title").Annotate(ctx, CountAgg("id")); err == nil {
			t.Error("grouped ordering by a relation must fail")
		}
		if _, err := books().OrderBy("Author__nope").All(ctx); err == nil {
			t.Error("unknown related field must fail")
		}
	})
}

func text(value any) string {
	if raw, ok := value.([]byte); ok {
		return string(raw)
	}
	return fmt.Sprint(value)
}
