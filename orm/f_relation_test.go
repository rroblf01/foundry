package orm

import (
	"context"
	"testing"
)

func TestFAcrossRelations(t *testing.T) {
	relationBackends(t, func(t *testing.T) {
		ctx := context.Background()
		books := func() *QuerySet[revBook] { return Objects[revBook]() }
		count := func(name string, qs *QuerySet[revBook], want int64) {
			t.Helper()
			got, err := qs.Count(ctx)
			if err != nil || got != want {
				t.Errorf("%s = %d, %v; want %d", name, got, err, want)
			}
		}
		count("differs from related", books().Exclude("title", F("Author__name")).Exclude("Author__isnull", true), 3)
		if n, err := books().Filter("title", "one").Update(ctx, "title", F("Author__name")); err != nil || n != 1 {
			t.Fatalf("update from related = %d, %v", n, err)
		}
		count("equals related", books().Filter("title", F("Author__name")), 1)
		count("q and primary key", books().FilterQ(Q("Author__id", F("Author__pk")).Or(Q("title", F("Author__name")))), 3)
		count("lookup", books().Filter("title__gte", F("Author__name")).Filter("title__lte", F("Author__name")), 1)
		if _, err := books().Filter("title", F("Tags__label")).Count(ctx); err == nil {
			t.Error("F through a to-many relation must fail")
		}
		if _, err := books().Filter("title", F("Author__nope")).Count(ctx); err == nil {
			t.Error("unknown field must fail")
		}
	})
}

func TestRelationKeyLookupOperators(t *testing.T) {
	relationBackends(t, func(t *testing.T) {
		ctx := context.Background()
		// "Author__id__gt" must compare, not test for equality.
		for lookup, want := range map[string]int64{"Author__id__gt": 1, "Author__pk__lte": 2, "Author__id": 2} {
			got, err := Objects[revBook]().Filter(lookup, 1).Count(ctx)
			if err != nil || got != want {
				t.Errorf("%s = %d, %v; want %d", lookup, got, err, want)
			}
		}
		got, err := Objects[revBook]().Filter("Author__id__in", []int{1, 2}).Count(ctx)
		if err != nil || got != 3 {
			t.Errorf("in = %d, %v", got, err)
		}
	})
}
