package orm

import (
	"context"
	"errors"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v3/db"
	"github.com/rroblf01/foundry/v3/errs"
	"github.com/rroblf01/foundry/v3/internal/query"
)

// ---- test models ----

type testAuthor struct {
	Model
	Name    string    `foundry:"CharField,max_length=100,unique"`
	Age     *int      `foundry:"IntegerField,null"`
	Active  bool      `foundry:"BooleanField,default=true"`
	Bio     string    `foundry:"TextField,blank"`
	Created time.Time `foundry:"DateTimeField,auto_now_add"`
	Updated time.Time `foundry:"DateTimeField,auto_now"`
}

func (testAuthor) Meta() Meta {
	return Meta{TableName: "test_authors", Ordering: []string{"-created"}}
}

type testDoc struct {
	Model
	Data  map[string]any `foundry:"JSONField,null"`
	Blob  []byte         `foundry:"BinaryField,blank"`
	State string         `foundry:"CharField,max_length=20,column=state_code"`
}

type testTagged struct {
	Model
	Age    int    `foundry:"IntegerField,default=18"`
	Score  string `foundry:"DecimalField,max_digits=5,decimal_places=2,default=0.00"`
	Active bool   `foundry:"BooleanField,default=false"`
	Skip   string `foundry:"-"`
	note   string
}

var (
	_ = &testAuthor{}
	_ = &testDoc{}
	_ = &testTagged{}
)

func init() {
	Register[testAuthor]()
	Register[testDoc]()
	Register[testTagged]()
}

// ---- fake database ----

type testDialect struct{}

func (testDialect) Name() string             { return "postgres" }
func (testDialect) Placeholder(n int) string { return "$" + strconv.Itoa(n) }
func (testDialect) SupportsReturning() bool  { return true }
func (testDialect) LikeOperator(insensitive bool) string {
	if insensitive {
		return "ILIKE"
	}
	return "LIKE"
}
func (testDialect) QuoteIdent(name string) string {
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}

type fakeRows struct {
	columns []string
	data    [][]any
	pos     int
}

func (r *fakeRows) Columns() []string { return r.columns }
func (r *fakeRows) Next() bool {
	if r.pos >= len(r.data) {
		return false
	}
	r.pos++
	return true
}
func (r *fakeRows) Scan(dest ...any) error {
	if r.pos == 0 || r.pos-1 >= len(r.data) {
		return errors.New("Scan called without Next")
	}
	return db.Assign(dest, r.data[r.pos-1])
}
func (r *fakeRows) Err() error   { return nil }
func (r *fakeRows) Close() error { return nil }

func (r *fakeRows) clone() *fakeRows {
	return &fakeRows{columns: r.columns, data: r.data}
}

type fakeDB struct {
	rows        *fakeRows
	result      db.Result
	err         error
	emptyExists bool
	queries     []string
	queried     [][]any
	execs       []string
	execArgs    [][]any
}

func (f *fakeDB) Query(_ context.Context, sql string, args ...any) (db.Rows, error) {
	f.queries = append(f.queries, sql)
	f.queried = append(f.queried, args)
	if f.err != nil {
		return nil, f.err
	}
	if f.emptyExists && strings.HasPrefix(sql, "SELECT $1") {
		return &fakeRows{}, nil
	}
	if f.rows == nil {
		return &fakeRows{}, nil
	}
	return f.rows.clone(), nil
}

func (f *fakeDB) Exec(_ context.Context, sql string, args ...any) (db.Result, error) {
	f.execs = append(f.execs, sql)
	f.execArgs = append(f.execArgs, args)
	return f.result, f.err
}

func (f *fakeDB) Begin(context.Context) (db.Tx, error) {
	return nil, errors.New("not supported by the fake database")
}
func (f *fakeDB) Ping(context.Context) error { return nil }
func (f *fakeDB) Close() error               { return nil }
func (f *fakeDB) Dialect() db.Dialect        { return testDialect{} }

