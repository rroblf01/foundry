package testcase_test

// The parity tests run the Django-like features against every configured
// database: SQLite always, PostgreSQL with TEST_DATABASE_URL and MySQL/MariaDB
// with TEST_MYSQL_URL.

import (
	"context"
	"errors"
	"io"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v3/errs"
	"github.com/rroblf01/foundry/v3/internal/cli"
	"github.com/rroblf01/foundry/v3/migrations"
	"github.com/rroblf01/foundry/v3/orm"
	"github.com/rroblf01/foundry/v3/testcase"
)

type parityLabel struct {
	orm.Model
	Name string `foundry:"CharField,max_length=20"`
}

type parityWriter struct {
	orm.Model
	Name string `foundry:"CharField,max_length=20"`
	Nick string `foundry:"CharField,max_length=20,null,blank"`
	// Filled by orm.Prefetch.
	Recent []parityStory `foundry:"-"`
}

type parityStory struct {
	orm.Model
	Title     string               `foundry:"CharField,max_length=20"`
	Writer    orm.FK[parityWriter] `foundry:"ForeignKey,on_delete=CASCADE,related_name=stories"`
	Published time.Time            `foundry:"DateTimeField"`
	Labels    orm.M2M[parityLabel] `foundry:"ManyToMany,related_name=stories"`
}

func parityModels(t *testing.T) []orm.SchemaModel {
	orm.Register[parityLabel]()
	orm.Register[parityWriter]()
	orm.Register[parityStory]()
	label, err1 := orm.SchemaFor[parityLabel]()
	writer, err2 := orm.SchemaFor[parityWriter]()
	story, err3 := orm.SchemaFor[parityStory]()
	if err := errors.Join(err1, err2, err3); err != nil {
		t.Fatal(err)
	}
	return []orm.SchemaModel{label, writer, story}
}

// backends lists the databases available in this run.
func backends() map[string][]testcase.Option {
	out := map[string][]testcase.Option{"sqlite": nil}
	if dsn := os.Getenv("TEST_DATABASE_URL"); dsn != "" {
		out["postgres"] = []testcase.Option{testcase.WithPostgres(dsn)}
	}
	if dsn := os.Getenv("TEST_MYSQL_URL"); dsn != "" {
		out["mysql"] = []testcase.Option{testcase.WithMySQL(dsn), testcase.WithMySQLAdmin(os.Getenv("TEST_MYSQL_ADMIN_URL"))}
	}
	return out
}

