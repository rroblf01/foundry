package orm

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/rroblf01/foundry/v3/db/sqlite"
)

func TestJSONNestedLookups(t *testing.T) {
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "json_lookup.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	restore := SetDatabase(connection)
	defer restore()
	ctx := context.Background()
	schema, err := SchemaFor[testDoc]()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := connection.Exec(ctx, `CREATE TABLE "`+schema.Table+`" (id INTEGER PRIMARY KEY, data TEXT, blob BLOB, state_code TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	docs := []testDoc{
		{
			Data: map[string]any{
				"name":   "alice",
				"nested": map[string]any{"age": 30},
				"tags":   []any{"a", "b"},
			},
			State: "one",
		},
		{
			Data:  map[string]any{"name": "bob"},
			State: "two",
		},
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
		{"Data__name__startswith", "bo", 1},
		{"Data__nested__age", "30", 1},
		{"Data__tags__0", "a", 1},
		{"Data__missing__isnull", true, 2},
		{"Data__name__in", []any{"alice", "carol"}, 1},
	}
	for _, test := range cases {
		count, err := Objects[testDoc]().Filter(test.lookup, test.value).Count(ctx)
		if err != nil {
			t.Fatalf("%s: %v", test.lookup, err)
		}
		if count != test.want {
			t.Errorf("%s = %d, want %d", test.lookup, count, test.want)
		}
	}
}
