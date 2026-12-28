package orm

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
)

func TestQuerySetCopyOnWriteIsolation(t *testing.T) {
	ctx, _ := phase13Fixture(t)
	if err := TryRegister[managedItem](); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"a", "b", "c"} {
		if err := Create(ctx, &managedItem{Name: name}); err != nil {
			t.Fatal(err)
		}
	}
	base := Objects[managedItem]().Filter("Name", "A")
	derivedFilter := base.Filter("Name", "B")
	derivedOrder := base.OrderBy("-Name")
	baseRelated := Objects[reverseChild]().SelectRelated("Parent")
	derivedRelated := baseRelated.SelectRelated("Parent").PrefetchRelated("Parent")

	items, err := base.All(ctx)
	if err != nil || len(items) != 1 || items[0].Name != "A" {
		t.Fatalf("base items = %+v, %v", items, err)
	}
	if items, err := derivedFilter.All(ctx); err != nil || len(items) != 0 {
		t.Fatalf("derived filter items = %+v, %v", items, err)
	}
	ordered, err := derivedOrder.All(ctx)
	if err != nil || len(ordered) != 1 || ordered[0].Name != "A" {
		t.Fatalf("derived order items = %+v, %v", ordered, err)
	}
	if len(baseRelated.selectRelated) != 1 || len(derivedRelated.selectRelated) != 2 {
		t.Fatalf("SelectRelated mutated base: base=%v derived=%v", baseRelated.selectRelated, derivedRelated.selectRelated)
	}
	if len(baseRelated.prefetchNames) != 0 || len(derivedRelated.prefetchNames) != 1 {
		t.Fatalf("PrefetchRelated mutated base: base=%v derived=%v", baseRelated.prefetchNames, derivedRelated.prefetchNames)
	}

	// Parallel derived querysets must not race on shared backing slices.
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			q := base.Filter("Name", fmt.Sprintf("missing-%d", i)).OrderBy("Name").Limit(int64(i + 1))
			if _, err := q.All(ctx); err != nil {
				t.Errorf("parallel query %d: %v", i, err)
			}
		}(i)
	}
	wg.Wait()

	// Reverse ordering must not mutate the shared ordering of the source.
	baseOrder := Objects[managedItem]().OrderBy("Name")
	reversed := baseOrder.Clone().reversed()
	baseItems, err := baseOrder.All(ctx)
	if err != nil || len(baseItems) != 3 || baseItems[0].Name != "A" || baseItems[2].Name != "C" {
		t.Fatalf("base ordering mutated: %+v, %v", baseItems, err)
	}
	revItems, err := reversed.All(ctx)
	if err != nil || len(revItems) != 3 || revItems[0].Name != "C" {
		t.Fatalf("reversed ordering = %+v, %v", revItems, err)
	}
}

func TestQuerySetForEachChunkedAndStopsEarly(t *testing.T) {
	ctx, _ := phase13Fixture(t)
	if err := TryRegister[managedItem](); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 7; i++ {
		if err := Create(ctx, &managedItem{Name: fmt.Sprintf("item-%02d", i)}); err != nil {
			t.Fatal(err)
		}
	}
	var seen []string
	if err := Objects[managedItem]().OrderBy("Name").ForEach(ctx, func(item *managedItem) error {
		seen = append(seen, item.Name)
		return nil
	}, 2); err != nil {
		t.Fatal(err)
	}
	if len(seen) != 7 || seen[0] != "ITEM-00" || seen[6] != "ITEM-06" {
		t.Fatalf("ForEach seen = %v", seen)
	}
	count := 0
	if err := Objects[managedItem]().OrderBy("Name").ForEach(ctx, func(item *managedItem) error {
		count++
		if count == 3 {
			return ErrStopIteration
		}
		return nil
	}, 2); err != nil {
		t.Fatalf("early stop returned error: %v", err)
	}
	if count != 3 {
		t.Fatalf("ForEach early stop count = %d", count)
	}
	wantErr := errors.New("boom")
	if err := Objects[managedItem]().ForEach(ctx, func(item *managedItem) error { return wantErr }); !errors.Is(err, wantErr) {
		t.Fatalf("ForEach error = %v, want %v", err, wantErr)
	}
	if err := Objects[managedItem]().ForEach(ctx, nil); err == nil {
		t.Fatal("ForEach accepted nil callback")
	}
}

