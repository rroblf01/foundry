package migrations

import (
	"bytes"
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3/db/sqlite"
	"github.com/rroblf01/foundry/v3/internal/cli"
	"github.com/rroblf01/foundry/v3/orm"
)

func TestSQLFlushPrintsWithoutDeleting(t *testing.T) {
	_ = orm.TryRegister[flushThing]()
	database, err := sqlite.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	defer orm.SetDatabase(database)()
	var out, errOut bytes.Buffer
	env := &cli.Env{Out: &out, Err: &errOut}
	if err := runSQLFlush(context.Background(), env, nil); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), `DELETE FROM "migrations_flush_thing";`) || strings.Contains(out.String(), "foundry_migrations") {
		t.Fatalf("output = %s", out.String())
	}
	if err := runSQLFlush(context.Background(), env, []string{"--x"}); err == nil {
		t.Fatal("unknown argument accepted")
	}
}