func useFake(t *testing.T, fake db.DB) {
	t.Helper()
	previous := dbOverride
	dbOverride = fake
	t.Cleanup(func() { dbOverride = previous })
}

func authorRows() *fakeRows {
	return &fakeRows{
		columns: []string{"id", "name", "age", "active", "bio", "created", "updated"},
		data: [][]any{{
			int64(1), "alice", int64(30), true, "", time.Now(), time.Now(),
		}},
	}
}

// ---- tag and metadata tests ----

func TestSnakeCase(t *testing.T) {
	cases := map[string]string{
		"Name":       "name",
		"ID":         "id",
		"FirstName":  "first_name",
		"HTTPServer": "http_server",
		"URL":        "url",
		"UserID":     "user_id",
	}
	for input, want := range cases {
		if got := snakeCase(input); got != want {
			t.Errorf("snakeCase(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestParseTag(t *testing.T) {
	opts, err := parseTag("CharField,max_length=120,unique,blank,null,index,column=nick")
	if err != nil {
		t.Fatalf("parseTag: %v", err)
	}
	if opts.typ != CharField || opts.maxLength != 120 || !opts.unique || !opts.blank || !opts.null || !opts.indexDB || opts.column != "nick" {
		t.Fatalf("opts = %+v", opts)
	}

	defaults, err := parseTag("BooleanField,default=true")
	if err != nil || !defaults.hasDefault || defaults.defaultValue != "true" {
		t.Fatalf("defaults = %+v, err %v", defaults, err)
	}

	if _, err := parseTag("CharField,max_length=0"); err == nil {
		t.Error("accepted max_length=0")
	}
	if _, err := parseTag("CharField,bogus"); err == nil {
		t.Error("accepted an unknown option")
	}
	if _, err := parseTag(""); err == nil {
		t.Error("accepted an empty tag")
	}
}

func TestRegisterMeta(t *testing.T) {
	meta, ok := lookupMeta(reflect.TypeOf(testAuthor{}))
	if !ok {
		t.Fatal("testAuthor was not registered")
	}
	if meta.Table != "test_authors" {
		t.Errorf("table = %q", meta.Table)
	}
	if meta.AppLabel != "orm" {
		t.Errorf("app label = %q", meta.AppLabel)
	}
	if meta.PK[0].Column != "id" || !meta.PK[0].Auto {
		t.Errorf("primary key = %+v", meta.PK)
	}
	if len(meta.Fields) != 7 {
		t.Fatalf("fields = %d, want 7", len(meta.Fields))
	}
	age := meta.FieldFor("Age")
	if age == nil || !age.Null || age.Column != "age" {
		t.Errorf("Age = %+v", age)
	}
	active := meta.FieldFor("active")
	if active == nil || !active.HasDefault || active.Default != true {
		t.Errorf("Active default = %+v", active)
	}
	created := meta.FieldFor("Created")
	if created == nil || !created.AutoNowAdd {
		t.Errorf("Created = %+v", created)
	}
	if len(meta.Ordering) != 1 || meta.Ordering[0] != "-created" {
		t.Errorf("ordering = %v", meta.Ordering)
	}
}

func TestRegisterErrors(t *testing.T) {
	type noModel struct {
		Name string `foundry:"CharField,max_length=10"`
	}
	type untagged struct {
		Model
		Name string
	}
	type badType struct {
		Model
		Name int `foundry:"CharField,max_length=10"`
	}
	type noMaxLength struct {
		Model
		Name string `foundry:"CharField"`
	}
	type duplicate struct {
		Model
		A string `foundry:"CharField,max_length=10,column=x"`
		B string `foundry:"CharField,max_length=10,column=x"`
	}
	cases := []struct {
		name  string
		model any
	}{
		{"no model", noModel{}},
		{"untagged", untagged{}},
		{"bad go type", badType{}},
		{"missing max_length", noMaxLength{}},
		{"duplicate column", duplicate{}},
	}
	for _, tt := range cases {
		if _, err := buildMeta(reflect.TypeOf(tt.model)); err == nil {
			t.Errorf("%s: buildMeta succeeded, want error", tt.name)
		}
	}
}

func TestFieldOptions(t *testing.T) {
	meta, _ := lookupMeta(reflect.TypeOf(testDoc{}))
	if got := meta.FieldFor("Data"); got == nil || got.Type != JSONField {
		t.Fatalf("Data = %+v", got)
	}
	if got := meta.FieldFor("State"); got == nil || got.Column != "state_code" {
		t.Fatalf("State = %+v", got)
	}
	if got, _ := lookupMeta(reflect.TypeOf(testTagged{})); got.FieldFor("Skip") != nil {
		t.Fatal("field tagged with - was registered")
	}
}

func TestDefaultsMetadata(t *testing.T) {
	meta, _ := lookupMeta(reflect.TypeOf(testTagged{}))
	if got := meta.FieldFor("Age").Default; got != 18 {
		t.Errorf("Age default = %#v", got)
	}
	if got := meta.FieldFor("Active").Default; got != false {
		t.Errorf("Active default = %#v", got)
	}
}

// ---- condition building ----

func compileWhere(t *testing.T, meta *ModelMeta, expr query.Expr) (string, []any) {
	t.Helper()
	sql, args, err := query.Compile(testDialect{}, &query.Select{
		Columns: []query.SelectColumn{{Expr: query.Star{}}},
		From:    query.Table{Name: meta.Table},
		Where:   expr,
	})
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	return sql, args
}

func TestLookupSQL(t *testing.T) {
	meta, _ := lookupMeta(reflect.TypeOf(testAuthor{}))
	cases := []struct {
		lookup string
		value  any
		want   string
	}{
		{"name", "alice", `("name" = $1)`},
		{"name__iexact", "ALICE", `("name" ILIKE $1 ESCAPE '\')`},
		{"name__contains", "li", `("name" LIKE $1 ESCAPE '\')`},
		{"name__icontains", "LI", `("name" ILIKE $1 ESCAPE '\')`},
		{"name__startswith", "al", `("name" LIKE $1 ESCAPE '\')`},
		{"name__endswith", "ce", `("name" LIKE $1 ESCAPE '\')`},
		{"age__gt", 18, `("age" > $1)`},
		{"age__gte", 18, `("age" >= $1)`},
		{"age__lt", 18, `("age" < $1)`},
		{"age__lte", 18, `("age" <= $1)`},
		{"age__isnull", true, `("age" IS NULL)`},
		{"age__isnull", false, `("age" IS NOT NULL)`},
		{"name__regex", "^a", `("name" ~ $1)`},
		{"name__iregex", "^a", `("name" ~* $1)`},
		{"created__year", 2026, `(EXTRACT(YEAR FROM "created") = $1)`},
		{"created__month", 12, `(EXTRACT(MONTH FROM "created") = $1)`},
		{"created__day", 10, `(EXTRACT(DAY FROM "created") = $1)`},
		{"created__week_day", 5, `((EXTRACT(DOW FROM "created") + $1) = $2)`},
		{"created__date", "2026-12-10", `(CAST("created" AS date) = $1)`},
		{"created__time", "08:44:00", `(CAST("created" AS time) = $1)`},
	}
	for _, tt := range cases {
		t.Run(tt.lookup, func(t *testing.T) {
			expr, err := meta.buildCondition(tt.lookup, tt.value)
			if err != nil {
				t.Fatalf("buildCondition: %v", err)
			}
			sql, _ := compileWhere(t, meta, expr)
			if !strings.Contains(sql, tt.want) {
				t.Errorf("sql = %q, want it to contain %q", sql, tt.want)
			}
		})
	}
}

func TestLookupInAndRange(t *testing.T) {
	meta, _ := lookupMeta(reflect.TypeOf(testAuthor{}))
	expr, err := meta.buildCondition("id__in", []int64{1, 2, 3})
	if err != nil {
		t.Fatal(err)
	}
	sql, args := compileWhere(t, meta, expr)
	if !strings.Contains(sql, `"id" IN ($1, $2, $3)`) {
		t.Errorf("sql = %q", sql)
	}
	if len(args) != 3 {
		t.Errorf("args = %v", args)
	}

	expr, err = meta.buildCondition("age__range", [2]int{18, 30})
	if err != nil {
		t.Fatal(err)
	}
	sql, _ = compileWhere(t, meta, expr)
	if !strings.Contains(sql, `"age" BETWEEN $1 AND $2`) {
		t.Errorf("sql = %q", sql)
	}

	empty, _ := meta.buildCondition("id__in", []int64{})
	sql, _ = compileWhere(t, meta, empty)
	if !strings.Contains(sql, "1 = 0") {
		t.Errorf("empty IN sql = %q", sql)
	}
}

func TestLookupErrors(t *testing.T) {
	meta, _ := lookupMeta(reflect.TypeOf(testAuthor{}))
	for _, lookup := range []string{"missing", "missing__exact", "name__in", "name__bogus", "name__exact__x"} {
		var value any = 1
		if lookup == "name__in" {
			value = "not a slice"
		}
		if _, err := meta.buildCondition(lookup, value); err == nil {
			t.Errorf("buildCondition(%q) succeeded, want error", lookup)
		}
	}
}

func TestEscapeLike(t *testing.T) {
	if got, want := escapeLike(`50%_off\`), `50\%\_off\\`; got != want {
		t.Errorf("escapeLike = %q, want %q", got, want)
	}
}

// ---- queryset tests ----

func TestAllScansRows(t *testing.T) {
	fake := &fakeDB{rows: authorRows()}
	useFake(t, fake)
	ctx := context.Background()

	authors, err := Objects[testAuthor]().Filter("name", "alice").All(ctx)
	if err != nil {
		t.Fatalf("All: %v", err)
	}
	if len(authors) != 1 {
		t.Fatalf("authors = %d", len(authors))
	}
	got := authors[0]
	if got.ID != 1 || got.Name != "alice" || got.Age == nil || *got.Age != 30 || !got.Active {
		t.Fatalf("author = %+v", got)
	}
	if got.Created.IsZero() {
		t.Error("created was not scanned")
	}
	sql := fake.queries[0]
	if !strings.Contains(sql, `FROM "test_authors"`) || !strings.Contains(sql, `"name" = $1`) {
		t.Errorf("sql = %q", sql)
	}
	if !strings.Contains(sql, `ORDER BY "test_authors"."created" DESC`) {
		t.Errorf("default ordering missing: %q", sql)
	}
}

func TestAllScansNullAndJSON(t *testing.T) {
	fake := &fakeDB{rows: &fakeRows{
		columns: []string{"id", "data", "blob", "state_code"},
		data: [][]any{{
			int64(7), []byte(`{"kind":"report"}`), []byte{0x01, 0x02}, "open",
		}},
	}}
	useFake(t, fake)
	docs, err := Objects[testDoc]().All(context.Background())
	if err != nil {
		t.Fatalf("All: %v", err)
	}
	if len(docs) != 1 {
		t.Fatalf("docs = %d", len(docs))
	}
	doc := docs[0]
	if doc.ID != 7 || doc.Data["kind"] != "report" || len(doc.Blob) != 2 || doc.State != "open" {
		t.Fatalf("doc = %+v", doc)
	}
}

func TestQueryChainSQL(t *testing.T) {
	fake := &fakeDB{}
	useFake(t, fake)
	_, err := Objects[testAuthor]().
		Filter("age__gte", 18, "active", true).
		Exclude("name__icontains", "test").
		OrderBy("-name").
		Limit(10).
		Offset(5).
		All(context.Background())
	if err != nil {
		t.Fatalf("All: %v", err)
	}
	sql := fake.queries[0]
	for _, want := range []string{
		`WHERE (("test_authors"."age" >= $1) AND ("test_authors"."active" = $2) AND (NOT ("test_authors"."name" ILIKE $3 ESCAPE '\')))`,
		`ORDER BY "test_authors"."name" DESC`,
		"LIMIT 10",
		"OFFSET 5",
	} {
		if !strings.Contains(sql, want) {
			t.Errorf("sql missing %q:\n%s", want, sql)
		}
	}
	if len(fake.queried[0]) != 3 {
		t.Errorf("args = %v", fake.queried[0])
	}
}

func TestQAndOr(t *testing.T) {
	fake := &fakeDB{}
	useFake(t, fake)
	_, err := Objects[testAuthor]().FilterQ(
		Q("name", "a").Or(Q("name", "b")),
	).All(context.Background())
	if err != nil {
		t.Fatalf("All: %v", err)
	}
	sql := fake.queries[0]
	if !strings.Contains(sql, `(("test_authors"."name" = $1) OR ("test_authors"."name" = $2))`) {
		t.Errorf("sql = %q", sql)
	}

	fake2 := &fakeDB{}
	useFake(t, fake2)
	if _, err := Objects[testAuthor]().FilterQ(Q("active", true).Not()).All(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(fake2.queries[0], `(NOT ("test_authors"."active" = $1))`) {
		t.Errorf("sql = %q", fake2.queries[0])
	}
}

func TestGetSemantics(t *testing.T) {
	empty := &fakeDB{rows: &fakeRows{columns: []string{"id"}}}
	useFake(t, empty)
	if _, err := Objects[testAuthor]().Get(context.Background(), "id", 1); !errors.Is(err, errs.ErrDoesNotExist) {
		t.Fatalf("empty Get error = %v, want ErrDoesNotExist", err)
	}

	rows := authorRows()
	rows.data = append(rows.data, rows.data[0])
	multiple := &fakeDB{rows: rows}
	useFake(t, multiple)
	if _, err := Objects[testAuthor]().Get(context.Background(), "active", true); !errors.Is(err, errs.ErrMultipleObjects) {
		t.Fatalf("multiple Get error = %v, want ErrMultipleObjects", err)
	}
}

func TestFirstAndLast(t *testing.T) {
	fake := &fakeDB{rows: authorRows()}
	useFake(t, fake)
	first, err := Objects[testAuthor]().First(context.Background())
	if err != nil || first.ID != 1 {
		t.Fatalf("First = %+v, %v", first, err)
	}
	last, err := Objects[testAuthor]().Last(context.Background())
	if err != nil || last.ID != 1 {
		t.Fatalf("Last = %+v, %v", last, err)
	}
	// testAuthor has a default ordering of -created, so First respects it and
	// Last reverses it.
	if !strings.Contains(fake.queries[0], `ORDER BY "test_authors"."created" DESC`) {
		t.Errorf("First sql = %q", fake.queries[0])
	}
	if !strings.Contains(fake.queries[1], `ORDER BY "test_authors"."created" ASC`) {
		t.Errorf("Last sql = %q", fake.queries[1])
	}
}

func TestFirstAndLastWithoutOrdering(t *testing.T) {
	rows := &fakeRows{
		columns: []string{"id", "data", "blob", "state_code"},
		data:    [][]any{{int64(1), []byte(`{}`), []byte{}, "open"}},
	}
	fake := &fakeDB{rows: rows}
	useFake(t, fake)
	if _, err := Objects[testDoc]().First(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(fake.queries[0], `ORDER BY "orm_test_doc"."id" ASC`) {
		t.Errorf("First sql = %q", fake.queries[0])
	}
	if _, err := Objects[testDoc]().Last(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(fake.queries[1], `ORDER BY "orm_test_doc"."id" DESC`) {
		t.Errorf("Last sql = %q", fake.queries[1])
	}
}

func TestCountAndExists(t *testing.T) {
	countFake := &fakeDB{rows: &fakeRows{columns: []string{"count"}, data: [][]any{{int64(42)}}}}
	useFake(t, countFake)
	total, err := Objects[testAuthor]().Filter("active", true).Count(context.Background())
	if err != nil || total != 42 {
		t.Fatalf("Count = %d, %v", total, err)
	}
	if !strings.Contains(countFake.queries[0], "COUNT(*)") {
		t.Errorf("sql = %q", countFake.queries[0])
	}

	existsFake := &fakeDB{rows: &fakeRows{columns: []string{"?column?"}, data: [][]any{{int64(1)}}}}
	useFake(t, existsFake)
	exists, err := Objects[testAuthor]().Exists(context.Background())
	if err != nil || !exists {
		t.Fatalf("Exists = %v, %v", exists, err)
	}
	if !strings.Contains(existsFake.queries[0], "LIMIT 1") {
		t.Errorf("sql = %q", existsFake.queries[0])
	}
}

func TestValues(t *testing.T) {
	fake := &fakeDB{rows: &fakeRows{
		columns: []string{"id", "name"},
		data:    [][]any{{int64(1), "alice"}, {int64(2), "bob"}},
	}}
	useFake(t, fake)
	values, err := Objects[testAuthor]().Values(context.Background(), "ID", "Name")
	if err != nil {
		t.Fatalf("Values: %v", err)
	}
	if len(values) != 2 || values[1]["name"] != "bob" {
		t.Fatalf("values = %v", values)
	}
	list, err := Objects[testAuthor]().ValuesList(context.Background(), "ID", "Name")
	if err != nil || len(list) != 2 || list[0][1] != "alice" {
		t.Fatalf("ValuesList = %v, %v", list, err)
	}
}

func TestCreate(t *testing.T) {
	allocated := &fakeRows{columns: []string{"id"}, data: [][]any{{int64(99)}}}
	fake := &fakeDB{rows: allocated, emptyExists: true}
	useFake(t, fake)

	author := testAuthor{Name: "carol"}
	if err := Objects[testAuthor]().Create(context.Background(), &author); err != nil {
		t.Fatalf("Create: %v", err)
	}
	if author.ID != 99 {
		t.Errorf("ID = %d, want 99", author.ID)
	}
	if !author.Active {
		t.Error("default Active=true was not applied")
	}
	if author.Created.IsZero() || author.Updated.IsZero() {
		t.Error("auto timestamps were not applied")
	}
	sql := fake.queries[len(fake.queries)-1]
	if !strings.HasPrefix(sql, `INSERT INTO "test_authors"`) || !strings.Contains(sql, `RETURNING "id"`) {
		t.Errorf("sql = %q", sql)
	}
	args := fake.queried[len(fake.queried)-1]
	if args[0] != "carol" {
		t.Errorf("name arg = %v", args[0])
	}
	if args[2] != true {
		t.Errorf("active arg = %v", args[2])
	}
}

func TestCreateValidation(t *testing.T) {
	fake := &fakeDB{}
	useFake(t, fake)
	author := testAuthor{Name: strings.Repeat("x", 101)}
	err := Objects[testAuthor]().Create(context.Background(), &author)
	var validation *errs.ValidationError
	if !errors.As(err, &validation) {
		t.Fatalf("error = %v, want ValidationError", err)
	}
	if !validation.HasField("Name") {
		t.Errorf("field errors = %v", validation.FieldMessages())
	}
	if len(fake.queries) != 0 {
		t.Error("invalid model reached the database")
	}
}

func TestUpdateWithF(t *testing.T) {
	fake := &fakeDB{result: db.Result{RowsAffected: 2}}
	useFake(t, fake)
	affected, err := Objects[testAuthor]().Filter("active", true).
		Update(context.Background(), "age", F("age").Add(1), "name", "renamed")
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if affected != 2 {
		t.Errorf("affected = %d", affected)
	}
	sql := fake.execs[0]
	if !strings.Contains(sql, `SET "age" = ("age" + $1), "name" = $2`) {
		t.Errorf("sql = %q", sql)
	}
	if !strings.Contains(sql, `WHERE ("test_authors"."active" = $3)`) {
		t.Errorf("sql = %q", sql)
	}
}

func TestDelete(t *testing.T) {
	fake := &fakeDB{result: db.Result{RowsAffected: 3}}
	useFake(t, fake)
	affected, err := Objects[testAuthor]().Filter("active", false).Delete(context.Background())
	if err != nil || affected != 3 {
		t.Fatalf("Delete = %d, %v", affected, err)
	}
	if !strings.HasPrefix(fake.execs[0], `DELETE FROM "test_authors"`) {
		t.Errorf("sql = %q", fake.execs[0])
	}
}

func TestModelSaveFromHydratedRow(t *testing.T) {
	fake := &fakeDB{rows: authorRows(), result: db.Result{RowsAffected: 1}, emptyExists: true}
	useFake(t, fake)

	author, err := Objects[testAuthor]().Get(context.Background(), "id", 1)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	author.Bio = "updated"
	if err := author.Save(context.Background()); err != nil {
		t.Fatalf("Save: %v", err)
	}
	if len(fake.execs) != 1 {
		t.Fatalf("execs = %d, want 1", len(fake.execs))
	}
	if !strings.HasPrefix(fake.execs[0], `UPDATE "test_authors" SET`) {
		t.Errorf("sql = %q", fake.execs[0])
	}
}

func TestModelSaveWithoutMetadata(t *testing.T) {
	author := testAuthor{Name: "nobody"}
	author.ID = 3
	if err := author.Save(context.Background()); err == nil {
		t.Fatal("Save succeeded without metadata")
	}
}

func TestFreeSaveInsertsAndUpdates(t *testing.T) {
	allocated := &fakeRows{columns: []string{"id"}, data: [][]any{{int64(5)}}}
	fake := &fakeDB{rows: allocated, result: db.Result{RowsAffected: 1}, emptyExists: true}
	useFake(t, fake)

	author := testAuthor{Name: "dave"}
	if err := Save(context.Background(), &author); err != nil {
		t.Fatalf("Save insert: %v", err)
	}
	if author.ID != 5 {
		t.Fatalf("ID = %d", author.ID)
	}
	author.Name = "dave2"
	if err := Save(context.Background(), &author); err != nil {
		t.Fatalf("Save update: %v", err)
	}
	if len(fake.execs) != 1 {
		t.Fatalf("execs = %d", len(fake.execs))
	}
}

func TestSaveMissingRow(t *testing.T) {
	fake := &fakeDB{result: db.Result{RowsAffected: 0}, emptyExists: true}
	useFake(t, fake)
	author := testAuthor{Name: "ghost"}
	author.ID = 123
	if err := Save(context.Background(), &author); !errors.Is(err, errs.ErrDoesNotExist) {
		t.Fatalf("error = %v, want ErrDoesNotExist", err)
	}
}

func TestOnly(t *testing.T) {
	fake := &fakeDB{rows: &fakeRows{
		columns: []string{"id", "name"},
		data:    [][]any{{int64(1), "alice"}},
	}}
	useFake(t, fake)
	authors, err := Objects[testAuthor]().Only("Name").All(context.Background())
	if err != nil {
		t.Fatalf("Only: %v", err)
	}
	if authors[0].ID != 1 || authors[0].Name != "alice" || authors[0].Bio != "" {
		t.Fatalf("author = %+v", authors[0])
	}
	sql := fake.queries[0]
	if !strings.Contains(sql, `SELECT "test_authors"."id", "test_authors"."name" FROM`) {
		t.Errorf("sql = %q", sql)
	}
}

func TestOrderingErrors(t *testing.T) {
	fake := &fakeDB{}
	useFake(t, fake)
	if _, err := Objects[testAuthor]().OrderBy("missing").All(context.Background()); err == nil {
		t.Fatal("OrderBy accepted an unknown field")
	}
	if _, err := Objects[testAuthor]().Filter("name").All(context.Background()); err == nil {
		t.Fatal("Filter accepted an odd number of arguments")
	}
}
