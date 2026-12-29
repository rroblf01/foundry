package orm

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/rroblf01/foundry/v3/db/sqlite"
)

type nullablePerson struct {
	Model
	Name string  `foundry:"CharField,max_length=20"`
	Nick *string `foundry:"CharField,max_length=20,null"`
}

func TestExcludeKeepsNullRows(t *testing.T) {
	Register[nullablePerson]()
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "null.db"))
	if err != nil {
		t.Fatal(err)
	}
	restore := SetDatabase(connection)
	t.Cleanup(func() {
		_ = connection.Close()
		restore()
	})
	ctx := context.Background()
	if _, err := connection.Exec(ctx, `CREATE TABLE orm_nullable_person (id INTEGER PRIMARY KEY, name TEXT NOT NULL, nick TEXT)`); err != nil {
		t.Fatal(err)
	}
	bob, empty := "bob", ""
	for _, person := range []*nullablePerson{{Name: "a"}, {Name: "b", Nick: &bob}, {Name: "c", Nick: &empty}} {
		if err := Create(ctx, person); err != nil {
			t.Fatal(err)
		}
	}
	people := Objects[nullablePerson]()
	for label, tc := range map[string]struct {
		qs   *QuerySet[nullablePerson]
		want int64
	}{
		"exclude":        {people.Exclude("Nick", "bob"), 2},
		"exclude in":     {people.Exclude("Nick__in", []string{"bob", ""}), 1},
		"negated Q":      {people.FilterQ(Q("Nick", "bob").Not()), 2},
		"double filter":  {people.Exclude("Nick", "bob", "Name", "b"), 2},
		"exclude isnull": {people.Exclude("Nick__isnull", true), 2},
		"filter":         {people.Filter("Nick", "bob"), 1},
	} {
		if got, err := tc.qs.Count(ctx); err != nil || got != tc.want {
			t.Errorf("%s: count = %d, %v; want %d", label, got, err, tc.want)
		}
	}
	if _, err := people.Values(ctx, "Name__Other"); err == nil {
		t.Error("Values silently truncated a relation path")
	}
	if _, err := people.GroupBy("Nick__x").Annotate(ctx); err == nil {
		t.Error("GroupBy silently truncated a relation path")
	}
}
