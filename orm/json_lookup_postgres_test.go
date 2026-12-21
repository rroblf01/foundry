package orm

import (
	"context"
	"os"
	"testing"

	"github.com/rroblf01/foundry/v3/db/postgres"
	"github.com/rroblf01/foundry/v3/internal/testenv"
)

type jsonLookupDoc struct {
	Model
	Data  map[string]any `foundry:"JSONField,null"`
	State string         `foundry:"CharField,max_length=20"`
}

func (jsonLookupDoc) Meta() Meta { return Meta{TableName: "orm_json_lookup_docs"} }

func TestJSONNestedLookupsPostgres(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		testenv.Skip(t, "TEST_DATABASE_URL", "set TEST_DATABASE_URL to run PostgreSQL tests")
	}
	ctx := context.Background()
	pool, err := postgres.OpenDSN(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	restore := SetDatabase(pool)
	defer restore()
	_ = TryRegister[jsonLookupDoc]()
	if _, err := pool.Exec(ctx, `DROP TABLE IF EXISTS orm_json_lookup_docs`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `CREATE TABLE orm_json_lookup_docs (id BIGSERIAL PRIMARY KEY, data JSONB, state TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	defer pool.Exec(context.Background(), `DROP TABLE IF EXISTS orm_json_lookup_docs`)
	docs := []jsonLookupDoc{
		{Data: map[string]any{"name": "alice", "nested": map[string]any{"age": 30}, "tags": []any{"a", "b"}}, State: "one"},
		{Data: map[string]any{"name": "bob"}, State: "two"},
	}
	for i := range docs {
		if err := Create(ctx, &docs[i]); err != nil {
			t.Fatal(err)
		}
	}
	cases := []struct {
		lookup string
		value  any
		want   int64
	}{
		{"Data__name", "alice", 1},
		{"Data__name__contains", "lic", 1},
		{"Data__nested__age", "30", 1},
		{"Data__tags__0", "a", 1},
		{"Data__missing__isnull", true, 2},
	}
	for _, test := range cases {
		count, err := Objects[jsonLookupDoc]().Filter(test.lookup, test.value).Count(ctx)
		if err != nil {
			t.Fatalf("%s: %v", test.lookup, err)
		}
		if count != test.want {
			t.Errorf("%s = %d, want %d", test.lookup, count, test.want)
		}
	}
}
