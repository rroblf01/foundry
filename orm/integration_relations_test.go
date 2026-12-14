package orm

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v3/db/postgres"
	"github.com/rroblf01/foundry/v3/errs"
)

type itRelAuthor struct {
	Model
	Name   string `foundry:"CharField,max_length=100,unique"`
	Age    *int   `foundry:"IntegerField,null"`
	Active bool   `foundry:"BooleanField,default=true"`
}

func (itRelAuthor) Meta() Meta { return Meta{TableName: "it_rel_authors"} }

type itRelTag struct {
	Model
	Name string `foundry:"CharField,max_length=50,unique"`
}

func (itRelTag) Meta() Meta { return Meta{TableName: "it_rel_tags"} }

type itRelPost struct {
	Model
	Title    string          `foundry:"CharField,max_length=200"`
	Author   FK[itRelAuthor] `foundry:"ForeignKey,on_delete=CASCADE,related_name=posts"`
	Editor   FK[itRelAuthor] `foundry:"ForeignKey,on_delete=SET_NULL,null,related_name=edited"`
	Featured FK[itRelAuthor] `foundry:"OneToOne,on_delete=SET_NULL,null,related_name=featured"`
	Tags     M2M[itRelTag]   `foundry:"ManyToMany,related_name=posts"`
	Created  time.Time       `foundry:"DateTimeField,auto_now_add"`
}

func (itRelPost) Meta() Meta {
	return Meta{TableName: "it_rel_posts", Ordering: []string{"id"}}
}

func init() {
	Register[itRelAuthor]()
	Register[itRelTag]()
	Register[itRelPost]()
}

func relationTables(t *testing.T) *postgres.Pool {
	t.Helper()
	pool := integrationPool(t)
	ctx := context.Background()
	statements := []string{
		`DROP TABLE IF EXISTS it_rel_posts_tags`,
		`DROP TABLE IF EXISTS it_rel_posts`,
		`DROP TABLE IF EXISTS it_rel_tags`,
		`DROP TABLE IF EXISTS it_rel_authors`,
		`CREATE TABLE it_rel_authors (
			id BIGSERIAL PRIMARY KEY,
			name VARCHAR(100) NOT NULL UNIQUE,
			age INTEGER,
			active BOOLEAN NOT NULL DEFAULT true
		)`,
		`CREATE TABLE it_rel_tags (
			id BIGSERIAL PRIMARY KEY,
			name VARCHAR(50) NOT NULL UNIQUE
		)`,
		`CREATE TABLE it_rel_posts (
			id BIGSERIAL PRIMARY KEY,
			title VARCHAR(200) NOT NULL,
			author_id BIGINT NOT NULL REFERENCES it_rel_authors(id) ON DELETE CASCADE,
			editor_id BIGINT REFERENCES it_rel_authors(id) ON DELETE SET NULL,
			featured_id BIGINT UNIQUE REFERENCES it_rel_authors(id) ON DELETE SET NULL,
			created TIMESTAMPTZ NOT NULL
		)`,
		`CREATE TABLE it_rel_posts_tags (
			it_rel_post_id BIGINT NOT NULL REFERENCES it_rel_posts(id) ON DELETE CASCADE,
			it_rel_tag_id BIGINT NOT NULL REFERENCES it_rel_tags(id) ON DELETE CASCADE,
			UNIQUE (it_rel_post_id, it_rel_tag_id)
		)`,
	}
	for _, statement := range statements {
		if _, err := pool.Exec(ctx, statement); err != nil {
			t.Fatalf("setup: %v", err)
		}
	}
	t.Cleanup(func() {
		cleanup := context.Background()
		for _, statement := range statements[:4] {
			_, _ = pool.Exec(cleanup, statement)
		}
	})
	return pool
}

