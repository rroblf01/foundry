package orm

import (
	"context"
	"testing"
)

func TestSlicedQuerySetRejectsWrites(t *testing.T) {
	setDB(t)
	ctx := context.Background()
	for name, qs := range map[string]*QuerySet[setItem]{
		"limit":  Objects[setItem]().Limit(1),
		"offset": Objects[setItem]().Offset(1),
	} {
		if _, err := qs.Delete(ctx); err == nil {
			t.Errorf("%s: Delete on a sliced queryset succeeded", name)
		}
		if _, err := qs.Update(ctx, "Score", 100); err == nil {
			t.Errorf("%s: Update on a sliced queryset succeeded", name)
		}
	}
	if count, err := Objects[setItem]().Filter("Score", 100).Count(ctx); err != nil || count != 0 {
		t.Fatalf("rows updated through a slice: %d, %v", count, err)
	}
	if count, err := Objects[setItem]().Count(ctx); err != nil || count != 5 {
		t.Fatalf("rows deleted through a slice: %d, %v", count, err)
	}
}

func TestSlicedCount(t *testing.T) {
	setDB(t)
	ctx := context.Background()
	base := Objects[setItem]()
	for _, tc := range []struct {
		qs   *QuerySet[setItem]
		want int64
	}{
		{base.Limit(2), 2},
		{base.Limit(50), 5},
		{base.Offset(3), 2},
		{base.Offset(4).Limit(3), 1},
		{base.Offset(9), 0},
	} {
		if got, err := tc.qs.Count(ctx); err != nil || got != tc.want {
			t.Errorf("count = %d, %v; want %d", got, err, tc.want)
		}
	}
}

func TestNoneWritesNothing(t *testing.T) {
	setDB(t)
	ctx := context.Background()
	none := Objects[setItem]().None()
	if n, err := none.Delete(ctx); err != nil || n != 0 {
		t.Fatalf("delete = %d, %v", n, err)
	}
	if n, err := none.Update(ctx, "Score", 100); err != nil || n != 0 {
		t.Fatalf("update = %d, %v", n, err)
	}
}