func forEachBackend(t *testing.T, run func(*testing.T, *testcase.Environment), extra ...testcase.Option) {
	t.Helper()
	for name, options := range backends() {
		t.Run(name, func(t *testing.T) {
			run(t, testcase.New(t, append(slices.Clone(options), extra...)...))
		})
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestParityORM(t *testing.T) {
	models := parityModels(t)
	forEachBackend(t, func(t *testing.T, env *testcase.Environment) {
		ctx := env.Ctx
		writers := orm.Objects[parityWriter]()
		stories := orm.Objects[parityStory]()
		people := []*parityWriter{{Name: "ana", Nick: "a"}, {Name: "bob", Nick: "b"}, {Name: "eva"}}
		for _, writer := range people {
			must(t, orm.Create(ctx, writer))
		}
		labels := []*parityLabel{{Name: "go"}, {Name: "sql"}}
		for _, label := range labels {
			must(t, orm.Create(ctx, label))
		}
		var first *parityStory
		for i, item := range []struct {
			title        string
			writer, year int
		}{{"first", 0, 2023}, {"second", 0, 2025}, {"third", 1, 2025}} {
			story := &parityStory{Title: item.title, Published: time.Date(item.year, time.Month(i+1), 10, 12, 0, 0, 0, time.UTC)}
			must(t, story.Writer.Set(people[item.writer]))
			must(t, orm.Create(ctx, story))
			if i == 0 {
				first = story
			}
		}
		loaded, err := stories.Get(ctx, "ID", first.ID)
		must(t, err)
		for _, wanted := range [][]*parityLabel{{labels[0], labels[1]}, {labels[1]}, {labels[0]}} {
			must(t, loaded.Labels.Set(ctx, wanted...))
			got, err := loaded.Labels.All(ctx)
			must(t, err)
			if len(got) != len(wanted) {
				t.Fatalf("Set: %v, want %d", got, len(wanted))
			}
		}

		// A handled duplicate must not abort the surrounding transaction.
		must(t, orm.Atomic(ctx, func(ctx context.Context) error {
			if err := loaded.Labels.Add(ctx, labels[0]); err != nil {
				return err
			}
			return orm.Create(ctx, &parityLabel{Name: "after duplicate"})
		}))
		if n, err := orm.Objects[parityLabel]().Count(ctx); err != nil || n != 3 {
			t.Errorf("after duplicate add in a transaction: %d, %v", n, err)
		}

		names := func(label string, qs *orm.QuerySet[parityWriter], want ...string) {
			t.Helper()
			items, err := qs.OrderBy("Name").All(ctx)
			if err != nil {
				t.Errorf("%s: %v", label, err)
				return
			}
			got := []string{}
			for _, item := range items {
				got = append(got, item.Name)
			}
			if !slices.Equal(got, want) {
				t.Errorf("%s: %v, want %v", label, got, want)
			}
		}
		cutoff := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
		names("reverse fk", writers.Filter("stories__Title", "third"), "bob")
		names("reverse exclude", writers.Exclude("stories__Title", "third"), "ana", "eva")
		names("reverse isnull", writers.Filter("stories__isnull", true), "eva")
		names("reverse m2m", writers.Filter("stories__Labels__Name", "go"), "ana")
		names("reverse transform", writers.Filter("stories__Published__year__lt", 2024), "ana")
		names("subquery", writers.Filter("pk__in", stories.Filter("Title", "third").ValuesQuery("Writer")), "bob")
		names("exists", writers.FilterQ(orm.Exists(stories.Filter("Writer", orm.OuterRef{Column: "id"}))), "ana", "bob")
		names("not exists", writers.FilterQ(orm.Exists(stories.Filter("Writer", orm.OuterRef{Column: "id"})).Not()), "eva")
		names("exclude keeps null", writers.Exclude("Nick", "a"), "bob", "eva")
		for label, tc := range map[string]struct {
			qs   *orm.QuerySet[parityStory]
			want int64
		}{
			"year":    {stories.Filter("Published__year__gte", 2025), 2},
			"month":   {stories.Filter("Published__month__range", []int{2, 3}), 2},
			"date":    {stories.Filter("Published__date__lt", cutoff), 1},
			"fk in":   {stories.Filter("Writer__in", writers.Filter("Name", "ana")), 2},
			"sliced":  {stories.OrderBy("ID").Limit(2), 2},
			"forward": {stories.Filter("Writer__stories__Title", "first"), 2},
		} {
			if got, err := tc.qs.Count(ctx); err != nil || got != tc.want {
				t.Errorf("%s: %d, %v; want %d", label, got, err, tc.want)
			}
		}
		if _, err := stories.Limit(1).Delete(ctx); err == nil {
			t.Error("sliced delete accepted")
		}

		annotated := writers.
			Alias("total", orm.AggregateOf("stories", orm.CountAgg(""))).
			Alias("late", orm.AggregateOf("stories", orm.CountAgg("").Where(orm.Q("Published__year__gte", 2025))))
		counted, err := annotated.Filter("total__gt", 0).OrderBy("-total", "Name").Annotated(ctx)
		if err != nil || len(counted) != 2 || counted[0].Object.Name != "ana" ||
			counted[0].Int("total") != 2 || counted[0].Int("late") != 1 || counted[1].Int("total") != 1 {
			t.Errorf("annotated: %+v, %v", counted, err)
		}
		if n, err := annotated.Exclude("total__gt", 0).Count(ctx); err != nil || n != 1 {
			t.Errorf("exclude on alias: %d, %v", n, err)
		}
		tagged, err := stories.Alias("tags", orm.AggregateOf("Labels", orm.CountAgg(""))).Filter("tags", 1).Annotated(ctx)
		if err != nil || len(tagged) != 1 || tagged[0].Int("tags") != 1 {
			t.Errorf("many-to-many annotation: %+v, %v", tagged, err)
		}
		prefetched, err := writers.OrderBy("Name").PrefetchWith(
			orm.Prefetch("stories", stories.OrderBy("-Published"), "Recent")).All(ctx)
		if err != nil || len(prefetched) != 3 || len(prefetched[0].Recent) != 2 ||
			prefetched[0].Recent[0].Title != "second" || len(prefetched[2].Recent) != 0 {
			t.Errorf("prefetch: %+v, %v", prefetched, err)
		}

		shuffled, err := writers.OrderBy("?").All(ctx)
		if err != nil || len(shuffled) != 3 {
			t.Errorf("random: %v, %v", shuffled, err)
		}
		reversed, err := writers.OrderBy("Name").Reverse().All(ctx)
		if err != nil || len(reversed) != 3 || reversed[0].Name != "eva" {
			t.Errorf("reverse: %v, %v", reversed, err)
		}

		var committed []string
		boom := errors.New("boom")
		must(t, orm.Atomic(ctx, func(ctx context.Context) error {
			orm.OnCommit(ctx, func() { committed = append(committed, "outer") })
			err := orm.Atomic(ctx, func(ctx context.Context) error {
				orm.OnCommit(ctx, func() { committed = append(committed, "inner") })
				must(t, orm.Create(ctx, &parityWriter{Name: "tmp"}))
				return boom
			})
			if !errors.Is(err, boom) {
				t.Errorf("inner atomic: %v", err)
			}
			return nil
		}))
		if !slices.Equal(committed, []string{"outer"}) {
			t.Errorf("on commit = %v", committed)
		}
		names("savepoint rollback", writers, "ana", "bob", "eva")

		// PostgreSQL discards a transaction with a failed statement; the
		// commit must say so instead of reporting success.
		err = orm.Atomic(ctx, func(ctx context.Context) error {
			_, _ = orm.RawExec(ctx, "SELECT * FROM parity_missing_table")
			return nil
		})
		if failed := err != nil; failed != (env.DB.Dialect().Name() == "postgres") {
			t.Errorf("commit after a failed statement: %v", err)
		}

		var invalid *errs.ValidationError
		if err := orm.FullClean(ctx, &parityWriter{}); !errors.As(err, &invalid) {
			t.Errorf("FullClean: %v", err)
		}

		if n, err := writers.Filter("stories__Title", "third").Update(ctx, "Name", "bobby"); err != nil || n != 1 {
			t.Errorf("update through reverse filter: %d, %v", n, err)
		}
		if n, err := writers.FilterQ(orm.Exists(stories.Filter("Writer", orm.OuterRef{Column: "id"})).Not()).Delete(ctx); err != nil || n != 1 {
			t.Errorf("delete through exists: %d, %v", n, err)
		}

		flush, ok := cli.Lookup("flush")
		if !ok {
			t.Fatal("flush is not registered")
		}
		must(t, flush.Run(ctx, &cli.Env{Out: io.Discard, Err: io.Discard}, []string{"--no-input"}))
		if n, err := writers.Count(ctx); err != nil || n != 0 {
			t.Errorf("after flush: %d, %v", n, err)
		}
	}, testcase.WithModels(models...))
}

func TestParityRenameAndMigrateZero(t *testing.T) {
	text := func(name, column string) orm.SchemaField {
		return orm.SchemaField{Name: name, Column: column, Type: "CharField", SQLType: "VARCHAR(20)", MaxLength: 20, Editable: true}
	}
	id := orm.SchemaField{Name: "ID", Column: "id", Type: "BigAutoField", SQLType: "bigserial", PrimaryKey: true, Auto: true}
	before := []orm.SchemaModel{{Name: "Parrot", Table: "parity_parrot", AppLabel: "parity", Fields: []orm.SchemaField{id, text("Color", "color")}}}
	after := []orm.SchemaModel{{Name: "Bird", Table: "parity_bird", AppLabel: "parity", Fields: []orm.SchemaField{id, text("Colour", "colour")}}}

	forEachBackend(t, func(t *testing.T, env *testcase.Environment) {
		ctx := env.Ctx
		initial := &migrations.Migration{App: "parity", Name: "0001_initial", Operations: migrations.Detect(before, migrations.NewState())}
		_, err := migrations.Apply(ctx, env.DB, []*migrations.Migration{initial})
		must(t, err)
		_, err = env.DB.Exec(ctx, "INSERT INTO parity_parrot (color) VALUES ('red')")
		must(t, err)

		// Rename the model first, then its field, as makemigrations asks.
		state, err := migrations.StateFrom([]*migrations.Migration{initial})
		must(t, err)
		same := []orm.SchemaModel{after[0]}
		same[0].Fields = before[0].Fields
		models := migrations.DetectModelRenames(same, state)
		if len(models) != 1 {
			t.Fatalf("model renames = %v", models)
		}
		renames := []migrations.Operation{models[0]}
		state, err = migrations.WithRenames(state, renames)
		must(t, err)
		fields := migrations.DetectFieldRenames(after, state)
		if len(fields) != 1 {
			t.Fatalf("field renames = %v", fields)
		}
		renames = append(renames, fields[0])
		second := &migrations.Migration{
			App: "parity", Name: "0002_rename", Operations: renames,
			Dependencies: []migrations.Dependency{{App: "parity", Name: "0001_initial"}},
		}
		all := []*migrations.Migration{initial, second}
		_, err = migrations.Apply(ctx, env.DB, all)
		must(t, err)

		rows, err := env.DB.Query(ctx, "SELECT colour FROM parity_bird")
		must(t, err)
		var colour string
		for rows.Next() {
			must(t, rows.Scan(&colour))
		}
		must(t, errors.Join(rows.Err(), rows.Close()))
		if colour != "red" {
			t.Errorf("colour = %q", colour)
		}

		_, unapplied, err := migrations.MigrateTo(ctx, env.DB, all, "parity", migrations.Zero, migrations.ApplyOptions{})
		must(t, err)
		if len(unapplied) != 2 {
			t.Errorf("unapplied = %v", unapplied)
		}
		if _, err := env.DB.Exec(ctx, "SELECT 1 FROM parity_bird"); err == nil {
			t.Error("table still exists after migrate zero")
		}
	}, testcase.WithoutSchema())
}

type parityCategory struct {
	orm.Model
	Name   string                 `foundry:"CharField,max_length=20"`
	Parent orm.FK[parityCategory] `foundry:"ForeignKey,null,blank,on_delete=SET_NULL,related_name=children"`
}

func TestParitySelfRelationsAndReverseNulls(t *testing.T) {
	orm.Register[parityCategory]()
	category, err := orm.SchemaFor[parityCategory]()
	must(t, err)
	models := append(parityModels(t), category)
	forEachBackend(t, func(t *testing.T, env *testcase.Environment) {
		ctx := env.Ctx
		categories := orm.Objects[parityCategory]()
		root := &parityCategory{Name: "root"}
		must(t, orm.Create(ctx, root))
		kid := &parityCategory{Name: "kid"}
		must(t, kid.Parent.Set(root))
		must(t, orm.Create(ctx, kid))
		count := func(label string, qs *orm.QuerySet[parityCategory], want int64) {
			t.Helper()
			if n, err := qs.Count(ctx); err != nil || n != want {
				t.Errorf("%s: %d, %v; want %d", label, n, err, want)
			}
		}
		children := orm.Exists(categories.Filter("Parent", orm.OuterRef{Column: "id"}))
		count("self exists", categories.FilterQ(children), 1)
		annotated := categories.Alias("n", orm.AggregateOf("children", orm.CountAgg("")))
		count("self aggregate", annotated.Filter("n__gt", 0), 1)
		count("reverse none", categories.Filter("children", nil), 1)
		count("reverse field isnull", categories.Filter("children__Name__isnull", true), 1)
		for label, qs := range map[string]*orm.QuerySet[parityCategory]{
			"alias in":    annotated.Filter("n__in", []int{99}),
			"alias range": annotated.Filter("n__range", []int{98, 99}),
		} {
			if n, err := qs.Delete(ctx); err != nil || n != 0 {
				t.Errorf("delete by %s: %d, %v", label, n, err)
			}
			if _, err := qs.Update(ctx, "Name", "x"); err != nil {
				t.Errorf("update by %s: %v", label, err)
			}
		}
		if n, err := categories.Filter("children__Name", "kid").Update(ctx, "Name", "top"); err != nil || n != 1 {
			t.Errorf("update through a self relation: %d, %v", n, err)
		}
		if n, err := categories.FilterQ(children).Delete(ctx); err != nil || n != 1 {
			t.Errorf("delete through self exists: %d, %v", n, err)
		}

		writer := &parityWriter{Name: "ana"}
		must(t, orm.Create(ctx, writer))
		story := &parityStory{Title: "one", Published: time.Date(2024, 12, 30, 12, 0, 0, 0, time.UTC)}
		must(t, story.Writer.Set(writer))
		must(t, orm.Create(ctx, story))
		// Monday 30 December 2024 belongs to ISO week 1 of 2025.
		for lookup, value := range map[string]int{
			"Published__week_day": 2, "Published__day_of_year": 365,
			"Published__iso_year": 2025, "Published__week": 1,
		} {
			if n, err := orm.Objects[parityStory]().Filter(lookup, value).Count(ctx); err != nil || n != 1 {
				t.Errorf("%s=%d: %d, %v", lookup, value, n, err)
			}
		}
		people, err := orm.Objects[parityWriter]().PrefetchWith(
			orm.Prefetch("stories", orm.Objects[parityStory]().Only("title"), "Recent")).All(ctx)
		if err != nil || len(people) != 1 || len(people[0].Recent) != 1 {
			t.Errorf("prefetch with Only: %+v, %v", people, err)
		}
	}, testcase.WithModels(models...))
}

func TestParityModelRenameKeepsManyToMany(t *testing.T) {
	id := orm.SchemaField{Name: "ID", Column: "id", Type: "BigAutoField", SQLType: "bigserial", PrimaryKey: true, Auto: true}
	schema := func(post, tag string) []orm.SchemaModel {
		owner, target := "ren_"+strings.ToLower(post), "ren_"+strings.ToLower(tag)
		return []orm.SchemaModel{
			{Name: tag, Table: target, AppLabel: "ren", Fields: []orm.SchemaField{id}},
			{Name: post, Table: owner, AppLabel: "ren", Fields: []orm.SchemaField{id}, ManyToMany: []orm.SchemaM2M{{
				Name: "Tags", Through: owner + "_tags", TargetTable: target,
				OwnerColumn: strings.ToLower(post) + "_id", TargetColumn: strings.ToLower(tag) + "_id",
			}}},
		}
	}

	forEachBackend(t, func(t *testing.T, env *testcase.Environment) {
		ctx := env.Ctx
		exec := func(statement string) {
			t.Helper()
			_, err := env.DB.Exec(ctx, statement)
			must(t, err)
		}
		links := func(statement string) {
			t.Helper()
			rows, err := env.DB.Query(ctx, statement)
			must(t, err)
			count := 0
			for rows.Next() {
				count++
			}
			must(t, errors.Join(rows.Err(), rows.Close()))
			if count != 1 {
				t.Errorf("%s: %d rows", statement, count)
			}
		}
		initial := &migrations.Migration{App: "ren", Name: "0001_initial", Operations: migrations.Detect(schema("Post", "Tag"), migrations.NewState())}
		_, err := migrations.Apply(ctx, env.DB, []*migrations.Migration{initial})
		must(t, err)
		exec("INSERT INTO ren_tag (id) VALUES (1)")
		exec("INSERT INTO ren_post (id) VALUES (1)")
		exec("INSERT INTO ren_post_tags (post_id, tag_id) VALUES (1, 1)")

		state, err := migrations.StateFrom([]*migrations.Migration{initial})
		must(t, err)
		current := schema("Article", "Label")
		var renames []migrations.Operation
		for _, rename := range migrations.DetectModelRenames(current, state) {
			// Both models look alike, so pick the answers a user would give.
			if pair := rename.From + ":" + rename.To; pair == "Post:Article" || pair == "Tag:Label" {
				renames = append(renames, rename)
			}
		}
		if len(renames) != 2 {
			t.Fatalf("model renames = %v", renames)
		}
		state, err = migrations.WithRenames(state, renames)
		must(t, err)
		second := &migrations.Migration{
			App: "ren", Name: "0002_rename", Operations: append(renames, migrations.Detect(current, state)...),
			Dependencies: []migrations.Dependency{{App: "ren", Name: "0001_initial"}},
		}
		all := []*migrations.Migration{initial, second}
		_, err = migrations.Apply(ctx, env.DB, all)
		must(t, err)
		links("SELECT article_id, label_id FROM ren_article_tags")
		final, err := migrations.StateFrom(all)
		must(t, err)
		if rest := migrations.Detect(current, final); len(rest) != 0 {
			t.Errorf("changes left: %v", rest)
		}

		_, _, err = migrations.MigrateTo(ctx, env.DB, all, "ren", "0001_initial", migrations.ApplyOptions{})
		must(t, err)
		links("SELECT post_id, tag_id FROM ren_post_tags")
		_, _, err = migrations.MigrateTo(ctx, env.DB, all, "ren", migrations.Zero, migrations.ApplyOptions{})
		must(t, err)
	}, testcase.WithoutSchema())
}

type parityFlag struct {
	orm.Model
	Active bool      `foundry:"BooleanField"`
	Hidden bool      `foundry:"BooleanField"`
	At     time.Time `foundry:"DateTimeField"`
}

// Untyped results must have the same Go types everywhere; the admin builds its
// links and cells from them.
func TestParityValuesTypes(t *testing.T) {
	orm.Register[parityFlag]()
	flag, err := orm.SchemaFor[parityFlag]()
	must(t, err)
	forEachBackend(t, func(t *testing.T, env *testcase.Environment) {
		ctx := env.Ctx
		writer := &parityWriter{Name: "ana"}
		must(t, orm.Create(ctx, writer))
		rows, err := orm.Objects[parityWriter]().Values(ctx, "ID", "Name")
		must(t, err)
		if len(rows) != 1 || rows[0]["id"] != writer.ID || rows[0]["name"] != "ana" {
			t.Errorf("values = %#v, want id %d", rows, writer.ID)
		}
		at := time.Date(2024, 12, 30, 12, 30, 0, 0, time.UTC)
		must(t, orm.Create(ctx, &parityFlag{Active: true, At: at}))
		flags, err := orm.Objects[parityFlag]().Values(ctx, "Active", "Hidden", "At")
		must(t, err)
		moment, ok := flags[0]["at"].(time.Time)
		if flags[0]["active"] != true || flags[0]["hidden"] != false || !ok || !moment.Equal(at) {
			t.Errorf("values = %#v", flags)
		}
	}, testcase.WithModels(append(parityModels(t), flag)...))
}