func TestIntegrationRelations(t *testing.T) {
	pool := relationTables(t)
	ctx := context.Background()

	alice := itRelAuthor{Name: "Alice", Age: ptr(30)}
	bob := itRelAuthor{Name: "Bob", Age: ptr(40)}
	for _, author := range []*itRelAuthor{&alice, &bob} {
		if err := Create(ctx, author); err != nil {
			t.Fatalf("create author: %v", err)
		}
	}
	goTag := itRelTag{Name: "go"}
	sqlTag := itRelTag{Name: "sql"}
	for _, tag := range []*itRelTag{&goTag, &sqlTag} {
		if err := Create(ctx, tag); err != nil {
			t.Fatalf("create tag: %v", err)
		}
	}

	post := itRelPost{Title: "Relations"}
	if err := post.Author.Set(&alice); err != nil {
		t.Fatal(err)
	}
	if err := post.Editor.Set(&bob); err != nil {
		t.Fatal(err)
	}
	if err := Create(ctx, &post); err != nil {
		t.Fatalf("create post: %v", err)
	}
	if post.Author.ID != alice.ID || post.Editor.ID != bob.ID {
		t.Fatalf("stored fks = %+v", post)
	}
	if err := post.Tags.Add(ctx, &goTag); err != nil {
		t.Fatalf("add tag: %v", err)
	}
	if err := post.Tags.Add(ctx, &goTag); err != nil {
		t.Fatalf("duplicate add: %v", err)
	}
	if err := post.Tags.Add(ctx, &sqlTag); err != nil {
		t.Fatalf("add sql tag: %v", err)
	}

	// Loading the foreign key on demand.
	loaded, err := Objects[itRelPost]().Get(ctx, "Title", "Relations")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if loaded.Author.Value != nil {
		t.Error("the foreign key should be lazy before SelectRelated")
	}
	author, err := loaded.Author.Get(ctx)
	if err != nil || author.Name != "Alice" {
		t.Fatalf("author = %+v, %v", author, err)
	}

	// SelectRelated loads the joins eagerly.
	joined, err := Objects[itRelPost]().SelectRelated("Author", "Editor").Get(ctx, "id", post.ID)
	if err != nil {
		t.Fatalf("select_related: %v", err)
	}
	if joined.Author.Value == nil || joined.Author.Value.Name != "Alice" {
		t.Fatalf("joined author = %+v", joined.Author)
	}
	if joined.Editor.Value == nil || joined.Editor.Value.Name != "Bob" {
		t.Fatalf("joined editor = %+v", joined.Editor)
	}

	// Relation lookups use subqueries.
	if total, err := Objects[itRelPost]().Filter("Author__Name", "Alice").Count(ctx); err != nil || total != 1 {
		t.Fatalf("author lookup = %d, %v", total, err)
	}
	if total, err := Objects[itRelPost]().Filter("Author__Age__gte", 18).Count(ctx); err != nil || total != 1 {
		t.Fatalf("nested lookup = %d, %v", total, err)
	}
	if total, err := Objects[itRelPost]().Filter("Tags__Name", "go").Count(ctx); err != nil || total != 1 {
		t.Fatalf("m2m lookup = %d, %v", total, err)
	}
	if total, err := Objects[itRelPost]().Filter("Editor__isnull", true).Count(ctx); err != nil || total != 0 {
		t.Fatalf("fk isnull = %d, %v", total, err)
	}

	// PrefetchRelated fills the cache.
	prefetched, err := Objects[itRelPost]().PrefetchRelated("Tags").Get(ctx, "id", post.ID)
	if err != nil {
		t.Fatalf("prefetch: %v", err)
	}
	if len(prefetched.Tags.Values) != 2 {
		t.Fatalf("prefetched tags = %+v", prefetched.Tags.Values)
	}
	tags, err := prefetched.Tags.All(ctx)
	if err != nil || len(tags) != 2 {
		t.Fatalf("tags = %+v, %v", tags, err)
	}

	// Annotate groups and counts.
	rows, err := Objects[itRelPost]().GroupBy("Author").Annotate(ctx,
		CountAgg("ID").As("posts"))
	if err != nil {
		t.Fatalf("annotate: %v", err)
	}
	if len(rows) != 1 || rows[0]["author_id"] != alice.ID || rows[0]["posts"] != int64(1) {
		t.Fatalf("annotation rows = %v", rows)
	}

	// OneToOne is unique at the database level.
	if _, err := pool.Exec(ctx, `UPDATE it_rel_posts SET featured_id = $1 WHERE id = $2`, bob.ID, post.ID); err != nil {
		t.Fatal(err)
	}
	second := itRelPost{Title: "Second"}
	if err := second.Author.Set(&alice); err != nil {
		t.Fatal(err)
	}
	if err := second.Featured.Set(&bob); err != nil {
		t.Fatal(err)
	}
	if err := Create(ctx, &second); !errors.Is(err, errs.ErrIntegrity) {
		t.Fatalf("one-to-one duplicate error = %v, want ErrIntegrity", err)
	}

	// Removing and clearing many-to-many links.
	if err := prefetched.Tags.Remove(ctx, &goTag); err != nil {
		t.Fatalf("remove: %v", err)
	}
	if total, err := Objects[itRelPost]().Filter("Tags__Name", "go").Count(ctx); err != nil || total != 0 {
		t.Fatalf("m2m after remove = %d, %v", total, err)
	}
	if err := prefetched.Tags.Clear(ctx); err != nil {
		t.Fatalf("clear: %v", err)
	}
	remaining, err := prefetched.Tags.All(ctx)
	if err != nil || len(remaining) != 0 {
		t.Fatalf("tags after clear = %+v, %v", remaining, err)
	}
}

