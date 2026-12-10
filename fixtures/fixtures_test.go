package fixtures

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/db/sqlite"
	"github.com/rroblf01/foundry/orm"
)

type fxAuthor struct {
	orm.Model
	Name string `foundry:"CharField,max_length=100"`
}

func (fxAuthor) Meta() orm.Meta { return orm.Meta{TableName: "fx_authors"} }

type fxTag struct {
	orm.Model
	Name string `foundry:"CharField,max_length=100"`
}

func (fxTag) Meta() orm.Meta { return orm.Meta{TableName: "fx_tags"} }

type fxPost struct {
	orm.Model
	Title  string           `foundry:"CharField,max_length=100"`
	Author orm.FK[fxAuthor] `foundry:"ForeignKey,on_delete=CASCADE"`
	Tags   orm.M2M[fxTag]   `foundry:"ManyToMany"`
}

func (fxPost) Meta() orm.Meta { return orm.Meta{TableName: "fx_posts"} }

func init() {
	_ = orm.TryRegister[fxAuthor]()
	_ = orm.TryRegister[fxTag]()
	_ = orm.TryRegister[fxPost]()
}

func openFixtureDB(t *testing.T) *sqlite.DB {
	t.Helper()
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "fixtures.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = connection.Close() })
	restore := orm.SetDatabase(connection)
	t.Cleanup(restore)
	ctx := context.Background()
	for _, statement := range []string{
		`CREATE TABLE fx_authors (id INTEGER PRIMARY KEY, name TEXT NOT NULL)`,
		`CREATE TABLE fx_tags (id INTEGER PRIMARY KEY, name TEXT NOT NULL)`,
		`CREATE TABLE fx_posts (id INTEGER PRIMARY KEY, title TEXT NOT NULL, author_id INTEGER NOT NULL REFERENCES fx_authors (id) ON DELETE CASCADE)`,
		`CREATE TABLE fx_posts_tags (fx_post_id INTEGER NOT NULL, fx_tag_id INTEGER NOT NULL)`,
	} {
		if _, err := connection.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	return connection
}

func seedFixtures(t *testing.T, ctx context.Context) (*fxAuthor, *fxPost, []*fxTag) {
	t.Helper()
	author := &fxAuthor{Name: "Alice"}
	if err := orm.Create(ctx, author); err != nil {
		t.Fatal(err)
	}
	first := &fxTag{Name: "go"}
	second := &fxTag{Name: "django"}
	if err := orm.Create(ctx, first); err != nil {
		t.Fatal(err)
	}
	if err := orm.Create(ctx, second); err != nil {
		t.Fatal(err)
	}
	post := &fxPost{Title: "Hello"}
	if err := post.Author.Set(author); err != nil {
		t.Fatal(err)
	}
	if err := orm.Create(ctx, post); err != nil {
		t.Fatal(err)
	}
	if err := post.Tags.Add(ctx, first, second); err != nil {
		t.Fatal(err)
	}
	return author, post, []*fxTag{first, second}
}

func TestDumpAndLoad(t *testing.T) {
	openFixtureDB(t)
	ctx := context.Background()
	author, post, tags := seedFixtures(t, ctx)

	data, err := Dump(ctx, DumpOptions{Indent: 2})
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	for _, want := range []string{`"model": "fixtures.fxAuthor"`, `"model": "fixtures.fxPost"`, `"Title": "Hello"`, `"Tags"`} {
		if !strings.Contains(text, want) {
			t.Errorf("fixture missing %q:\n%s", want, text)
		}
	}
	var records []Record
	if err := json.Unmarshal(data, &records); err != nil {
		t.Fatal(err)
	}
	if len(records) != 4 {
		t.Fatalf("records = %d", len(records))
	}

	// Load into a fresh database.
	openFixtureDB(t)
	if err := Load(ctx, data); err != nil {
		t.Fatal(err)
	}
	loadedAuthor, err := orm.Objects[fxAuthor]().Get(ctx, "ID", author.ID)
	if err != nil || loadedAuthor.Name != "Alice" {
		t.Fatalf("author = %+v, %v", loadedAuthor, err)
	}
	loadedPost, err := orm.Objects[fxPost]().Get(ctx, "ID", post.ID)
	if err != nil || loadedPost.Title != "Hello" || loadedPost.Author.ID != author.ID {
		t.Fatalf("post = %+v, %v", loadedPost, err)
	}
	loadedTags, err := loadedPost.Tags.All(ctx)
	if err != nil || len(loadedTags) != len(tags) {
		t.Fatalf("tags = %v, %v", loadedTags, err)
	}
	if loadedTags[0].Name != "go" && loadedTags[1].Name != "go" {
		t.Fatalf("tags = %+v", loadedTags)
	}
}

func TestDumpFilters(t *testing.T) {
	openFixtureDB(t)
	ctx := context.Background()
	seedFixtures(t, ctx)
	data, err := Dump(ctx, DumpOptions{Filters: []string{"fixtures.fxAuthor"}})
	if err != nil {
		t.Fatal(err)
	}
	var records []Record
	if err := json.Unmarshal(data, &records); err != nil {
		t.Fatal(err)
	}
	if len(records) != 1 || records[0].Model != "fixtures.fxAuthor" {
		t.Fatalf("filtered records = %+v", records)
	}
	data, err = Dump(ctx, DumpOptions{Filters: []string{"fixtures"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &records); err != nil {
		t.Fatal(err)
	}
	if len(records) != 4 {
		t.Fatalf("app filter records = %d", len(records))
	}
}

func TestLoadRollsBackInvalidRelations(t *testing.T) {
	openFixtureDB(t)
	ctx := context.Background()
	fixture := `[{"model":"fixtures.fxPost","pk":1,"fields":{"Title":"orphan","Author":999,"Tags":[]}}]`
	if err := Load(ctx, []byte(fixture)); err == nil {
		t.Fatal("invalid relation loaded")
	}
	if count, err := orm.Objects[fxPost]().Count(ctx); err != nil || count != 0 {
		t.Fatalf("transaction did not roll back: %d, %v", count, err)
	}
}

func TestLoadUnknownModel(t *testing.T) {
	openFixtureDB(t)
	if err := Load(context.Background(), []byte(`[{"model":"nope.Missing","pk":1,"fields":{}}]`)); err == nil {
		t.Fatal("unknown model loaded")
	}
}
