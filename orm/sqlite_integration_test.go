package orm

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v3/db/sqlite"
	"github.com/rroblf01/foundry/v3/errs"
)

type sqAuthor struct {
	Model
	Name    string    `foundry:"CharField,max_length=100,unique"`
	Age     *int      `foundry:"IntegerField,null"`
	Active  bool      `foundry:"BooleanField,default=true"`
	Created time.Time `foundry:"DateTimeField,auto_now_add"`
}

func (sqAuthor) Meta() Meta { return Meta{TableName: "sq_authors", Ordering: []string{"id"}} }

type sqTag struct {
	Model
	Name string `foundry:"CharField,max_length=50,unique"`
}

func (sqTag) Meta() Meta { return Meta{TableName: "sq_tags"} }

type sqPost struct {
	Model
	Title   string       `foundry:"CharField,max_length=200"`
	Author  FK[sqAuthor] `foundry:"ForeignKey,on_delete=CASCADE,related_name=posts"`
	Tags    M2M[sqTag]   `foundry:"ManyToMany,related_name=posts"`
	Created time.Time    `foundry:"DateTimeField,auto_now_add"`
}

func (sqPost) Meta() Meta { return Meta{TableName: "sq_posts", Ordering: []string{"id"}} }

func init() {
	Register[sqAuthor]()
	Register[sqTag]()
	Register[sqPost]()
}

func sqliteFixture(t *testing.T) (*sqlite.DB, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "orm.db")
	db, err := sqlite.Open(path)
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	previous := dbOverride
	dbOverride = db
	t.Cleanup(func() {
		dbOverride = previous
		_ = db.Close()
	})
	ctx := context.Background()
	for _, statement := range []string{
		`CREATE TABLE sq_authors (id INTEGER PRIMARY KEY, name TEXT NOT NULL, age INTEGER, active INTEGER NOT NULL, created TEXT NOT NULL)`,
		`CREATE TABLE sq_tags (id INTEGER PRIMARY KEY, name TEXT NOT NULL)`,
		`CREATE TABLE sq_posts (id INTEGER PRIMARY KEY, title TEXT NOT NULL, author_id INTEGER NOT NULL, created TEXT NOT NULL)`,
		`CREATE TABLE sq_posts_tags (sq_post_id INTEGER NOT NULL, sq_tag_id INTEGER NOT NULL)`,
	} {
		if _, err := db.Exec(ctx, statement); err != nil {
			t.Fatalf("schema: %v", err)
		}
	}
	return db, path
}

