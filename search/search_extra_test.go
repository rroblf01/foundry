package search

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3/db"
	"github.com/rroblf01/foundry/v3/db/sqlite"
	"github.com/rroblf01/foundry/v3/orm"
)

func openSearchSQLite(t *testing.T) (context.Context, *sqlite.DB, func()) {
	t.Helper()
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "search-extra.db"))
	if err != nil {
		t.Fatal(err)
	}
	restore := orm.SetDatabase(connection)
	ctx := context.Background()
	if _, err := connection.Exec(ctx, `CREATE TABLE search_docs (id INTEGER PRIMARY KEY, title TEXT NOT NULL, body TEXT NOT NULL DEFAULT '')`); err != nil {
		connection.Close()
		restore()
		t.Fatal(err)
	}
	return ctx, connection, func() {
		connection.Close()
		restore()
	}
}

func TestFilterEdgeCases(t *testing.T) {
	ctx, _, cleanup := openSearchSQLite(t)
	defer cleanup()
	seedSearch(t)

	var nilQuery *orm.QuerySet[searchDoc]
	if got := Filter(nilQuery, "go"); got != nil {
		t.Fatalf("Filter(nil) = %v", got)
	}
	query := orm.Objects[searchDoc]()
	if got := Filter(query, "   ", "Title"); got != query {
		t.Fatal("whitespace term should return the original queryset")
	}
	if got := Filter(query, "go", "Title"); got == query {
		t.Fatal("filter should return a cloned queryset")
	}
	if _, err := Filter(query, "go", "Missing").All(ctx); err == nil {
		t.Fatal("unknown field should fail")
	}
	if filtered, err := Filter(query, "go", "ID").All(ctx); err != nil || len(filtered) != 0 {
		t.Fatalf("non-text icontains filter = %d, %v", len(filtered), err)
	}
	items, err := Filter(query, "  Go  ").All(ctx)
	if err != nil || len(items) != 2 {
		t.Fatalf("trimmed default filter = %d, %v", len(items), err)
	}
}

func TestFieldDiscoveryAndValidation(t *testing.T) {
	fields := defaultFields[searchDoc]()
	if len(fields) != 2 || fields[0] != "Title" || fields[1] != "Body" {
		t.Fatalf("default fields = %v", fields)
	}
	schema, err := orm.SchemaFor[searchDoc]()
	if err != nil {
		t.Fatal(err)
	}
	selected, err := columns(schema, nil)
	if err != nil || len(selected) != 2 {
		t.Fatalf("default columns = %v, %v", selected, err)
	}
	selected, err = columns(schema, []string{"title", "BODY"})
	if err != nil || len(selected) != 2 || selected[0].Name != "Title" || selected[1].Name != "Body" {
		t.Fatalf("case-insensitive columns = %v, %v", selected, err)
	}
	if _, err := columns(schema, []string{"Missing"}); err == nil || !strings.Contains(err.Error(), "unknown field") {
		t.Fatalf("unknown column error = %v", err)
	}
	if _, err := columns(schema, []string{"ID"}); err == nil || !strings.Contains(err.Error(), "not textual") {
		t.Fatalf("non-text column error = %v", err)
	}
	expression := vectorExpression(fakePostgresDialect{}, selected)
	if expression != `to_tsvector('simple', coalesce("title", '') || ' ' || coalesce("body", ''))` {
		t.Fatalf("vector expression = %q", expression)
	}
}

func TestPostgresSearchRequiresPostgres(t *testing.T) {
	ctx, _, cleanup := openSearchSQLite(t)
	defer cleanup()
	seedSearch(t)

	if _, err := PostgresRanked[searchDoc](ctx, "go", "Title"); err == nil || !strings.Contains(err.Error(), "requires PostgreSQL") {
		t.Fatalf("ranked error = %v", err)
	}
	if _, err := PostgresCount[searchDoc](ctx, "go", "Title"); err == nil || !strings.Contains(err.Error(), "requires PostgreSQL") {
		t.Fatalf("count error = %v", err)
	}
	items, err := PostgresRanked[searchDoc](ctx, "  ")
	if err != nil || len(items) != 3 {
		t.Fatalf("empty ranked = %d, %v", len(items), err)
	}
	count, err := PostgresCount[searchDoc](ctx, "")
	if err != nil || count != 3 {
		t.Fatalf("empty count = %d, %v", count, err)
	}
}

