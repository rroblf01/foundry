package orm

import (
	"context"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v3/db/sqlite"
)

type rlLabel struct {
	Model
	Name string `foundry:"CharField,max_length=20"`
}

type rlWriter struct {
	Model
	Name string `foundry:"CharField,max_length=20"`
}

type rlStory struct {
	Model
	Title     string       `foundry:"CharField,max_length=20"`
	Writer    FK[rlWriter] `foundry:"ForeignKey,on_delete=CASCADE,related_name=stories"`
	Published time.Time    `foundry:"DateTimeField"`
	Labels    M2M[rlLabel] `foundry:"ManyToMany,related_name=stories"`
}

func relatedDB(t *testing.T) context.Context {
	t.Helper()
	Register[rlLabel]()
	Register[rlWriter]()
	Register[rlStory]()
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "related.db"))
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
		`CREATE TABLE orm_rl_label (id INTEGER PRIMARY KEY, name TEXT NOT NULL)`,
		`CREATE TABLE orm_rl_writer (id INTEGER PRIMARY KEY, name TEXT NOT NULL)`,
		`CREATE TABLE orm_rl_story (id INTEGER PRIMARY KEY, title TEXT NOT NULL, writer_id INTEGER NOT NULL, published TEXT NOT NULL)`,
		`CREATE TABLE orm_rl_story_labels (rl_story_id INTEGER NOT NULL, rl_label_id INTEGER NOT NULL)`,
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
	writers := []*rlWriter{{Name: "ana"}, {Name: "bob"}, {Name: "eva"}}
	for _, writer := range writers {
		must(Create(ctx, writer))
	}
	label := &rlLabel{Name: "go"}
	must(Create(ctx, label))
	for i, item := range []struct {
		title  string
		writer int
		year   int
	}{{"first", 0, 2023}, {"second", 0, 2025}, {"third", 1, 2025}} {
		record := &rlStory{Title: item.title, Published: time.Date(item.year, time.Month(i+1), 10, 12, 0, 0, 0, time.UTC)}
		must(record.Writer.Set(writers[item.writer]))
		must(Create(ctx, record))
		if i == 0 {
			loaded, err := Objects[rlStory]().Get(ctx, "Title", item.title)
			must(err)
			must(loaded.Labels.Add(ctx, label))
		}
	}
	return ctx
}

func writerNames(t *testing.T, ctx context.Context, qs *QuerySet[rlWriter]) []string {
	t.Helper()
	items, err := qs.OrderBy("Name").All(ctx)
	if err != nil {
		t.Fatal(err)
	}
	out := []string{}
	for _, item := range items {
		out = append(out, item.Name)
	}
	return out
}

func TestRelatedAndTransformLookups(t *testing.T) {
	ctx := relatedDB(t)
	writers := Objects[rlWriter]()
	stories := Objects[rlStory]()
	cutoff := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	for label, tc := range map[string]struct {
		qs   *QuerySet[rlWriter]
		want []string
	}{
		"reverse fk":         {writers.Filter("stories__Title", "third"), []string{"bob"}},
		"reverse operator":   {writers.Filter("stories__Title__startswith", "s"), []string{"ana"}},
		"reverse exclude":    {writers.Exclude("stories__Title", "third"), []string{"ana", "eva"}},
		"reverse isnull":     {writers.Filter("stories__isnull", true), []string{"eva"}},
		"reverse not null":   {writers.Filter("stories__isnull", false), []string{"ana", "bob"}},
		"reverse id":         {writers.Filter("stories", 3), []string{"bob"}},
		"reverse then m2m":   {writers.Filter("stories__Labels__Name", "go"), []string{"ana"}},
		"reverse transform":  {writers.Filter("stories__Published__year__lt", 2024), []string{"ana"}},
		"pk alias":           {writers.Filter("pk__in", []int64{2}), []string{"bob"}},
		"values subquery":    {writers.Filter("pk__in", stories.Filter("Title", "third").ValuesQuery("Writer")), []string{"bob"}},
		"exists":             {writers.FilterQ(Exists(stories.Filter("Writer", OuterRef{Column: "id"}))), []string{"ana", "bob"}},
		"not exists":         {writers.FilterQ(Exists(stories.Filter("Writer", OuterRef{Column: "id"})).Not()), []string{"eva"}},
		"queryset on the fk": {writers.Filter("stories__Writer__in", writers.Filter("Name", "bob")), []string{"bob"}},
	} {
		if got := writerNames(t, ctx, tc.qs); !slices.Equal(got, tc.want) {
			t.Errorf("%s: %v, want %v", label, got, tc.want)
		}
	}
	for label, tc := range map[string]struct {
		qs   *QuerySet[rlStory]
		want int64
	}{
		"year gte":        {stories.Filter("Published__year__gte", 2025), 2},
		"year in":         {stories.Filter("Published__year__in", []int{2023}), 1},
		"month range":     {stories.Filter("Published__month__range", []int{2, 3}), 2},
		"date lt":         {stories.Filter("Published__date__lt", cutoff), 1},
		"fk queryset":     {stories.Filter("Writer__in", writers.Filter("Name", "ana")), 2},
		"label reverse":   {stories.Filter("Labels__Name", "go"), 1},
		"forward+reverse": {stories.Filter("Writer__stories__Title", "first"), 2},
	} {
		if got, err := tc.qs.Count(ctx); err != nil || got != tc.want {
			t.Errorf("%s: %d, %v; want %d", label, got, err, tc.want)
		}
	}
	labelled, err := Objects[rlLabel]().Filter("stories__Title", "first").Count(ctx)
	if err != nil || labelled != 1 {
		t.Errorf("reverse m2m: %d, %v", labelled, err)
	}
	if n, err := writers.Filter("stories__Title", "third").Update(ctx, "Name", "bobby"); err != nil || n != 1 {
		t.Errorf("update through reverse filter: %d, %v", n, err)
	}
	if n, err := writers.FilterQ(Exists(stories.Filter("Writer", OuterRef{Column: "id"})).Not()).Delete(ctx); err != nil || n != 1 {
		t.Errorf("delete through exists: %d, %v", n, err)
	}
	if got := writerNames(t, ctx, writers); !slices.Equal(got, []string{"ana", "bobby"}) {
		t.Errorf("after writes: %v", got)
	}
	if _, err := writers.Filter("nothing__Title", "x").Count(ctx); err == nil {
		t.Error("unknown relation accepted")
	}
}
