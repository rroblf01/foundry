package orm

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v3/db"
	"github.com/rroblf01/foundry/v3/errs"
)

type testTag struct {
	Model
	Name string `foundry:"CharField,max_length=50,unique"`
}

func (testTag) Meta() Meta { return Meta{TableName: "test_tags"} }

type testPost struct {
	Model
	Title    string         `foundry:"CharField,max_length=200"`
	Author   FK[testAuthor] `foundry:"ForeignKey,on_delete=CASCADE,related_name=posts"`
	Editor   FK[testAuthor] `foundry:"ForeignKey,on_delete=SET_NULL,null,related_name=edited"`
	Featured FK[testAuthor] `foundry:"OneToOne,on_delete=SET_NULL,null,related_name=featured"`
	Tags     M2M[testTag]   `foundry:"ManyToMany,related_name=posts"`
	Created  time.Time      `foundry:"DateTimeField,auto_now_add"`
}

func (testPost) Meta() Meta {
	return Meta{TableName: "test_posts", Ordering: []string{"id"}}
}

func init() {
	Register[testTag]()
	Register[testPost]()
}

func TestRelationMetadata(t *testing.T) {
	meta, ok := lookupMeta(reflect.TypeOf(testPost{}))
	if !ok {
		t.Fatal("testPost is not registered")
	}
	author := meta.FieldFor("Author")
	if author == nil || author.Relation != ForeignKey || author.Column != "author_id" {
		t.Fatalf("Author = %+v", author)
	}
	if author.Target != reflect.TypeOf(testAuthor{}) {
		t.Errorf("Author target = %v", author.Target)
	}
	if author.OnDelete != "CASCADE" || author.RelatedName != "posts" {
		t.Errorf("Author metadata = %+v", author)
	}
	editor := meta.FieldFor("Editor")
	if editor == nil || !editor.Null || editor.OnDelete != "SET_NULL" {
		t.Errorf("Editor = %+v", editor)
	}
	featured := meta.FieldFor("Featured")
	if featured == nil || featured.Relation != OneToOne || !featured.Unique {
		t.Errorf("Featured = %+v", featured)
	}
	tags := meta.FieldFor("Tags")
	if tags == nil || tags.Relation != ManyToMany {
		t.Fatalf("Tags = %+v", tags)
	}
	if tags.Through != "test_posts_tags" {
		t.Errorf("through = %q", tags.Through)
	}
	if tags.OwnerColumn != "test_post_id" || tags.TargetColumn != "test_tag_id" {
		t.Errorf("columns = %q, %q", tags.OwnerColumn, tags.TargetColumn)
	}
	if len(meta.M2M) != 1 || meta.M2M[0] != tags {
		t.Errorf("M2M list = %v", meta.M2M)
	}
	for _, field := range meta.Fields {
		if field.Relation == ManyToMany {
			t.Error("many-to-many leaked into the column list")
		}
	}
}

func TestRelationDefinitionErrors(t *testing.T) {
	type missingOnDelete struct {
		Model
		Author FK[testAuthor] `foundry:"ForeignKey"`
	}
	type badOnDelete struct {
		Model
		Author FK[testAuthor] `foundry:"ForeignKey,on_delete=EXPLODE"`
	}
	type badFKType struct {
		Model
		Author int64 `foundry:"ForeignKey,on_delete=CASCADE"`
	}
	type badM2MType struct {
		Model
		Tags []testTag `foundry:"ManyToMany"`
	}
	cases := []any{
		missingOnDelete{},
		badOnDelete{},
		badFKType{},
		badM2MType{},
	}
	for _, model := range cases {
		if _, err := buildMeta(reflect.TypeOf(model)); err == nil {
			t.Errorf("%T: buildMeta succeeded, want error", model)
		}
	}
}