func TestPaginateWindowCount(t *testing.T) {
	ctx, _ := phase13Fixture(t)
	if err := TryRegister[managedItem](); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 25; i++ {
		if err := Create(ctx, &managedItem{Name: fmt.Sprintf("p-%02d", i)}); err != nil {
			t.Fatal(err)
		}
	}
	qs := Objects[managedItem]().OrderBy("Name")
	items, total, err := qs.Paginate(ctx, 1, 10)
	if err != nil || len(items) != 10 || total != 25 || items[0].Name != "P-00" || items[9].Name != "P-09" {
		t.Fatalf("page 1 items=%d total=%d first=%v err=%v", len(items), total, firstManagedName(items), err)
	}
	items, total, err = qs.Paginate(ctx, 3, 10)
	if err != nil || len(items) != 5 || total != 25 || items[0].Name != "P-20" || items[4].Name != "P-24" {
		t.Fatalf("page 3 items=%d total=%d first=%v err=%v", len(items), total, firstManagedName(items), err)
	}
	items, total, err = qs.Paginate(ctx, 4, 10)
	if err != nil || len(items) != 0 || total != 25 {
		t.Fatalf("past-end page items=%d total=%d err=%v", len(items), total, err)
	}
	filtered := qs.Filter("Name__startswith", "P-0")
	items, total, err = filtered.Paginate(ctx, 1, 3)
	if err != nil || len(items) != 3 || total != 10 {
		t.Fatalf("filtered page items=%d total=%d err=%v", len(items), total, err)
	}
	if _, _, err := qs.Paginate(ctx, 1, 0); err == nil {
		t.Fatal("Paginate accepted perPage 0")
	}
}

func firstManagedName(items []managedItem) string {
	if len(items) == 0 {
		return ""
	}
	return items[0].Name
}

func TestPaginateWithSelectRelatedAndFallbackDistinct(t *testing.T) {
	ctx, _ := phase13Fixture(t)
	if err := TryRegister[managedItem](); err != nil {
		t.Fatal(err)
	}
	parent := &reverseParent{Name: "parent"}
	if err := Create(ctx, parent); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 12; i++ {
		if err := Create(ctx, &reverseChild{Parent: FK[reverseParent]{ID: parent.ID}, Name: fmt.Sprintf("child-%02d", i)}); err != nil {
			t.Fatal(err)
		}
	}
	items, total, err := Objects[reverseChild]().SelectRelated("Parent").OrderBy("Name").Paginate(ctx, 2, 5)
	if err != nil || len(items) != 5 || total != 12 {
		t.Fatalf("related page len=%d total=%d err=%v", len(items), total, err)
	}
	for _, item := range items {
		if item.Parent.Value == nil || item.Parent.Value.Name != "parent" {
			t.Fatalf("SelectRelated not populated: %+v", item.Parent)
		}
	}
	// Distinct selects force the portable two-query fallback.
	distinctItems, distinctTotal, err := Objects[reverseChild]().Distinct().OrderBy("Name").Paginate(ctx, 1, 5)
	if err != nil || len(distinctItems) != 5 || distinctTotal != 12 {
		t.Fatalf("distinct page len=%d total=%d err=%v", len(distinctItems), distinctTotal, err)
	}
	// Early cancellation should still return an error rather than stale data.
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, _, err := Objects[reverseChild]().Paginate(canceled, 1, 5); err == nil {
		t.Fatal("Paginate ignored canceled context")
	}
}

