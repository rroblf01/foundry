package orm

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/rroblf01/foundry/v3/db/sqlite"
)

type compositeItem struct {
	Model
	Code string `foundry:"CharField,max_length=20"`
	Seq  int    `foundry:"IntegerField"`
	Name string `foundry:"CharField,max_length=100"`
}

func (compositeItem) Meta() Meta {
	return Meta{TableName: "composite_items", PrimaryKey: []string{"Code", "Seq"}}
}

type reverseParent struct {
	Model
	Name string `foundry:"CharField,max_length=100"`
}

func (reverseParent) Meta() Meta { return Meta{TableName: "reverse_parents"} }

type reverseChild struct {
	Model
	Parent FK[reverseParent] `foundry:"ForeignKey,on_delete=CASCADE,related_name=children"`
	Name   string            `foundry:"CharField,max_length=100"`
}

func (reverseChild) Meta() Meta { return Meta{TableName: "reverse_children"} }

func phase13Fixture(t *testing.T) (context.Context, *sqlite.DB) {
	t.Helper()
	ctx := context.Background()
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "phase13.db"))
	if err != nil {
		t.Fatal(err)
	}
	restore := SetDatabase(connection)
	t.Cleanup(func() { restore(); connection.Close() })
	for _, statement := range []string{
		`CREATE TABLE composite_items (code TEXT NOT NULL, seq INTEGER NOT NULL, name TEXT NOT NULL, PRIMARY KEY (code, seq))`,
		`CREATE TABLE reverse_parents (id INTEGER PRIMARY KEY, name TEXT NOT NULL)`,
		`CREATE TABLE reverse_children (id INTEGER PRIMARY KEY, parent_id INTEGER NOT NULL, name TEXT NOT NULL)`,
		`CREATE TABLE managed_items (id INTEGER PRIMARY KEY, name TEXT NOT NULL)`,
	} {
		if _, err := connection.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	for _, model := range []func() error{
		func() error { return TryRegister[compositeItem]() },
		func() error { return TryRegister[reverseParent]() },
		func() error { return TryRegister[reverseChild]() },
		func() error { return TryRegister[managedItem]() },
	} {
		if err := model(); err != nil {
			t.Fatal(err)
		}
	}
	return ctx, connection
}

func TestCompositeInBulkKeys(t *testing.T) {
	ctx, _ := phase13Fixture(t)
	first := &compositeItem{Code: "a", Seq: 1, Name: "first"}
	second := &compositeItem{Code: "a", Seq: 2, Name: "second"}
	third := &compositeItem{Code: "b", Seq: 1, Name: "third"}
	for _, item := range []*compositeItem{first, second, third} {
		if err := Create(ctx, item); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := Objects[compositeItem]().InBulkKeys(ctx, [][]any{{"a", 1}, {"b", 1}})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("rows = %+v", rows)
	}
	if _, ok := rows[keyString([]any{"a", int64(1)})]; !ok {
		t.Fatalf("keys = %+v", rows)
	}
	if _, err := Objects[compositeItem]().InBulkKeys(ctx, [][]any{{"a"}}); err == nil {
		t.Fatal("short composite key accepted")
	}
}

func TestReverseRelations(t *testing.T) {
	ctx, _ := phase13Fixture(t)
	parent := &reverseParent{Name: "parent"}
	if err := Create(ctx, parent); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"one", "two"} {
		if err := Create(ctx, &reverseChild{Parent: FK[reverseParent]{Value: parent, ID: parent.ID}, Name: name}); err != nil {
			t.Fatal(err)
		}
	}
	children, err := RelatedAll[reverseChild](ctx, parent, "children")
	if err != nil || len(children) != 2 {
		t.Fatalf("children = %+v, %v", children, err)
	}
	count, err := Related[reverseChild](ctx, parent, "children")
	if err != nil {
		t.Fatal(err)
	}
	if n, err := count.Count(ctx); err != nil || n != 2 {
		t.Fatalf("count = %d, %v", n, err)
	}
	if _, err := Related[reverseChild](ctx, parent, "missing"); err == nil {
		t.Fatal("unknown relation accepted")
	}
}

func TestIterator(t *testing.T) {
	ctx, _ := phase13Fixture(t)
	if err := TryRegister[managedItem](); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"a", "b", "c"} {
		if err := Create(ctx, &managedItem{Name: name}); err != nil {
			t.Fatal(err)
		}
	}
	iterator, err := Objects[managedItem]().OrderBy("Name").Iterator(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer iterator.Close()
	count := 0
	for iterator.Next() {
		value := iterator.Value()
		if value == nil || value.Name == "" {
			t.Fatalf("value = %+v", value)
		}
		count++
	}
	if count != 3 || iterator.Err() != nil {
		t.Fatalf("count = %d, err = %v", count, iterator.Err())
	}
	if iterator.Next() {
		t.Fatal("iterator advanced past the end")
	}
}

