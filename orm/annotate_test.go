package orm

import (
	"context"
	"path/filepath"
	"slices"
	"testing"

	"github.com/rroblf01/foundry/v3/db/sqlite"
)

type anLabel struct {
	Model
	Name string `foundry:"CharField,max_length=20"`
}

type anAuthor struct {
	Model
	Name  string   `foundry:"CharField,max_length=20"`
	Books []anBook `foundry:"-"`
}

type anBook struct {
	Model
	Title  string       `foundry:"CharField,max_length=20"`
	Pages  int          `foundry:"IntegerField"`
	Author FK[anAuthor] `foundry:"ForeignKey,on_delete=CASCADE,related_name=books"`
	Labels M2M[anLabel] `foundry:"ManyToMany,related_name=books"`
	Tagged []anLabel    `foundry:"-"`
}

func annotateDB(t *testing.T) context.Context {
	t.Helper()
	Register[anLabel]()
	Register[anAuthor]()
	Register[anBook]()
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "annotate.db"))
	if err != nil {
		t.Fatal(err)
	}
	restore := SetDatabase(connection)
	t.Cleanup(func() {
		_ = connection.Close()
		restore()
	})
	ctx := context.Background()
	for _, statement := range []string{
		`CREATE TABLE orm_an_label (id INTEGER PRIMARY KEY, name TEXT NOT NULL)`,
		`CREATE TABLE orm_an_author (id INTEGER PRIMARY KEY, name TEXT NOT NULL)`,
		`CREATE TABLE orm_an_book (id INTEGER PRIMARY KEY, title TEXT NOT NULL, pages INTEGER NOT NULL, author_id INTEGER NOT NULL)`,
		`CREATE TABLE orm_an_book_labels (an_book_id INTEGER NOT NULL, an_label_id INTEGER NOT NULL)`,
	} {
		if _, err := connection.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	authors := []*anAuthor{{Name: "ana"}, {Name: "bob"}, {Name: "eva"}}
	for _, author := range authors {
		must(Create(ctx, author))
	}
	label := &anLabel{Name: "go"}
	must(Create(ctx, label))
	for _, item := range []struct {
		title         string
		pages, author int
	}{{"one", 100, 0}, {"two", 300, 0}, {"three", 50, 1}} {
		book := &anBook{Title: item.title, Pages: item.pages}
		must(book.Author.Set(authors[item.author]))
		must(Create(ctx, book))
		if item.title != "three" {
			loaded, err := Objects[anBook]().Get(ctx, "ID", book.ID)
			must(err)
			must(loaded.Labels.Add(ctx, label))
		}
	}
	return ctx
}

func TestAliasAndAnnotated(t *testing.T) {
	ctx := annotateDB(t)
	authors := Objects[anAuthor]().
		Alias("count", AggregateOf("books", CountAgg(""))).
		Alias("pages", AggregateOf("books", Sum("Pages"))).
		Alias("long", AggregateOf("books", CountAgg("").Where(Q("Pages__gt", 200))))
	rows, err := authors.OrderBy("-count", "Name").Annotated(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, row := range rows {
		got = append(got, row.Object.Name)
	}
	if !slices.Equal(got, []string{"ana", "bob", "eva"}) {
		t.Fatalf("order = %v", got)
	}
	if rows[0].Int("count") != 2 || rows[0].Int("pages") != 400 || rows[0].Int("long") != 1 ||
		rows[2].Int("count") != 0 || rows[2].Values["pages"] != nil {
		t.Fatalf("values = %v %v", rows[0].Values, rows[2].Values)
	}
	for label, tc := range map[string]struct {
		qs   *QuerySet[anAuthor]
		want int64
	}{
		"gt":      {authors.Filter("count__gt", 1), 1},
		"zero":    {authors.Filter("count", 0), 1},
		"isnull":  {authors.Filter("pages__isnull", true), 1},
		"exclude": {authors.Exclude("count__gt", 1), 2},
		"mixed":   {authors.Filter("count__gte", 1, "Name", "bob"), 1},
		"in":      {authors.Filter("count__in", []int{1, 2}), 2},
	} {
		if n, err := tc.qs.Count(ctx); err != nil || n != tc.want {
			t.Errorf("%s: %d, %v; want %d", label, n, err, tc.want)
		}
	}
	books, err := Objects[anBook]().Alias("tags", AggregateOf("Labels", CountAgg(""))).Filter("tags__gt", 0).Annotated(ctx)
	if err != nil || len(books) != 2 || books[0].Int("tags") != 1 {
		t.Fatalf("many-to-many count = %v, %v", books, err)
	}
	labels, err := Objects[anLabel]().Alias("n", AggregateOf("books", Sum("Pages"))).Annotated(ctx)
	if err != nil || labels[0].Int("n") != 400 {
		t.Fatalf("reverse many-to-many sum = %v, %v", labels, err)
	}
	if _, err := Objects[anAuthor]().Alias("Name", AggregateOf("books", CountAgg(""))).All(ctx); err == nil {
		t.Error("an alias hiding a field was accepted")
	}
}

func TestPrefetchWithQueryset(t *testing.T) {
	ctx := annotateDB(t)
	authors, err := Objects[anAuthor]().OrderBy("Name").PrefetchWith(
		Prefetch("books", Objects[anBook]().OrderBy("-Pages").PrefetchWith(
			Prefetch[anLabel]("Labels", nil, "Tagged")), "Books"),
	).All(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(authors[0].Books) != 2 || authors[0].Books[0].Title != "two" || len(authors[1].Books) != 1 || len(authors[2].Books) != 0 {
		t.Fatalf("books = %+v", authors)
	}
	if len(authors[0].Books[0].Tagged) != 1 || len(authors[1].Books[0].Tagged) != 0 {
		t.Fatalf("nested = %+v", authors[0].Books[0].Tagged)
	}
	if _, err := Objects[anAuthor]().PrefetchWith(Prefetch[anBook]("books", nil, "Missing")).All(ctx); err == nil {
		t.Error("unknown to_attr accepted")
	}
}
