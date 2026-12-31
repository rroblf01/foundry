package cache

import (
	"bytes"
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3/conf"
	"github.com/rroblf01/foundry/v3/db/sqlite"
	"github.com/rroblf01/foundry/v3/internal/cli"
	"github.com/rroblf01/foundry/v3/orm"
)

func TestCreateCacheTableCommand(t *testing.T) {
	ctx := context.Background()
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "cache.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = connection.Close() }()
	defer orm.SetDatabase(connection)()
	command, ok := cli.Lookup("createcachetable")
	if !ok {
		t.Fatal("createcachetable is not registered")
	}
	run := func(settings *conf.Settings, args ...string) (string, error) {
		var out bytes.Buffer
		err := command.Run(ctx, &cli.Env{Settings: settings, Out: &out, Err: &out}, args)
		return out.String(), err
	}
	exists := func(table string) bool {
		_, err := connection.Exec(ctx, "DELETE FROM "+table)
		return err == nil
	}
	settings := &conf.Settings{CacheBackend: "database", CacheTable: "my_cache"}
	out, err := run(settings, "--dry-run")
	if err != nil || !strings.Contains(out, `CREATE TABLE IF NOT EXISTS "my_cache"`) || exists("my_cache") {
		t.Fatalf("dry run = %q, %v", out, err)
	}
	for range 2 { // running it again is harmless
		if out, err := run(settings); err != nil || !exists("my_cache") {
			t.Fatalf("run = %q, %v", out, err)
		}
	}
	if _, err := run(&conf.Settings{}, "other_cache"); err != nil || !exists("other_cache") {
		t.Fatalf("named table: %v", err)
	}
	if out, err := run(&conf.Settings{CacheBackend: "locmem"}); err != nil || !strings.Contains(out, "No database cache") {
		t.Fatalf("locmem = %q, %v", out, err)
	}
	if _, err := run(settings, "x", "--dry-run"); err == nil {
		t.Fatal("a flag was taken for a table name")
	}
}
