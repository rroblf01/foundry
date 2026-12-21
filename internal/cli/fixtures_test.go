package cli

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3/conf"
	"github.com/rroblf01/foundry/v3/db/sqlite"
	"github.com/rroblf01/foundry/v3/orm"
)

type cliFixtureItem struct {
	orm.Model
	Name string `foundry:"CharField,max_length=100"`
}

func (cliFixtureItem) Meta() orm.Meta { return orm.Meta{TableName: "cli_fixture_items"} }

func init() { _ = orm.TryRegister[cliFixtureItem]() }

func TestDumpDataAndLoadDataCommands(t *testing.T) {
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "cli_fixtures.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { connection.Close() })
	restore := orm.SetDatabase(connection)
	t.Cleanup(restore)
	ctx := context.Background()
	if _, err := connection.Exec(ctx, `CREATE TABLE cli_fixture_items (id INTEGER PRIMARY KEY, name TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	item := &cliFixtureItem{Name: "fixture item"}
	if err := orm.Create(ctx, item); err != nil {
		t.Fatal(err)
	}

	var out, errOut bytes.Buffer
	env := &Env{Settings: &conf.Settings{}, Out: &out, Err: &errOut}
	if code := Main(ctx, env, []string{"dumpdata", "--indent=2"}); code != 0 {
		t.Fatalf("dumpdata = %d: %s", code, errOut.String())
	}
	if !strings.Contains(out.String(), `"model": "cli.cliFixtureItem"`) || !strings.Contains(out.String(), "fixture item") {
		t.Fatalf("dump output = %q", out.String())
	}

	if _, err := orm.Objects[cliFixtureItem]().Filter("ID", item.ID).Delete(ctx); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "fixture.json")
	if err := os.WriteFile(file, out.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if code := Main(ctx, env, []string{"loaddata", file}); code != 0 {
		t.Fatalf("loaddata = %d: %s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "Installed 1 object(s)") {
		t.Fatalf("load output = %q", out.String())
	}
	loaded, err := orm.Objects[cliFixtureItem]().Filter("ID", item.ID).First(ctx)
	if err != nil || loaded.Name != "fixture item" {
		t.Fatalf("loaded = %+v, %v", loaded, err)
	}

	for _, format := range []string{"xml", "yaml"} {
		t.Run(format, func(t *testing.T) {
			out.Reset()
			if code := Main(ctx, env, []string{"dumpdata", "--format=" + format}); code != 0 {
				t.Fatalf("dumpdata --format=%s = %d: %s", format, code, errOut.String())
			}
			if _, err := orm.Objects[cliFixtureItem]().Filter("ID", item.ID).Delete(ctx); err != nil {
				t.Fatal(err)
			}
			file := filepath.Join(t.TempDir(), "fixture."+format)
			if err := os.WriteFile(file, out.Bytes(), 0o644); err != nil {
				t.Fatal(err)
			}
			out.Reset()
			if code := Main(ctx, env, []string{"loaddata", file}); code != 0 {
				t.Fatalf("loaddata %s = %d: %s", format, code, errOut.String())
			}
			loaded, err := orm.Objects[cliFixtureItem]().Filter("ID", item.ID).First(ctx)
			if err != nil || loaded.Name != "fixture item" {
				t.Fatalf("loaded %s = %+v, %v", format, loaded, err)
			}
		})
	}
}
