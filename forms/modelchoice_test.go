package forms

import (
	"context"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/db/sqlite"
	"github.com/rroblf01/foundry/orm"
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

func init() {
	_ = orm.TryRegister[choiceAuthor]()
	_ = orm.TryRegister[choiceTag]()
}

func setupChoices(t *testing.T) (context.Context, *orm.Ops, *orm.Ops, []*choiceTag) {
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
	return ctx, authorOps, tagOps, []*choiceTag{first, second}
}

func TestModelChoiceField(t *testing.T) {
	ctx, authorOps, _, _ := setupChoices(t)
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
	_, _, tagOps, tags := setupChoices(t)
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
