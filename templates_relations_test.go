package foundry_test

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3"
	"github.com/rroblf01/foundry/v3/db/sqlite"
	"github.com/rroblf01/foundry/v3/orm"
	"github.com/rroblf01/foundry/v3/templates"
)

type relAuthor struct {
	foundry.Model
	Name  string `foundry:"CharField,max_length=20"`
	Value string `foundry:"CharField,max_length=20"`
}

func (a relAuthor) String() string { return "author " + a.Name }

type relTag struct {
	foundry.Model
	Name string `foundry:"CharField,max_length=20"`
}

type relBook struct {
	foundry.Model
	Author foundry.FK[relAuthor] `foundry:"ForeignKey,null,on_delete=CASCADE"`
	Tags   foundry.M2M[relTag]   `foundry:"ManyToMany"`
}

func TestTemplatesFollowRelations(t *testing.T) {
	foundry.Register[relAuthor]()
	foundry.Register[relTag]()
	foundry.Register[relBook]()
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "rel.db"))
	if err != nil {
		t.Fatal(err)
	}
	restore := orm.SetDatabase(connection)
	t.Cleanup(func() {
		_ = connection.Close()
		restore()
	})
	ctx := context.Background()
	for _, statement := range []string{
		`CREATE TABLE v3_test_rel_author (id INTEGER PRIMARY KEY, name TEXT NOT NULL, value TEXT NOT NULL)`,
		`CREATE TABLE v3_test_rel_tag (id INTEGER PRIMARY KEY, name TEXT NOT NULL)`,
		`CREATE TABLE v3_test_rel_book (id INTEGER PRIMARY KEY, author_id INTEGER)`,
		`CREATE TABLE v3_test_rel_book_tags (rel_book_id INTEGER NOT NULL, rel_tag_id INTEGER NOT NULL)`,
	} {
		if _, err := connection.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	author := relAuthor{Name: "Ada", Value: "v"}
	tag := relTag{Name: "go"}
	book := relBook{}
	for _, err := range []error{orm.Create(ctx, &author), orm.Create(ctx, &tag), book.Author.Set(&author), orm.Create(ctx, &book), orm.Create(ctx, &relBook{})} {
		if err != nil {
			t.Fatal(err)
		}
	}
	books, err := orm.Objects[relBook]().OrderBy("ID").All(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := books[0].Tags.Add(ctx, &tag); err != nil {
		t.Fatal(err)
	}
	books[0].Tags.Values = nil
	const source = `{% for b in books %}[{{ b.Author.Name }}|{{ b.author.value }}|{{ b.Author }}|{{ b.Author.ID }}|{% for t in b.Tags.All %}{{ t.Name }}{% endfor %}|{{ b.Tags.Count }}|{% if b.Author %}set{% endif %}{{ b.Author.Get.Name }}]{% endfor %}`
	var out strings.Builder
	if err := templates.New().RenderString(&out, "relations", source, templates.D{"books": books}); err != nil {
		t.Fatal(err)
	}
	const want = "[Ada|v|author Ada|1|go|1|setAda][|||0||0|]"
	if out.String() != want {
		t.Fatalf("got  %s\nwant %s", out.String(), want)
	}
	// Filters and comparisons follow relations too.
	out.Reset()
	const filtered = `{% for b in books %}[{{ b.Author.Name|upper }}{% if b.Author.Name == "Ada" %} is Ada{% endif %}{% if b.Tags.Count > 0 %} tagged{% endif %}]{% endfor %}`
	if err := templates.New().RenderString(&out, "filtered", filtered, templates.D{"books": books}); err != nil {
		t.Fatal(err)
	}
	if got := out.String(); got != "[ADA is Ada tagged][]" {
		t.Fatalf("filtered = %q", got)
	}

	// Reverse relations, under Django's default name.
	author2 := relAuthor{Name: "Bob"}
	if err := orm.Create(ctx, &author2); err != nil {
		t.Fatal(err)
	}
	const reverse = `{% for a in authors %}[{{ a.relbook_set.count }}:{% for b in a.relbook_set.all %}{{ b.ID }}{% empty %}-{% endfor %}]{% endfor %}|{{ tag.relbook_set.count }}|{{ first.relbook_set.count }}|{{ first.relbook }}`
	out.Reset()
	data := templates.D{"authors": []relAuthor{author, author2}, "tag": &tag, "first": &author}
	if err := templates.New().RenderString(&out, "reverse", reverse, data); err != nil {
		t.Fatal(err)
	}
	if got := out.String(); got != "[1:1][0:-]|1|1|" {
		t.Fatalf("reverse = %q", got)
	}
}
