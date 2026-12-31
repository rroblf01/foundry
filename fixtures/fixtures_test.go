package fixtures

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v3/db/postgres"
	"github.com/rroblf01/foundry/v3/db/sqlite"
	"github.com/rroblf01/foundry/v3/internal/testenv"
	"github.com/rroblf01/foundry/v3/orm"
)

type fxAuthor struct {
	orm.Model
	Name string `foundry:"CharField,max_length=100"`
}

func (fxAuthor) Meta() orm.Meta {
	return orm.Meta{TableName: "fx_authors", NaturalKey: []string{"Name"}}
}

type fxTag struct {
	orm.Model
	Name string `foundry:"CharField,max_length=100"`
}

func (fxTag) Meta() orm.Meta {
	return orm.Meta{TableName: "fx_tags", NaturalKey: []string{"Name"}}
}

type fxPost struct {
	orm.Model
	Title    string           `foundry:"CharField,max_length=100"`
	Author   orm.FK[fxAuthor] `foundry:"ForeignKey,on_delete=CASCADE"`
	Tags     orm.M2M[fxTag]   `foundry:"ManyToMany"`
	Created  time.Time        `foundry:"DateTimeField"`
	Optional *time.Time       `foundry:"DateTimeField,null"`
}

func (fxPost) Meta() orm.Meta {
	return orm.Meta{TableName: "fx_posts", NaturalKey: []string{"Title"}}
}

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
		`CREATE TABLE fx_posts (id INTEGER PRIMARY KEY, title TEXT NOT NULL, author_id INTEGER NOT NULL REFERENCES fx_authors (id) ON DELETE CASCADE, created TEXT NOT NULL, optional TEXT NULL)`,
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
	created := time.Date(2026, 12, 21, 10, 30, 0, 0, time.UTC)
	optional := created.Add(2 * time.Hour)
	post := &fxPost{Title: "Hello", Created: created, Optional: &optional}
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
	if err != nil || loadedPost.Title != "Hello" || loadedPost.Author.ID != author.ID ||
		!loadedPost.Created.Equal(post.Created) || loadedPost.Optional == nil || post.Optional == nil || !loadedPost.Optional.Equal(*post.Optional) {
		t.Fatalf("post = %+v, %v", loadedPost, err)
	}
	loadedTags, err := loadedPost.Tags.All(ctx)
	if err != nil || len(loadedTags) != len(tags) {
		t.Fatalf("tags = %v, %v", loadedTags, err)
	}
	if loadedTags[0].Name != "go" && loadedTags[1].Name != "go" {
		t.Fatalf("tags = %+v", loadedTags)
	}
	if err := Load(ctx, data); err != nil {
		t.Fatalf("second load: %v", err)
	}
	if count, err := orm.Objects[fxAuthor]().Count(ctx); err != nil || count != 1 {
		t.Fatalf("authors after reload = %d, %v", count, err)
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

func TestNaturalKeys(t *testing.T) {
	openFixtureDB(t)
	ctx := context.Background()
	author, post, tags := seedFixtures(t, ctx)
	data, err := Dump(ctx, DumpOptions{Indent: 2, NaturalForeign: true, NaturalPrimary: true})
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	for _, want := range []string{`"pk": null`, `"Author": [`, `"Tags": [`, `"go"`, `"django"`} {
		if !strings.Contains(text, want) {
			t.Errorf("natural fixture missing %q: %s", want, text)
		}
	}
	var records []Record
	if err := json.Unmarshal(data, &records); err != nil {
		t.Fatal(err)
	}
	if len(records) != 4 {
		t.Fatalf("records = %d", len(records))
	}

	openFixtureDB(t)
	if err := Load(ctx, data); err != nil {
		t.Fatal(err)
	}
	loadedAuthor, err := orm.Objects[fxAuthor]().Filter("Name", author.Name).First(ctx)
	if err != nil || loadedAuthor.ID == 0 {
		t.Fatalf("author = %+v, %v", loadedAuthor, err)
	}
	loadedPost, err := orm.Objects[fxPost]().Filter("Title", post.Title).First(ctx)
	if err != nil || loadedPost.Author.ID != loadedAuthor.ID {
		t.Fatalf("post = %+v, %v", loadedPost, err)
	}
	loadedTags, err := loadedPost.Tags.All(ctx)
	if err != nil || len(loadedTags) != len(tags) {
		t.Fatalf("tags = %+v, %v", loadedTags, err)
	}
	// Loading again updates the natural-primary objects instead of failing.
	if err := Load(ctx, data); err != nil {
		t.Fatalf("second natural load: %v", err)
	}
	if count, err := orm.Objects[fxAuthor]().Count(ctx); err != nil || count != 1 {
		t.Fatalf("authors after reload = %d, %v", count, err)
	}
}

func TestLoadResetsPostgresSequences(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		testenv.Skip(t, "TEST_DATABASE_URL", "set TEST_DATABASE_URL to run PostgreSQL fixture tests")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	pool, err := postgres.OpenDSN(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pool.Close() })
	restore := orm.SetDatabase(pool)
	t.Cleanup(restore)
	if _, err := pool.Exec(ctx, `DROP TABLE IF EXISTS fx_authors`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DROP TABLE IF EXISTS fx_authors`)
	})
	if _, err := pool.Exec(ctx, `CREATE TABLE fx_authors (id BIGSERIAL PRIMARY KEY, name TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	fixture := `[{"model":"fixtures.fxAuthor","pk":10,"fields":{"Name":"Loaded"}}]`
	if err := Load(ctx, []byte(fixture)); err != nil {
		t.Fatalf("load: %v", err)
	}
	next := &fxAuthor{Name: "Next"}
	if err := orm.Create(ctx, next); err != nil {
		t.Fatalf("create after load: %v", err)
	}
	if next.ID <= 10 {
		t.Fatalf("sequence was not reset: next ID = %d", next.ID)
	}
}

func TestDumpAndLoadXMLAndYAML(t *testing.T) {
	ctx := context.Background()
	for _, format := range []string{"xml", "yaml"} {
		t.Run(format, func(t *testing.T) {
			openFixtureDB(t)
			author, post, tags := seedFixtures(t, ctx)
			data, err := Dump(ctx, DumpOptions{Format: format, Indent: 2})
			if err != nil {
				t.Fatal(err)
			}
			if format == "xml" && (!strings.Contains(string(data), "<django-objects") || !strings.Contains(string(data), `model="fixtures.fxPost"`)) {
				t.Fatalf("unexpected XML:\n%s", data)
			}
			if format == "yaml" && (!strings.Contains(string(data), "model: fixtures.fxPost") || !strings.Contains(string(data), "fields:")) {
				t.Fatalf("unexpected YAML:\n%s", data)
			}
			if detected := DetectFormat(data); detected != format {
				t.Fatalf("DetectFormat = %q, want %q", detected, format)
			}
			if count, err := RecordCount(data, format); err != nil || count != 4 {
				t.Fatalf("RecordCount = %d, %v", count, err)
			}
			openFixtureDB(t)
			if err := Load(ctx, data); err != nil {
				t.Fatal(err)
			}
			loadedAuthor, err := orm.Objects[fxAuthor]().Get(ctx, "ID", author.ID)
			if err != nil || loadedAuthor.Name != "Alice" {
				t.Fatalf("author = %+v, %v", loadedAuthor, err)
			}
			loadedPost, err := orm.Objects[fxPost]().Get(ctx, "ID", post.ID)
			if err != nil || loadedPost.Title != "Hello" || loadedPost.Author.ID != author.ID ||
				!loadedPost.Created.Equal(post.Created) || loadedPost.Optional == nil || post.Optional == nil || !loadedPost.Optional.Equal(*post.Optional) {
				t.Fatalf("post %s = %+v, %v", format, loadedPost, err)
			}
			loadedTags, err := loadedPost.Tags.All(ctx)
			if err != nil || len(loadedTags) != len(tags) {
				t.Fatalf("tags = %v, %v", loadedTags, err)
			}
		})
	}
}

func TestUnsupportedFixtureFormat(t *testing.T) {
	if _, err := Dump(context.Background(), DumpOptions{Format: "toml"}); err == nil {
		t.Fatal("expected unsupported format error")
	}
}

func TestGoFieldNames(t *testing.T) {
	ops := &orm.Ops{
		Schema:   orm.SchemaModel{Fields: []orm.SchemaField{{Name: "PubDate", Column: "pub_date"}, {Name: "Author", Column: "author_id"}}},
		NewModel: func() any { return &struct{ PubDate string }{} },
	}
	for _, key := range []string{"PubDate", "pub_date", "pubdate"} {
		got, err := goFieldNames(ops, map[string]json.RawMessage{key: nil})
		if _, ok := got["PubDate"]; err != nil || !ok {
			t.Errorf("%s = %v, %v", key, got, err)
		}
	}
	if got, err := goFieldNames(ops, map[string]json.RawMessage{"author_id": nil}); err != nil || len(got) != 1 {
		t.Errorf("column = %v, %v", got, err)
	}
	if _, err := goFieldNames(ops, map[string]json.RawMessage{"titel": nil}); err == nil {
		t.Error("an unknown field was accepted")
	}
}
