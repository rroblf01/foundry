package orm

import (
	"context"
	"testing"
)

func TestPhase13Postgres(t *testing.T) {
	for _, model := range []func() error{
		func() error { return TryRegister[throughTag]() },
		func() error { return TryRegister[throughMembership]() },
		func() error { return TryRegister[throughParent]() },
		func() error { return TryRegister[nestedCountry]() },
		func() error { return TryRegister[nestedAuthor]() },
		func() error { return TryRegister[nestedPost]() },
		func() error { return TryRegister[compositeItem]() },
		func() error { return TryRegister[reverseParent]() },
		func() error { return TryRegister[reverseChild]() },
	} {
		if err := model(); err != nil {
			t.Fatal(err)
		}
	}
	pool := integrationPool(t)
	ctx := context.Background()
	statements := []string{
		`DROP TABLE IF EXISTS through_memberships`,
		`DROP TABLE IF EXISTS through_parents`,
		`DROP TABLE IF EXISTS through_tags`,
		`DROP TABLE IF EXISTS nested_posts`,
		`DROP TABLE IF EXISTS nested_authors`,
		`DROP TABLE IF EXISTS nested_countries`,
		`DROP TABLE IF EXISTS composite_items`,
		`DROP TABLE IF EXISTS reverse_children`,
		`DROP TABLE IF EXISTS reverse_parents`,
		`CREATE TABLE composite_items (code TEXT NOT NULL, seq INTEGER NOT NULL, name TEXT NOT NULL, PRIMARY KEY (code, seq))`,
		`CREATE TABLE reverse_parents (id BIGSERIAL PRIMARY KEY, name TEXT NOT NULL)`,
		`CREATE TABLE reverse_children (id BIGSERIAL PRIMARY KEY, parent_id BIGINT NOT NULL, name TEXT NOT NULL)`,
		`CREATE TABLE nested_countries (id BIGSERIAL PRIMARY KEY, name TEXT NOT NULL)`,
		`CREATE TABLE nested_authors (id BIGSERIAL PRIMARY KEY, name TEXT NOT NULL, country_id BIGINT NOT NULL)`,
		`CREATE TABLE nested_posts (id BIGSERIAL PRIMARY KEY, title TEXT NOT NULL, author_id BIGINT NOT NULL)`,
		`CREATE TABLE through_tags (id BIGSERIAL PRIMARY KEY, name TEXT NOT NULL)`,
		`CREATE TABLE through_parents (id BIGSERIAL PRIMARY KEY, name TEXT NOT NULL)`,
		`CREATE TABLE through_memberships (id BIGSERIAL PRIMARY KEY, parent_id BIGINT NOT NULL, tag_id BIGINT NOT NULL, extra TEXT NOT NULL DEFAULT '')`,
	}
	for _, statement := range statements {
		if _, err := pool.Exec(ctx, statement); err != nil {
			t.Fatalf("%s: %v", statement, err)
		}
	}
	t.Cleanup(func() {
		for _, table := range []string{"through_memberships", "through_parents", "through_tags", "nested_posts", "nested_authors", "nested_countries", "composite_items", "reverse_children", "reverse_parents"} {
			_, _ = pool.Exec(context.Background(), "DROP TABLE IF EXISTS "+table)
		}
	})

	first := &compositeItem{Code: "a", Seq: 1, Name: "first"}
	second := &compositeItem{Code: "b", Seq: 2, Name: "second"}
	for _, item := range []*compositeItem{first, second} {
		if err := Create(ctx, item); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := Objects[compositeItem]().InBulkKeys(ctx, [][]any{{"a", 1}, {"b", 2}})
	if err != nil || len(rows) != 2 {
		t.Fatalf("composite = %+v, %v", rows, err)
	}

	country := &nestedCountry{Name: "Spain"}
	if err := Create(ctx, country); err != nil {
		t.Fatal(err)
	}
	author := &nestedAuthor{Name: "Author", Country: FK[nestedCountry]{Value: country, ID: country.ID}}
	if err := Create(ctx, author); err != nil {
		t.Fatal(err)
	}
	post := &nestedPost{Title: "Post", Author: FK[nestedAuthor]{Value: author, ID: author.ID}}
	if err := Create(ctx, post); err != nil {
		t.Fatal(err)
	}
	loaded, err := Objects[nestedPost]().SelectRelated("Author.Country").Get(ctx, "ID", post.ID)
	if err != nil || loaded.Author.Value == nil || loaded.Author.Value.Country.Value == nil ||
		loaded.Author.Value.Country.Value.Name != "Spain" {
		t.Fatalf("nested = %+v, %v", loaded, err)
	}

	parent := &throughParent{Name: "parent"}
	if err := Create(ctx, parent); err != nil {
		t.Fatal(err)
	}
	tag := &throughTag{Name: "tag"}
	if err := Create(ctx, tag); err != nil {
		t.Fatal(err)
	}
	if err := parent.Tags.Add(ctx, tag); err != nil {
		t.Fatal(err)
	}
	tags, err := parent.Tags.All(ctx)
	if err != nil || len(tags) != 1 || tags[0].ID != tag.ID {
		t.Fatalf("through = %+v, %v", tags, err)
	}
	if children, err := RelatedAll[reverseChild](ctx, &reverseParent{Model: Model{ID: -1}}, "children"); err != nil || len(children) != 0 {
		t.Fatalf("reverse empty = %+v, %v", children, err)
	}
}