func TestParallelAndBatchedPrefetch(t *testing.T) {
	ctx, _ := phase13Fixture(t)
	_ = ctx
	// Use the dedicated SQLite fixture with Author (FK) and Tags (M2M).
	db, _ := sqliteFixture(t)
	ctx = context.Background()
	author := &sqAuthor{Name: "Prefetch Author"}
	if err := Create(ctx, author); err != nil {
		t.Fatal(err)
	}
	tags := []*sqTag{{Name: "go"}, {Name: "sql"}, {Name: "orm"}}
	for _, tag := range tags {
		if err := Create(ctx, tag); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 8; i++ {
		post := &sqPost{Title: fmt.Sprintf("post-%d", i), Author: FK[sqAuthor]{ID: author.ID}}
		if err := Create(ctx, post); err != nil {
			t.Fatal(err)
		}
		if err := post.Tags.Add(ctx, tags[i%len(tags)], tags[(i+1)%len(tags)]); err != nil {
			t.Fatal(err)
		}
	}
	posts, err := Objects[sqPost]().PrefetchRelated("Author", "Tags", "Author").OrderBy("ID").All(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(posts) != 8 {
		t.Fatalf("posts = %d", len(posts))
	}
	for i, post := range posts {
		if post.Author.Value == nil || post.Author.Value.Name != "Prefetch Author" {
			t.Fatalf("post %d author = %+v", i, post.Author)
		}
		if len(post.Tags.Values) != 2 {
			t.Fatalf("post %d tags = %+v", i, post.Tags.Values)
		}
	}
	// Verify the batched path uses the same results as individual M2M loads.
	direct, err := Objects[sqPost]().Filter("ID", posts[0].ID).First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	got, err := direct.Tags.All(ctx)
	if err != nil || len(got) != len(posts[0].Tags.Values) {
		t.Fatalf("direct tags = %+v, %v", got, err)
	}
	_ = db
}

func TestPrefetchReverseBatchesChildren(t *testing.T) {
	db, _ := sqliteFixture(t)
	ctx := context.Background()
	var authors []*sqAuthor
	for _, name := range []string{"One", "Two", "Three"} {
		author := &sqAuthor{Name: name}
		if err := Create(ctx, author); err != nil {
			t.Fatal(err)
		}
		authors = append(authors, author)
	}
	for i := 0; i < 6; i++ {
		post := &sqPost{
			Title:  fmt.Sprintf("post-%d", i),
			Author: FK[sqAuthor]{ID: authors[i%2].ID},
		}
		if err := Create(ctx, post); err != nil {
			t.Fatal(err)
		}
	}
	byAuthor, err := PrefetchReverse[sqPost](ctx, authors, "posts")
	if err != nil {
		t.Fatal(err)
	}
	if len(byAuthor) != 3 {
		t.Fatalf("groups = %d, want 3", len(byAuthor))
	}
	if len(byAuthor[authors[0].ID]) != 3 || len(byAuthor[authors[1].ID]) != 3 || len(byAuthor[authors[2].ID]) != 0 {
		t.Fatalf("group sizes = 3/3/%d", len(byAuthor[authors[2].ID]))
	}
	if _, err := PrefetchReverse[sqPost](ctx, authors, "missing"); err == nil {
		t.Fatal("unknown reverse relation accepted")
	}
	_ = db
}

func TestBatchAndPluckSQLite(t *testing.T) {
	ctx, _ := phase13Fixture(t)
	if err := TryRegister[managedItem](); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 5; i++ {
		if err := Create(ctx, &managedItem{Name: fmt.Sprintf("batch-%02d", i)}); err != nil {
			t.Fatal(err)
		}
	}
	first := NewBatchQuery(Objects[managedItem]().Filter("Name__startswith", "BATCH-0").OrderBy("Name"))
	second := NewBatchQuery(Objects[managedItem]().OrderBy("-Name").Limit(2))
	if err := Batch(ctx, first, second); err != nil {
		t.Fatal(err)
	}
	if len(first.Items) != 5 || len(second.Items) != 2 || second.Items[0].Name != "BATCH-04" {
		t.Fatalf("batch results first=%d second=%+v", len(first.Items), second.Items)
	}
	ids, err := Pluck[int64](ctx, Objects[managedItem]().OrderBy("Name"), "ID")
	if err != nil || len(ids) != 5 || ids[0] == 0 {
		t.Fatalf("Pluck = %v, %v", ids, err)
	}
	if _, err := Pluck[int64](ctx, "not a queryset", "ID"); err == nil {
		t.Fatal("Pluck accepted a non-queryset")
	}
	// Batch errors propagate without leaving SQLite unusable.
	bad := NewBatchQuery(Objects[managedItem]().Filter("MissingField", 1))
	if err := Batch(ctx, bad); err == nil {
		t.Fatal("Batch with invalid field succeeded")
	}
	// Batch inside a transaction falls back to sequential execution.
	var txItems []managedItem
	err = Atomic(ctx, func(txCtx context.Context) error {
		item := NewBatchQuery(Objects[managedItem]().OrderBy("Name"))
		if err := Batch(txCtx, item); err != nil {
			return err
		}
		txItems = item.Items
		return nil
	})
	if err != nil || len(txItems) != 5 {
		t.Fatalf("transaction batch items=%d err=%v", len(txItems), err)
	}
	_ = ctx
}
