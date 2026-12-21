package forms

import (
	"context"
	"fmt"
	"net/url"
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

type choiceAuthor struct {
	orm.Model
	Name string `foundry:"CharField,max_length=100"`
}

func (choiceAuthor) Meta() orm.Meta { return orm.Meta{TableName: "choice_authors"} }

type choiceTag struct {
	orm.Model
	Name string `foundry:"CharField,max_length=100"`
}

func (choiceTag) Meta() orm.Meta { return orm.Meta{TableName: "choice_tags"} }

type choicePost struct {
	orm.Model
	Title  string               `foundry:"CharField,max_length=100"`
	Author orm.FK[choiceAuthor] `foundry:"ForeignKey,on_delete=CASCADE"`
	Tags   orm.M2M[choiceTag]   `foundry:"ManyToMany"`
}

func (choicePost) Meta() orm.Meta { return orm.Meta{TableName: "choice_posts"} }

func init() {
	_ = orm.TryRegister[choiceAuthor]()
	_ = orm.TryRegister[choiceTag]()
	_ = orm.TryRegister[choicePost]()
}

func setupChoices(t *testing.T) (context.Context, *orm.Ops, *orm.Ops, *choiceAuthor, []*choiceTag) {
	t.Helper()
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "choices.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { connection.Close() })
	restore := orm.SetDatabase(connection)
	t.Cleanup(restore)
	ctx := context.Background()
	if _, err := connection.Exec(ctx, `CREATE TABLE choice_authors (id INTEGER PRIMARY KEY, name TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	if _, err := connection.Exec(ctx, `CREATE TABLE choice_tags (id INTEGER PRIMARY KEY, name TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	postSchema, err := orm.SchemaFor[choicePost]()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := connection.Exec(ctx, `CREATE TABLE choice_posts (id INTEGER PRIMARY KEY, title TEXT NOT NULL, author_id INTEGER NOT NULL REFERENCES choice_authors (id) ON DELETE CASCADE)`); err != nil {
		t.Fatal(err)
	}
	m2m := postSchema.ManyToMany[0]
	if _, err := connection.Exec(ctx, `CREATE TABLE `+m2m.Through+` (`+m2m.OwnerColumn+` INTEGER NOT NULL, `+m2m.TargetColumn+` INTEGER NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	alice := &choiceAuthor{Name: "Alice"}
	if err := orm.Create(ctx, alice); err != nil {
		t.Fatal(err)
	}
	first := &choiceTag{Name: "go"}
	second := &choiceTag{Name: "django"}
	if err := orm.Create(ctx, first); err != nil {
		t.Fatal(err)
	}
	if err := orm.Create(ctx, second); err != nil {
		t.Fatal(err)
	}
	authorOps, err := orm.OpsFor[choiceAuthor]()
	if err != nil {
		t.Fatal(err)
	}
	tagOps, err := orm.OpsFor[choiceTag]()
	if err != nil {
		t.Fatal(err)
	}
	return ctx, authorOps, tagOps, alice, []*choiceTag{first, second}
}

func TestModelChoiceField(t *testing.T) {
	ctx, authorOps, _, _, _ := setupChoices(t)
	field := ModelChoiceField("Author", authorOps, Required(), ChoiceLabel(func(value any) string {
		return value.(*choiceAuthor).Name
	}))
	form := New(field)
	form.Bind(url.Values{"Author": {"1"}})
	if !form.IsValid() {
		t.Fatalf("errors = %v", form.Errors())
	}
	selected, ok := form.CleanedData()["Author"].(*choiceAuthor)
	if !ok || selected.ID != 1 || selected.Name != "Alice" {
		t.Fatalf("selected = %#v", form.CleanedData()["Author"])
	}
	html := form.AsDiv()
	if !strings.Contains(html, `<option value="1" selected>Alice</option>`) {
		t.Fatalf("rendered = %s", html)
	}

	invalid := New(ModelChoiceField("Author", authorOps, Required()))
	invalid.Bind(url.Values{"Author": {"999"}})
	if invalid.IsValid() || !strings.Contains(strings.Join(invalid.Errors()["Author"], " "), "valid choice") {
		t.Fatalf("invalid choice = %v", invalid.Errors())
	}

	missing := New(ModelChoiceField("Author", authorOps, Required()))
	missing.Bind(url.Values{})
	if missing.IsValid() {
		t.Fatal("missing choice accepted")
	}
	_ = ctx
}

func TestModelMultipleChoiceField(t *testing.T) {
	_, _, tagOps, _, tags := setupChoices(t)
	field := ModelMultipleChoiceField("Tags", tagOps, ChoiceLabel(func(value any) string {
		return value.(*choiceTag).Name
	}))
	form := New(field)
	form.Bind(url.Values{"Tags": {"1", "2"}})
	if !form.IsValid() {
		t.Fatalf("errors = %v", form.Errors())
	}
	selected, ok := form.CleanedData()["Tags"].([]any)
	if !ok || len(selected) != 2 {
		t.Fatalf("selected = %#v", form.CleanedData()["Tags"])
	}
	if selected[0].(*choiceTag).ID != tags[0].ID || selected[1].(*choiceTag).ID != tags[1].ID {
		t.Fatalf("selected IDs = %#v", selected)
	}
	html := form.AsDiv()
	if !strings.Contains(html, `multiple`) || !strings.Contains(html, `value="1" selected`) || !strings.Contains(html, `value="2" selected`) {
		t.Fatalf("rendered = %s", html)
	}
	if !strings.Contains(html, "go") || !strings.Contains(html, "django") {
		t.Fatalf("labels = %s", html)
	}

	invalid := New(ModelMultipleChoiceField("Tags", tagOps))
	invalid.Bind(url.Values{"Tags": {"1", "nope"}})
	if invalid.IsValid() {
		t.Fatal("invalid multiple choice accepted")
	}
}

func TestModelFormRelationsAndM2M(t *testing.T) {
	ctx, _, _, author, tags := setupChoices(t)
	form, err := NewModelForm[choicePost]()
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, len(form.Fields()))
	for i, field := range form.Fields() {
		names[i] = field.Name
	}
	for _, want := range []string{"Title", "Author", "Tags"} {
		found := false
		for _, name := range names {
			if name == want {
				found = true
			}
		}
		if !found {
			t.Fatalf("fields = %v, missing %s", names, want)
		}
	}
	form.Bind(url.Values{
		"Title":  {"Hello"},
		"Author": {fmt.Sprint(author.ID)},
		"Tags":   {fmt.Sprint(tags[0].ID), fmt.Sprint(tags[1].ID)},
	})
	if !form.IsValid() {
		t.Fatalf("errors = %v", form.Errors())
	}
	post := &choicePost{}
	if err := form.Save(ctx, post); err != nil {
		t.Fatalf("save: %v", err)
	}
	if post.Author.ID != author.ID {
		t.Fatalf("author = %d, want %d", post.Author.ID, author.ID)
	}
	loadedTags, err := post.Tags.All(ctx)
	if err != nil || len(loadedTags) != 2 {
		t.Fatalf("tags = %+v, %v", loadedTags, err)
	}
	html := form.AsDiv()
	if !strings.Contains(html, `name="Author"`) || !strings.Contains(html, `name="Tags"`) ||
		!strings.Contains(html, `selected`) {
		t.Fatalf("rendered relation fields = %s", html)
	}

	edit, err := NewModelForm[choicePost]()
	if err != nil {
		t.Fatal(err)
	}
	if err := edit.SetInitialModel(ctx, post); err != nil {
		t.Fatal(err)
	}
	initialTags := edit.Values("Tags")
	if len(initialTags) != 2 || initialTags[0] != fmt.Sprint(tags[0].ID) {
		t.Fatalf("initial tags = %v", initialTags)
	}
	editHTML := edit.AsDiv()
	if !strings.Contains(editHTML, `value="`+fmt.Sprint(tags[0].ID)+`" selected`) {
		t.Fatalf("initial M2M not selected: %s", editHTML)
	}
	edit.Bind(url.Values{
		"Title":  {"Updated"},
		"Author": {fmt.Sprint(author.ID)},
		"Tags":   initialTags,
	})
	if !edit.IsValid() {
		t.Fatalf("edit errors = %v", edit.Errors())
	}
	if err := edit.Save(ctx, post); err != nil {
		t.Fatalf("edit save: %v", err)
	}
	preserved, err := post.Tags.All(ctx)
	if err != nil || len(preserved) != 2 {
		t.Fatalf("tags after edit = %+v, %v", preserved, err)
	}
}

func TestModelFormRelationsAndM2MPostgres(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		testenv.Skip(t, "TEST_DATABASE_URL", "set TEST_DATABASE_URL to run PostgreSQL form tests")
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
	for _, table := range []string{"choice_posts_tags", "choice_posts", "choice_tags", "choice_authors"} {
		if _, err := pool.Exec(ctx, "DROP TABLE IF EXISTS "+table); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		for _, table := range []string{"choice_posts_tags", "choice_posts", "choice_tags", "choice_authors"} {
			_, _ = pool.Exec(context.Background(), "DROP TABLE IF EXISTS "+table)
		}
	})
	statements := []string{
		`CREATE TABLE choice_authors (id BIGSERIAL PRIMARY KEY, name TEXT NOT NULL)`,
		`CREATE TABLE choice_tags (id BIGSERIAL PRIMARY KEY, name TEXT NOT NULL)`,
		`CREATE TABLE choice_posts (id BIGSERIAL PRIMARY KEY, title TEXT NOT NULL, author_id BIGINT NOT NULL REFERENCES choice_authors (id) ON DELETE CASCADE)`,
		`CREATE TABLE choice_posts_tags (choice_post_id BIGINT NOT NULL, choice_tag_id BIGINT NOT NULL)`,
	}
	for _, statement := range statements {
		if _, err := pool.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	author := &choiceAuthor{Name: "Alice"}
	if err := orm.Create(ctx, author); err != nil {
		t.Fatal(err)
	}
	tag := &choiceTag{Name: "go"}
	if err := orm.Create(ctx, tag); err != nil {
		t.Fatal(err)
	}
	form, err := NewModelForm[choicePost]()
	if err != nil {
		t.Fatal(err)
	}
	form.Bind(url.Values{
		"Title":  {"Postgres post"},
		"Author": {fmt.Sprint(author.ID)},
		"Tags":   {fmt.Sprint(tag.ID)},
	})
	if !form.IsValid() {
		t.Fatalf("errors = %v", form.Errors())
	}
	post := &choicePost{}
	if err := form.Save(ctx, post); err != nil {
		t.Fatalf("save: %v", err)
	}
	if post.Author.ID != author.ID {
		t.Fatalf("author = %d, want %d", post.Author.ID, author.ID)
	}
	loaded, err := post.Tags.All(ctx)
	if err != nil || len(loaded) != 1 || loaded[0].ID != tag.ID {
		t.Fatalf("tags = %+v, %v", loaded, err)
	}
	edit, err := NewModelForm[choicePost]()
	if err != nil {
		t.Fatal(err)
	}
	if err := edit.SetInitialModel(ctx, post); err != nil {
		t.Fatal(err)
	}
	if values := edit.Values("Tags"); len(values) != 1 || values[0] != fmt.Sprint(tag.ID) {
		t.Fatalf("postgres initial tags = %v", values)
	}
}

func TestModelFormRelationLabelsUseReadableNames(t *testing.T) {
	_, _, _, alice, tags := setupChoices(t)
	form, err := NewModelForm[choicePost]()
	if err != nil {
		t.Fatal(err)
	}
	html := form.AsDiv()
	for _, want := range []string{
		fmt.Sprintf(`<option value="%d">%s</option>`, alice.ID, alice.Name),
		fmt.Sprintf(`<option value="%d">%s</option>`, tags[0].ID, tags[0].Name),
		fmt.Sprintf(`<option value="%d">%s</option>`, tags[1].ID, tags[1].Name),
	} {
		if !strings.Contains(html, want) {
			t.Fatalf("form missing %s:\n%s", want, html)
		}
	}
	if strings.Contains(html, "0x") {
		t.Fatalf("raw struct label leaked into form: %s", html)
	}
}
