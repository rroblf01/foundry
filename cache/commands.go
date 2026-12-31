package cache

import (
	"context"
	"flag"
	"fmt"
	"strings"

	"github.com/rroblf01/foundry/v3/internal/cli"
	"github.com/rroblf01/foundry/v3/orm"
)

func init() {
	cli.Register(cli.Command{
		Name:    "createcachetable",
		Usage:   "createcachetable [--database=default] [--dry-run] [table ...]",
		Summary: "Create the tables used by the database cache backend.",
		Run:     runCreateCacheTable,
	})
}

// runCreateCacheTable creates the named tables, or the configured CacheTable
// when the database backend is selected. Existing tables are left untouched.
func runCreateCacheTable(ctx context.Context, env *cli.Env, args []string) error {
	flags := flag.NewFlagSet("createcachetable", flag.ContinueOnError)
	flags.SetOutput(env.Err)
	alias := flags.String("database", "default", "database alias")
	dryRun := flags.Bool("dry-run", false, "print the SQL without running it")
	if err := flags.Parse(args); err != nil {
		return err
	}
	tables := flags.Args()
	if len(tables) == 0 {
		if env.Settings == nil || !strings.EqualFold(strings.TrimSpace(env.Settings.CacheBackend), "database") {
			fmt.Fprintln(env.Out, `No database cache configured: set CacheBackend to "database" or name a table.`)
			return nil
		}
		tables = []string{env.Settings.CacheTable}
	}
	connection, err := orm.Connection(ctx, *alias)
	if err != nil {
		return err
	}
	for _, table := range tables {
		// Flags after a table name would otherwise become tables.
		if strings.TrimSpace(table) == "" || strings.HasPrefix(table, "-") {
			return fmt.Errorf("createcachetable: invalid table name %q; flags go before table names", table)
		}
		if *dryRun {
			fmt.Fprintln(env.Out, createTableSQL(connection.Dialect(), table)+";")
			continue
		}
		if _, err := NewDatabaseCache(ctx, connection, table); err != nil {
			return err
		}
		fmt.Fprintf(env.Out, "Cache table %s is ready.\n", table)
	}
	return nil
}
