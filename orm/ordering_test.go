package orm

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/rroblf01/foundry/v3/db/sqlite"
)

type orderedTag struct {
	Model
	Name string `foundry:"CharField,max_length=20"`
}

type orderedPost struct {
	Model
	Title string          `foundry:"CharField,max_length=20"`
	Tags  M2M[orderedTag] `foundry:"ManyToMany"`
}

func TestRandomReverseAndM2MSet(t *testing.T) {
	Register[orderedTag]()
	Register[orderedPost]()
	ctx := context.Background()
	database, err := sqlite.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	defer SetDatabase(database)()
	for _, statement := range []string{
		`CREATE TABLE orm_ordered_tag (id INTEGER PRIMARY KEY, name TEXT NOT NULL)`,
		`CREATE TABLE orm_ordered_post (id INTEGER PRIMARY KEY, title TEXT NOT NULL)`,
		`CREATE TABLE orm_ordered_post_tags (ordered_post_id INTEGER, ordered_tag_id INTEGER, UNIQUE(ordered_post_id, ordered_tag_id))`,
	} {
		if _, err := database.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	tags := []*orderedTag{{Name: "a"}, {Name: "b"}, {Name: "c"}}
	for _, tag := range tags {
		if err := Create(ctx, tag); err != nil {
			t.Fatal(err)
		}
	}
	all, err := Objects[orderedTag]().OrderBy("Name").Reverse().All(ctx)
	if err != nil || len(all) != 3 || all[0].Name != "c" {
		t.Fatalf("Reverse = %v, %v", all, err)
	}
	all, err = Objects[orderedTag]().OrderBy("?").All(ctx)
	if err != nil || len(all) != 3 {
		t.Fatalf("random = %v, %v", all, err)
	}
	post := &orderedPost{Title: "p"}
	if err := Create(ctx, post); err != nil {
		t.Fatal(err)
	}
	for _, wanted := range [][]*orderedTag{{tags[0], tags[1]}, {tags[1], tags[2]}, {}} {
		if err := post.Tags.Set(ctx, wanted...); err != nil {
			t.Fatal(err)
		}
		got, err := post.Tags.All(ctx)
		if err != nil || len(got) != len(wanted) {
			t.Fatalf("Set(%d) = %v, %v", len(wanted), got, err)
		}
	}
}