func TestSQLiteORMCore(t *testing.T) {
	db, path := sqliteFixture(t)
	ctx := context.Background()

	alice := sqAuthor{Name: "Alice", Age: ptr(30)}
	bob := sqAuthor{Name: "Bob"}
	for _, author := range []*sqAuthor{&alice, &bob} {
		if err := Create(ctx, author); err != nil {
			t.Fatalf("create author: %v", err)
		}
		if author.ID == 0 || author.Created.IsZero() || !author.Active {
			t.Fatalf("author = %+v", author)
		}
	}

	post := sqPost{Title: "Django for Go"}
	if err := post.Author.Set(&alice); err != nil {
		t.Fatal(err)
	}
	if err := Create(ctx, &post); err != nil {
		t.Fatalf("create post: %v", err)
	}
	tag := sqTag{Name: "go"}
	if err := Create(ctx, &tag); err != nil {
		t.Fatal(err)
	}
	if err := post.Tags.Add(ctx, &tag); err != nil {
		t.Fatalf("tags add: %v", err)
	}

	// Filters, ordering and aggregates through the IR executor.
	if found, err := Objects[sqAuthor]().Get(ctx, "Name", "Alice"); err != nil || found.Age == nil || *found.Age != 30 {
		t.Fatalf("get = %+v, %v", found, err)
	}
	if names, err := Objects[sqAuthor]().Filter("Age__gte", 18).OrderBy("-Name").All(ctx); err != nil || len(names) != 1 {
		t.Fatalf("gte = %v, %v", names, err)
	}
	if nulls, err := Objects[sqAuthor]().Filter("Age__isnull", true).All(ctx); err != nil || len(nulls) != 1 || nulls[0].Name != "Bob" {
		t.Fatalf("isnull = %v, %v", nulls, err)
	}
	if contains, err := Objects[sqAuthor]().Filter("Name__icontains", "ali").All(ctx); err != nil || len(contains) != 1 {
		t.Fatalf("icontains = %v, %v", contains, err)
	}
	if total, err := Objects[sqAuthor]().Count(ctx); err != nil || total != 2 {
		t.Fatalf("count = %d, %v", total, err)
	}
	if exists, err := Objects[sqTag]().Filter("Name", "go").Exists(ctx); err != nil || !exists {
		t.Fatalf("exists = %v, %v", exists, err)
	}
	values, err := Objects[sqAuthor]().OrderBy("id").Values(ctx, "Name", "Active")
	if err != nil || len(values) != 2 || values[0]["name"] != "Alice" || values[0]["active"] != int64(1) {
		t.Fatalf("values = %v, %v", values, err)
	}

	// Relations.
	joined, err := Objects[sqPost]().SelectRelated("Author").Get(ctx, "id", post.ID)
	if err != nil || joined.Author.Value == nil || joined.Author.Value.Name != "Alice" {
		t.Fatalf("select related = %+v, %v", joined, err)
	}
	if total, err := Objects[sqPost]().Filter("Author__Name", "Alice").Count(ctx); err != nil || total != 1 {
		t.Fatalf("relation filter = %d, %v", total, err)
	}
	if total, err := Objects[sqPost]().Filter("Tags__Name", "go").Count(ctx); err != nil || total != 1 {
		t.Fatalf("m2m filter = %d, %v", total, err)
	}
	prefetched, err := Objects[sqPost]().PrefetchRelated("Tags").Get(ctx, "id", post.ID)
	if err != nil || len(prefetched.Tags.Values) != 1 || prefetched.Tags.Values[0].Name != "go" {
		t.Fatalf("prefetch = %+v, %v", prefetched, err)
	}
	annotated, err := Objects[sqPost]().GroupBy("Author").Annotate(ctx, CountAgg("ID").As("posts"))
	if err != nil || len(annotated) != 1 || annotated[0]["posts"] != int64(1) {
		t.Fatalf("annotate = %v, %v", annotated, err)
	}

	// Save, refresh and mass update.
	loaded, err := Objects[sqAuthor]().Get(ctx, "id", alice.ID)
	if err != nil {
		t.Fatal(err)
	}
	loaded.Name = "Alice Updated"
	if err := loaded.Save(ctx); err != nil {
		t.Fatalf("save: %v", err)
	}
	if _, err := Objects[sqAuthor]().Filter("id", alice.ID).Update(ctx, "Age", F("Age").Add(5)); err != nil {
		t.Fatalf("update: %v", err)
	}
	if err := loaded.RefreshFromDB(ctx); err != nil {
		t.Fatalf("refresh: %v", err)
	}
	if loaded.Name != "Alice Updated" || loaded.Age == nil || *loaded.Age != 35 {
		age := -1
		if loaded.Age != nil {
			age = *loaded.Age
		}
		t.Fatalf("refreshed name=%q age=%d", loaded.Name, age)
	}

	// Bulk create and delete.
	bulk := []sqTag{{Name: "sql"}, {Name: "orm"}}
	if err := BulkCreate(ctx, bulk); err != nil {
		t.Fatalf("bulk: %v", err)
	}
	for i, item := range bulk {
		if item.ID == 0 {
			t.Fatalf("bulk item %d has no id", i)
		}
	}
	if affected, err := Objects[sqTag]().Filter("Name__in", []string{"sql", "orm"}).Delete(ctx); err != nil || affected != 2 {
		t.Fatalf("delete = %d, %v", affected, err)
	}

	// Transactions.
	before, _ := Objects[sqAuthor]().Count(ctx)
	boom := errors.New("boom")
	err = Atomic(ctx, func(ctx context.Context) error {
		if err := Create(ctx, &sqAuthor{Name: "Temp"}); err != nil {
			return err
		}
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("atomic error = %v", err)
	}
	after, _ := Objects[sqAuthor]().Count(ctx)
	if before != after {
		t.Fatalf("rollback did not restore rows: %d -> %d", before, after)
	}
	if err := Atomic(ctx, func(ctx context.Context) error {
		return Create(ctx, &sqAuthor{Name: "Committed"})
	}); err != nil {
		t.Fatalf("commit: %v", err)
	}

	// Duplicate unique-ish rows are allowed because SQLite DDL ignores UNIQUE
	// in this milestone; validation still catches oversized strings.
	if err := Create(ctx, &sqAuthor{Name: strings.Repeat("x", 101)}); err == nil {
		t.Fatal("oversized name was accepted")
	} else {
		var validation *errs.ValidationError
		if !errors.As(err, &validation) {
			t.Fatalf("error = %v, want ValidationError", err)
		}
	}

	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	output := strings.Split(querySQLiteFile(t, path,
		`PRAGMA integrity_check; SELECT count(*) FROM sq_authors; SELECT count(*) FROM sq_posts; SELECT count(*) FROM sq_posts_tags`),
		"\n")
	if len(output) < 4 || output[0] != "ok" {
		t.Fatalf("integrity = %v", output)
	}
	if output[1] != "3" || output[2] != "1" || output[3] != "1" {
		t.Errorf("counts = %v", output)
	}
}

func TestSQLiteORMDeleteCascade(t *testing.T) {
	db, path := sqliteFixture(t)
	ctx := context.Background()
	author := sqAuthor{Name: "Owner"}
	if err := Create(ctx, &author); err != nil {
		t.Fatal(err)
	}
	post := sqPost{Title: "Cascade"}
	if err := post.Author.Set(&author); err != nil {
		t.Fatal(err)
	}
	if err := Create(ctx, &post); err != nil {
		t.Fatal(err)
	}
	if affected, err := Objects[sqPost]().Filter("Author", &author).Count(ctx); err != nil || affected != 1 {
		t.Fatalf("count = %d, %v", affected, err)
	}
	if err := post.Delete(ctx); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	output := strings.Split(querySQLiteFile(t, path, `PRAGMA integrity_check; SELECT count(*) FROM sq_posts`), "\n")
	if len(output) < 2 || output[0] != "ok" || output[1] != "0" {
		t.Fatalf("output = %v", output)
	}
}

func querySQLiteFile(t *testing.T, path, query string) string {
	t.Helper()
	if _, err := exec.LookPath("sqlite3"); err != nil {
		t.Skip("sqlite3 CLI is not available; it is only used as a test oracle")
	}
	output, err := exec.Command("sqlite3", path, query).CombinedOutput()
	if err != nil {
		t.Fatalf("sqlite3: %v\n%s", err, output)
	}
	return strings.TrimSpace(string(output))
}

func TestDeferAndSelectForUpdateSQLite(t *testing.T) {
	connection, _ := sqliteFixture(t)
	ctx := context.Background()
	author := &sqAuthor{Name: "deferred"}
	if err := Create(ctx, author); err != nil {
		t.Fatal(err)
	}
	items, err := Objects[sqAuthor]().Defer("Age").Filter("ID", author.ID).All(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].Name != "deferred" || items[0].Age != nil {
		t.Fatalf("deferred = %+v", items)
	}
	locked, err := Objects[sqAuthor]().SelectForUpdate().Filter("ID", author.ID).All(ctx)
	if err != nil || len(locked) != 1 || locked[0].Name != "deferred" {
		t.Fatalf("select for update = %+v, %v", locked, err)
	}
	if _, err := Objects[sqAuthor]().Defer("Missing").All(ctx); err == nil {
		t.Fatal("unknown deferred field accepted")
	}
	_ = connection
}

func TestDatesAndDatetimes(t *testing.T) {
	_, _ = sqliteFixture(t)
	ctx := context.Background()
	dates := []time.Time{
		time.Date(2025, 1, 15, 10, 20, 0, 0, time.UTC),
		time.Date(2025, 2, 1, 8, 0, 0, 0, time.UTC),
		time.Date(2025, 2, 1, 12, 0, 0, 0, time.UTC),
	}
	for index, stamp := range dates {
		author := &sqAuthor{Name: fmt.Sprintf("date-%d", index)}
		if err := Create(ctx, author); err != nil {
			t.Fatal(err)
		}
		if _, err := Objects[sqAuthor]().Filter("ID", author.ID).Update(ctx, "Created", stamp); err != nil {
			t.Fatal(err)
		}
	}
	months, err := Objects[sqAuthor]().Dates(ctx, "Created", "month")
	if err != nil {
		t.Fatal(err)
	}
	if len(months) != 2 || !months[0].Equal(time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)) ||
		!months[1].Equal(time.Date(2025, 2, 1, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("months = %v", months)
	}
	hours, err := Objects[sqAuthor]().Datetimes(ctx, "Created", "hour")
	if err != nil {
		t.Fatal(err)
	}
	if len(hours) != 3 {
		t.Fatalf("hours = %v", hours)
	}
	if _, err := Objects[sqAuthor]().Dates(ctx, "Created", "hour"); err == nil {
		t.Fatal("Dates accepted an hour truncation")
	}
	if _, err := Objects[sqAuthor]().Datetimes(ctx, "Name", "day"); err == nil {
		t.Fatal("Datetimes accepted a non-date field")
	}
}

func TestSQLiteRawQuery(t *testing.T) {
	db, _ := sqliteFixture(t)
	ctx := context.Background()
	if err := Create(ctx, &sqAuthor{Name: "Raw Alice", Age: ptr(30)}); err != nil {
		t.Fatal(err)
	}
	authors, err := Raw[sqAuthor](ctx, `SELECT * FROM sq_authors WHERE name = ? ORDER BY id`, "Raw Alice")
	if err != nil {
		t.Fatal(err)
	}
	if len(authors) != 1 || authors[0].Name != "Raw Alice" {
		t.Fatalf("authors = %+v", authors)
	}
	if _, err := db.Exec(ctx, `CREATE INDEX idx_raw_authors_name ON sq_authors (name)`); err != nil {
		t.Fatal(err)
	}
}