type fakePostgresDialect struct{}

func (fakePostgresDialect) Name() string             { return "postgres" }
func (fakePostgresDialect) Placeholder(n int) string { return "$" + string(rune('0'+n)) }
func (fakePostgresDialect) QuoteIdent(name string) string {
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}
func (fakePostgresDialect) SupportsReturning() bool              { return true }
func (fakePostgresDialect) LikeOperator(insensitive bool) string { return "LIKE" }

type fakeRows struct {
	columns []string
	next    bool
	done    bool
	value   int64
}

func (r *fakeRows) Columns() []string { return r.columns }
func (r *fakeRows) Next() bool {
	if r.next {
		r.next = false
		r.done = true
		return true
	}
	return false
}
func (r *fakeRows) Scan(dest ...any) error {
	if len(dest) == 1 {
		return db.AssignOne(dest[0], r.value)
	}
	return nil
}
func (r *fakeRows) Err() error   { return nil }
func (r *fakeRows) Close() error { return nil }

type fakeSearchDB struct {
	lastSQL  string
	lastArgs []any
	count    int64
}

func (f *fakeSearchDB) Query(ctx context.Context, statement string, args ...any) (db.Rows, error) {
	f.lastSQL = statement
	f.lastArgs = append([]any(nil), args...)
	if strings.HasPrefix(strings.TrimSpace(statement), "SELECT COUNT") {
		return &fakeRows{columns: []string{"count"}, next: true, value: f.count}, nil
	}
	return &fakeRows{columns: []string{"id", "title", "body"}}, nil
}
func (f *fakeSearchDB) Exec(context.Context, string, ...any) (db.Result, error) {
	return db.Result{}, nil
}
func (f *fakeSearchDB) Begin(context.Context) (db.Tx, error) { return nil, nil }
func (f *fakeSearchDB) Ping(context.Context) error           { return nil }
func (f *fakeSearchDB) Close() error                         { return nil }
func (f *fakeSearchDB) Dialect() db.Dialect                  { return fakePostgresDialect{} }

func TestPostgresRankedAndCountSQL(t *testing.T) {
	fake := &fakeSearchDB{count: 7}
	restore := orm.SetDatabase(fake)
	defer restore()
	ctx := context.Background()
	items, err := PostgresRanked[searchDoc](ctx, "go tutorial", "Title")
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 0 {
		t.Fatalf("items = %v", items)
	}
	for _, want := range []string{
		`SELECT * FROM "search_docs"`,
		`to_tsvector('simple', coalesce("title", ''))`,
		`@@ plainto_tsquery('simple', $1)`,
		`ts_rank(`,
		`"id" ASC`,
	} {
		if !strings.Contains(fake.lastSQL, want) {
			t.Errorf("ranked SQL missing %q:\n%s", want, fake.lastSQL)
		}
	}
	if len(fake.lastArgs) != 1 || fake.lastArgs[0] != "go tutorial" {
		t.Fatalf("ranked args = %v", fake.lastArgs)
	}

	count, err := PostgresCount[searchDoc](ctx, "go", "Title", "Body")
	if err != nil || count != 7 {
		t.Fatalf("count = %d, %v", count, err)
	}
	if !strings.Contains(fake.lastSQL, `SELECT COUNT(*) FROM "search_docs" WHERE to_tsvector(`) {
		t.Fatalf("count SQL = %s", fake.lastSQL)
	}
	if len(fake.lastArgs) != 1 || fake.lastArgs[0] != "go" {
		t.Fatalf("count args = %v", fake.lastArgs)
	}
	if _, err := PostgresRanked[searchDoc](ctx, "go", "Missing"); err == nil {
		t.Fatal("unknown ranked field accepted")
	}
	if _, err := PostgresCount[searchDoc](ctx, "go", "ID"); err == nil {
		t.Fatal("non-text count field accepted")
	}
}
