package migrations

import (
	"context"
	"io"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3/db/sqlite"
	"github.com/rroblf01/foundry/v3/internal/cli"
	"github.com/rroblf01/foundry/v3/orm"
)

type flushThing struct {
	orm.Model
	Name string `foundry:"CharField,max_length=10"`
}

func TestFlushDeletesRowsAfterConfirmation(t *testing.T) {
	orm.Register[flushThing]()
	ctx := context.Background()
	database, err := sqlite.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	defer orm.SetDatabase(database)()
	if _, err := database.Exec(ctx, `CREATE TABLE migrations_flush_thing (id INTEGER PRIMARY KEY, name TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	if err := orm.Create(ctx, &flushThing{Name: "a"}); err != nil {
		t.Fatal(err)
	}
	// A later migrate must still know what is applied.
	history := []*Migration{{App: "flushtest", Name: "0001_initial"}}
	if _, err := Apply(ctx, database, history); err != nil {
		t.Fatal(err)
	}
	defer func() {
		applied, err := Applied(ctx, database)
		if err != nil || !applied["flushtest.0001_initial"] {
			t.Errorf("history after flush = %v, %v", applied, err)
		}
	}()
	for _, test := range []struct {
		answer string
		left   int64
	}{{"no\n", 1}, {"yes\n", 0}} {
		env := &cli.Env{In: strings.NewReader(test.answer), Out: io.Discard, Err: io.Discard}
		if err := runFlush(ctx, env, nil); err != nil {
			t.Fatal(err)
		}
		count, err := orm.Objects[flushThing]().Count(ctx)
		if err != nil || count != test.left {
			t.Fatalf("answer %q: count = %d, %v", test.answer, count, err)
		}
	}
}