func TestForeignKeyLookupSQL(t *testing.T) {
	meta, _ := lookupMeta(reflect.TypeOf(testPost{}))

	expr, err := meta.buildCondition("Author", 5)
	if err != nil {
		t.Fatal(err)
	}
	sql, args := compileWhere(t, meta, expr)
	if !strings.Contains(sql, `("author_id" = $1)`) || len(args) != 1 || args[0] != int64(5) {
		t.Fatalf("sql = %q args = %v", sql, args)
	}

	author := testAuthor{Name: "alice"}
	author.ID = 7
	expr, err = meta.buildCondition("Author", &author)
	if err != nil {
		t.Fatal(err)
	}
	sql, args = compileWhere(t, meta, expr)
	if !strings.Contains(sql, `("author_id" = $1)`) || args[0] != int64(7) {
		t.Fatalf("sql = %q args = %v", sql, args)
	}

	expr, err = meta.buildCondition("Author__Name", "alice")
	if err != nil {
		t.Fatal(err)
	}
	sql, _ = compileWhere(t, meta, expr)
	want := `"author_id" IN (SELECT "test_authors"."id" FROM "test_authors" WHERE ("test_authors"."name" = $1))`
	if !strings.Contains(sql, want) {
		t.Fatalf("sql = %q, want it to contain %q", sql, want)
	}

	expr, err = meta.buildCondition("Author__Name__icontains", "ali")
	if err != nil {
		t.Fatal(err)
	}
	sql, _ = compileWhere(t, meta, expr)
	if !strings.Contains(sql, `"test_authors"."name" ILIKE $1 ESCAPE '\'`) {
		t.Errorf("sql = %q", sql)
	}

	expr, err = meta.buildCondition("Author__isnull", true)
	if err != nil {
		t.Fatal(err)
	}
	sql, _ = compileWhere(t, meta, expr)
	if !strings.Contains(sql, `("author_id" IS NULL)`) {
		t.Errorf("sql = %q", sql)
	}

	expr, err = meta.buildCondition("Tags__Name", "go")
	if err != nil {
		t.Fatal(err)
	}
	sql, _ = compileWhere(t, meta, expr)
	for _, want := range []string{
		`"id" IN (SELECT "j"."test_post_id" FROM "test_posts_tags" AS "j"`,
		`INNER JOIN "test_tags" ON ("j"."test_tag_id" = "test_tags"."id")`,
		`("test_tags"."name" = $1)`,
	} {
		if !strings.Contains(sql, want) {
			t.Errorf("sql missing %q:\n%s", want, sql)
		}
	}
}

func TestSelectRelatedJoinAndScan(t *testing.T) {
	now := time.Now()
	fake := &fakeDB{rows: &fakeRows{
		columns: []string{
			"id", "title", "author_id", "editor_id", "featured_id", "created",
			"id", "name", "age", "active", "bio", "created", "updated",
		},
		data: [][]any{{
			int64(10), "post", int64(1), nil, nil, now,
			int64(1), "alice", int64(30), true, "", now, now,
		}},
	}}
	useFake(t, fake)

	posts, err := Objects[testPost]().SelectRelated("Author").All(context.Background())
	if err != nil {
		t.Fatalf("All: %v", err)
	}
	if len(posts) != 1 {
		t.Fatalf("posts = %d", len(posts))
	}
	post := posts[0]
	if post.Author.ID != 1 || post.Author.Value == nil || post.Author.Value.Name != "alice" {
		t.Fatalf("author = %+v", post.Author)
	}
	if post.Editor.Value != nil {
		t.Errorf("editor should stay nil: %+v", post.Editor)
	}
	sql := fake.queries[0]
	if !strings.Contains(sql, `LEFT JOIN "test_authors" AS "r0" ON ("r0"."id" = "test_posts"."author_id")`) {
		t.Errorf("sql = %q", sql)
	}
}

func TestForeignKeyGet(t *testing.T) {
	fake := &fakeDB{rows: authorRows()}
	useFake(t, fake)

	post := testPost{}
	post.Author.ID = 1
	author, err := post.Author.Get(context.Background())
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if author.Name != "alice" || post.Author.Value != author {
		t.Fatalf("author = %+v", author)
	}
	if !strings.Contains(fake.queries[0], `WHERE ("id" = $1)`) {
		t.Errorf("sql = %q", fake.queries[0])
	}
}

func TestForeignKeySet(t *testing.T) {
	author := testAuthor{Name: "bob"}
	author.ID = 11
	var fk FK[testAuthor]
	if err := fk.Set(&author); err != nil {
		t.Fatal(err)
	}
	if fk.ID != 11 || fk.Value != &author {
		t.Fatalf("fk = %+v", fk)
	}
	if err := fk.Set(nil); err != nil || fk.ID != 0 || fk.Value != nil {
		t.Fatalf("clearing fk = %+v, %v", fk, err)
	}
}

func hydrate(t *testing.T, model any, id int64) {
	t.Helper()
	value := reflect.ValueOf(model).Elem()
	meta, err := metaForType(value.Type())
	if err != nil {
		t.Fatal(err)
	}
	value.FieldByIndex(meta.PK[0].Index).SetInt(id)
	meta.attach(value)
}