type nestedCountry struct {
	Model
	Name string `foundry:"CharField,max_length=100"`
}

func (nestedCountry) Meta() Meta { return Meta{TableName: "nested_countries"} }

type nestedAuthor struct {
	Model
	Name    string            `foundry:"CharField,max_length=100"`
	Country FK[nestedCountry] `foundry:"ForeignKey,on_delete=CASCADE"`
}

func (nestedAuthor) Meta() Meta { return Meta{TableName: "nested_authors"} }

type nestedPost struct {
	Model
	Title  string           `foundry:"CharField,max_length=100"`
	Author FK[nestedAuthor] `foundry:"ForeignKey,on_delete=CASCADE"`
}

func (nestedPost) Meta() Meta { return Meta{TableName: "nested_posts"} }

func TestNestedSelectRelated(t *testing.T) {
	ctx, connection := phase13Fixture(t)
	for _, statement := range []string{
		`CREATE TABLE nested_countries (id INTEGER PRIMARY KEY, name TEXT NOT NULL)`,
		`CREATE TABLE nested_authors (id INTEGER PRIMARY KEY, name TEXT NOT NULL, country_id INTEGER NOT NULL)`,
		`CREATE TABLE nested_posts (id INTEGER PRIMARY KEY, title TEXT NOT NULL, author_id INTEGER NOT NULL)`,
	} {
		if _, err := connection.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	for _, model := range []func() error{
		func() error { return TryRegister[nestedCountry]() },
		func() error { return TryRegister[nestedAuthor]() },
		func() error { return TryRegister[nestedPost]() },
	} {
		if err := model(); err != nil {
			t.Fatal(err)
		}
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
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Author.Value == nil || loaded.Author.Value.Country.Value == nil ||
		loaded.Author.Value.Country.Value.Name != "Spain" {
		t.Fatalf("nested relation = %+v", loaded.Author)
	}
}

type throughTag struct {
	Model
	Name string `foundry:"CharField,max_length=100"`
}

func (throughTag) Meta() Meta { return Meta{TableName: "through_tags"} }

type throughParent struct {
	Model
	Name string          `foundry:"CharField,max_length=100"`
	Tags M2M[throughTag] `foundry:"ManyToMany,through=throughMembership"`
}

func (throughParent) Meta() Meta { return Meta{TableName: "through_parents"} }

type throughMembership struct {
	Model
	Parent FK[throughParent] `foundry:"ForeignKey,on_delete=CASCADE"`
	Tag    FK[throughTag]    `foundry:"ForeignKey,on_delete=CASCADE"`
	Extra  string            `foundry:"CharField,max_length=20,blank"`
}

func (throughMembership) Meta() Meta { return Meta{TableName: "through_memberships"} }

func TestM2MThrough(t *testing.T) {
	ctx, connection := phase13Fixture(t)
	for _, statement := range []string{
		`CREATE TABLE through_tags (id INTEGER PRIMARY KEY, name TEXT NOT NULL)`,
		`CREATE TABLE through_parents (id INTEGER PRIMARY KEY, name TEXT NOT NULL)`,
		`CREATE TABLE through_memberships (id INTEGER PRIMARY KEY, parent_id INTEGER NOT NULL, tag_id INTEGER NOT NULL, extra TEXT NOT NULL DEFAULT '')`,
	} {
		if _, err := connection.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	for _, model := range []func() error{
		func() error { return TryRegister[throughTag]() },
		func() error { return TryRegister[throughMembership]() },
		func() error { return TryRegister[throughParent]() },
	} {
		if err := model(); err != nil {
			t.Fatal(err)
		}
	}
	schema, err := SchemaFor[throughParent]()
	if err != nil {
		t.Fatal(err)
	}
	if len(schema.ManyToMany) != 1 || schema.ManyToMany[0].Through != "through_memberships" ||
		schema.ManyToMany[0].OwnerColumn != "parent_id" || schema.ManyToMany[0].TargetColumn != "tag_id" {
		t.Fatalf("m2m schema = %+v", schema.ManyToMany)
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
		t.Fatalf("tags = %+v, %v", tags, err)
	}
	if err := parent.Tags.Remove(ctx, tag); err != nil {
		t.Fatal(err)
	}
	if tags, err := parent.Tags.All(ctx); err != nil || len(tags) != 0 {
		t.Fatalf("after remove = %+v, %v", tags, err)
	}
}