func TestIntegrationRelationDeletes(t *testing.T) {
	pool := relationTables(t)
	ctx := context.Background()

	owner := itRelAuthor{Name: "Owner"}
	editor := itRelAuthor{Name: "Editor"}
	if err := Create(ctx, &owner); err != nil {
		t.Fatal(err)
	}
	if err := Create(ctx, &editor); err != nil {
		t.Fatal(err)
	}
	tag := itRelTag{Name: "cascade"}
	if err := Create(ctx, &tag); err != nil {
		t.Fatal(err)
	}
	post := itRelPost{Title: "Cascade"}
	if err := post.Author.Set(&owner); err != nil {
		t.Fatal(err)
	}
	if err := post.Editor.Set(&editor); err != nil {
		t.Fatal(err)
	}
	if err := Create(ctx, &post); err != nil {
		t.Fatal(err)
	}
	if err := post.Tags.Add(ctx, &tag); err != nil {
		t.Fatal(err)
	}

	// ON DELETE CASCADE removes the post and its join rows.
	if err := owner.Delete(ctx); err != nil {
		t.Fatalf("delete owner: %v", err)
	}
	if total, err := Objects[itRelPost]().Count(ctx); err != nil || total != 0 {
		t.Fatalf("posts after cascade = %d, %v", total, err)
	}
	var throughRows int64
	rows, err := pool.Query(ctx, `SELECT count(*) FROM it_rel_posts_tags`)
	if err != nil {
		t.Fatal(err)
	}
	if rows.Next() {
		if err := rows.Scan(&throughRows); err != nil {
			t.Fatal(err)
		}
	}
	rows.Close()
	if throughRows != 0 {
		t.Errorf("join rows after cascade = %d", throughRows)
	}

	// ON DELETE SET NULL keeps the post and clears the editor.
	post2 := itRelPost{Title: "SetNull"}
	other := itRelAuthor{Name: "Other"}
	if err := Create(ctx, &other); err != nil {
		t.Fatal(err)
	}
	if err := post2.Author.Set(&other); err != nil {
		t.Fatal(err)
	}
	if err := post2.Editor.Set(&editor); err != nil {
		t.Fatal(err)
	}
	if err := Create(ctx, &post2); err != nil {
		t.Fatal(err)
	}
	if err := editor.Delete(ctx); err != nil {
		t.Fatal(err)
	}
	reloaded, err := Objects[itRelPost]().Get(ctx, "id", post2.ID)
	if err != nil {
		t.Fatalf("get after set null: %v", err)
	}
	if reloaded.Editor.ID != 0 || reloaded.Editor.Value != nil {
		t.Fatalf("editor = %+v", reloaded.Editor)
	}
	if reloaded.Author.ID != other.ID {
		t.Fatalf("author = %+v", reloaded.Author)
	}
}