func TestManyToManyAddAllClear(t *testing.T) {
	post := &testPost{Title: "post"}
	hydrate(t, post, 10)

	addFake := &fakeDB{result: db.Result{RowsAffected: 1}}
	useFake(t, addFake)
	tag := &testTag{Name: "go"}
	tag.ID = 3
	if err := post.Tags.Add(context.Background(), tag); err != nil {
		t.Fatalf("Add: %v", err)
	}
	if !strings.HasPrefix(addFake.execs[0], `INSERT INTO "test_posts_tags" ("test_post_id", "test_tag_id")`) {
		t.Errorf("sql = %q", addFake.execs[0])
	}
	if args := addFake.execArgs[0]; len(args) != 2 || args[0] != int64(10) || args[1] != int64(3) {
		t.Errorf("args = %v", args)
	}

	listFake := &fakeDB{rows: &fakeRows{
		columns: []string{"id", "name"},
		data:    [][]any{{int64(3), "go"}},
	}}
	useFake(t, listFake)
	tags, err := post.Tags.All(context.Background())
	if err != nil {
		t.Fatalf("All: %v", err)
	}
	if len(tags) != 1 || tags[0].Name != "go" {
		t.Fatalf("tags = %+v", tags)
	}
	if !strings.Contains(listFake.queries[0], `FROM "test_posts_tags" AS "j"`) ||
		!strings.Contains(listFake.queries[0], `INNER JOIN "test_tags" AS "t"`) {
		t.Errorf("sql = %q", listFake.queries[0])
	}
	// Second call uses the cache.
	if _, err := post.Tags.All(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(listFake.queries) != 1 {
		t.Errorf("cached All issued %d queries", len(listFake.queries))
	}

	clearFake := &fakeDB{result: db.Result{RowsAffected: 1}}
	useFake(t, clearFake)
	if err := post.Tags.Clear(context.Background()); err != nil {
		t.Fatalf("Clear: %v", err)
	}
	if !strings.HasPrefix(clearFake.execs[0], `DELETE FROM "test_posts_tags"`) {
		t.Errorf("sql = %q", clearFake.execs[0])
	}
}

func TestPrefetchRelated(t *testing.T) {
	posts := []testPost{{Title: "a"}, {Title: "b"}}
	for i := range posts {
		posts[i].ID = int64(i + 1)
		posts[i].Author.ID = 1
		hydrate(t, &posts[i], int64(i+1))
	}
	fake := &fakeDB{rows: authorRows()}
	useFake(t, fake)

	qs := Objects[testPost]().PrefetchRelated("Author")
	if err := qs.prefetch(context.Background(), posts); err != nil {
		t.Fatalf("prefetch: %v", err)
	}
	if posts[0].Author.Value == nil || posts[0].Author.Value.Name != "alice" {
		t.Fatalf("author = %+v", posts[0].Author)
	}
	if !strings.Contains(fake.queries[0], `"id" IN ($1)`) {
		t.Errorf("sql = %q", fake.queries[0])
	}
}

func TestAnnotateGroupBy(t *testing.T) {
	fake := &fakeDB{rows: &fakeRows{
		columns: []string{"author_id", "posts"},
		data:    [][]any{{int64(1), int64(2)}, {int64(2), int64(1)}},
	}}
	useFake(t, fake)

	rows, err := Objects[testPost]().GroupBy("Author").Annotate(context.Background(),
		CountAgg("ID").As("posts"))
	if err != nil {
		t.Fatalf("Annotate: %v", err)
	}
	if len(rows) != 2 || rows[0]["posts"] != int64(2) {
		t.Fatalf("rows = %v", rows)
	}
	sql := fake.queries[0]
	if !strings.Contains(sql, `GROUP BY "test_posts"."author_id"`) {
		t.Errorf("sql = %q", sql)
	}
	if !strings.Contains(sql, `COUNT("test_posts"."id") AS "posts"`) {
		t.Errorf("sql = %q", sql)
	}
}

func TestRelationFilterErrors(t *testing.T) {
	meta, _ := lookupMeta(reflect.TypeOf(testPost{}))
	if _, err := meta.buildCondition("Author__Bogus", 1); err == nil {
		t.Error("unknown nested field was accepted")
	}
	if _, err := meta.buildCondition("Author", "not an id"); !errors.Is(err, errs.ErrImproperlyConfigured) {
		t.Errorf("error = %v", err)
	}
	if _, err := meta.buildCondition("Tags__isnull", true); err == nil {
		t.Error("isnull on many-to-many was accepted")
	}
}
