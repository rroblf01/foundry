package postgres

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v3/db/postgres"
	"github.com/rroblf01/foundry/v3/internal/testenv"
	"github.com/rroblf01/foundry/v3/migrations"
	"github.com/rroblf01/foundry/v3/orm"
)

type fieldItem struct {
	orm.Model
	Tags  Array[string] `foundry:"ArrayField,base_type=text"`
	Attrs HStore        `foundry:"HStoreField"`
	Span  IntRange      `foundry:"RangeField,range_type=int4range"`
	When  DateTimeRange `foundry:"RangeField,range_type=tstzrange"`
}

func (fieldItem) Meta() orm.Meta {
	return orm.Meta{TableName: "postgres_field_items", Ordering: []string{"ID"}}
}

func init() { _ = orm.TryRegister[fieldItem]() }

func TestFieldValueTypes(t *testing.T) {
	store := HStore{"b": `two "quoted"`, "a": `one\back`}
	text, err := store.MarshalText()
	if err != nil || !strings.Contains(string(text), `"a"=>"one\\back"`) {
		t.Fatalf("hstore text = %q, %v", text, err)
	}
	var parsed HStore
	if err := parsed.SetDatabaseValue(string(text)); err != nil {
		t.Fatal(err)
	}
	if parsed["a"] != store["a"] || parsed["b"] != store["b"] {
		t.Fatalf("parsed = %+v", parsed)
	}
	value := IntRange{Lower: 1, Upper: 5, LowerInc: true}
	text, _ = value.MarshalText()
	if string(text) != "[1,5)" {
		t.Fatalf("range = %q", text)
	}
	var rangeValue IntRange
	if err := rangeValue.SetDatabaseValue("empty"); err != nil || !rangeValue.Empty {
		t.Fatalf("empty range = %+v, %v", rangeValue, err)
	}
	when := DateTimeRange{Lower: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), Upper: time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC), LowerInc: true}
	text, _ = when.MarshalText()
	var parsedWhen DateTimeRange
	if err := parsedWhen.SetDatabaseValue(string(text)); err != nil {
		t.Fatal(err)
	}
	if !parsedWhen.Lower.Equal(when.Lower) || parsedWhen.UpperInc {
		t.Fatalf("timestamp range = %+v", parsedWhen)
	}
}

func TestSchemaTypes(t *testing.T) {
	schema, err := orm.SchemaFor[fieldItem]()
	if err != nil {
		t.Fatal(err)
	}
	types := map[string]string{}
	for _, field := range schema.Fields {
		types[field.Name] = field.SQLType
	}
	if types["Tags"] != "text[]" || types["Attrs"] != "hstore" || types["Span"] != "int4range" || types["When"] != "tstzrange" {
		t.Fatalf("types = %+v", types)
	}
}

func TestPostgresFields(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		testenv.Skip(t, "TEST_DATABASE_URL", "set TEST_DATABASE_URL to run PostgreSQL field tests")
	}
	ctx := context.Background()
	pool, err := postgres.OpenDSN(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if _, err := pool.Exec(ctx, `CREATE EXTENSION IF NOT EXISTS hstore`); err != nil {
		testenv.Skip(t, "TEST_DATABASE_URL", "hstore extension is not available: %v", err)
	}
	restore := orm.SetDatabase(pool)
	defer restore()
	if _, err := pool.Exec(ctx, `DROP TABLE IF EXISTS postgres_field_items`); err != nil {
		t.Fatal(err)
	}
	schema, err := orm.SchemaFor[fieldItem]()
	if err != nil {
		t.Fatal(err)
	}
	operations := migrations.Detect([]orm.SchemaModel{schema}, migrations.NewState())
	migration := &migrations.Migration{App: fmt.Sprintf("postgres_fields_%d", time.Now().UnixNano()), Name: "0001_initial", Operations: operations}
	if _, err := migrations.Apply(ctx, pool, []*migrations.Migration{migration}); err != nil {
		t.Fatal(err)
	}
	item := &fieldItem{
		Tags:  Array[string]{"go", "postgres"},
		Attrs: HStore{"role": "admin", "team": "core"},
		Span:  IntRange{Lower: 1, Upper: 10, LowerInc: true},
		When:  DateTimeRange{Lower: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), Upper: time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC), LowerInc: true},
	}
	if err := orm.Create(ctx, item); err != nil {
		t.Fatal(err)
	}
	loaded, err := orm.Objects[fieldItem]().Get(ctx, "ID", item.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Tags) != 2 || loaded.Tags[0] != "go" || loaded.Attrs["role"] != "admin" {
		t.Fatalf("loaded = %+v", loaded)
	}
	if loaded.Span.Lower != 1 || loaded.Span.Upper != 10 || !loaded.Span.LowerInc || loaded.Span.UpperInc {
		t.Fatalf("range = %+v", loaded.Span)
	}
	if loaded.When.Lower.Year() != 2026 || loaded.When.Upper.Month() != time.February {
		t.Fatalf("time range = %+v", loaded.When)
	}
	count, err := orm.Objects[fieldItem]().ArrayContains("Tags", []string{"go"}).Count(ctx)
	if err != nil || count != 1 {
		t.Fatalf("array contains = %d, %v", count, err)
	}
	count, err = orm.Objects[fieldItem]().ArrayOverlap("Tags", []string{"rust", "postgres"}).Count(ctx)
	if err != nil || count != 1 {
		t.Fatalf("array overlap = %d, %v", count, err)
	}
	count, err = orm.Objects[fieldItem]().HStoreContains("Attrs", HStore{"team": "core"}).Count(ctx)
	if err != nil || count != 1 {
		t.Fatalf("hstore contains = %d, %v", count, err)
	}
	count, err = orm.Objects[fieldItem]().RangeContains("Span", IntRange{Lower: 5, Upper: 6, LowerInc: true}).Count(ctx)
	if err != nil || count != 1 {
		t.Fatalf("range contains = %d, %v", count, err)
	}
}
