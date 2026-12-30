package migrations

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/rroblf01/foundry/v3/internal/cli"
	"github.com/rroblf01/foundry/v3/orm"
)

func init() {
	cli.Register(cli.Command{
		Name:    "flush",
		Usage:   "flush [--no-input]",
		Summary: "Delete all rows of the installed models, keeping the schema.",
		Run:     runFlush,
	})
}

// flushTables lists the tables of managed models, join tables included.
func flushTables() []string {
	var tables []string
	for _, model := range orm.Schema() {
		// The migration history describes the schema, which stays.
		if model.Unmanaged || model.Table == "" || model.Table == "foundry_migrations" || model.Table == "foundry_migration_lock" {
			continue
		}
		tables = append(tables, model.Table)
		for _, relation := range model.ManyToMany {
			if relation.Through != "" {
				tables = append(tables, relation.Through)
			}
		}
	}
	sort.Strings(tables)
	return slices.Compact(tables)
}

func runFlush(ctx context.Context, env *cli.Env, args []string) error {
	noInput := false
	for _, arg := range args {
		if arg != "--no-input" && arg != "--noinput" {
			return fmt.Errorf("flush: unknown argument %q", arg)
		}
		noInput = true
	}
	connection, err := orm.Connection(ctx, "default")
	if err != nil {
		return err
	}
	if !noInput {
		fmt.Fprint(env.Out, "This deletes ALL data in the database. Type \"yes\" to continue: ")
		if env.In == nil || strings.TrimSpace(readLine(env.In)) != "yes" {
			fmt.Fprintln(env.Out, "Flush cancelled.")
			return nil
		}
	}
	dialect := connection.Dialect()
	tables := flushTables()
	// Tables that were never migrated are skipped.
	existing := tables[:0]
	for _, table := range tables {
		rows, err := connection.Query(ctx, "SELECT 1 FROM "+dialect.QuoteIdent(table)+" LIMIT 1")
		if err != nil {
			continue
		}
		if err := rows.Close(); err != nil {
			return err
		}
		existing = append(existing, table)
	}
	if dialect.Name() == "postgres" && len(existing) > 0 {
		quoted := make([]string, len(existing))
		for i, table := range existing {
			quoted[i] = dialect.QuoteIdent(table)
		}
		if _, err := connection.Exec(ctx, "TRUNCATE "+strings.Join(quoted, ", ")+" RESTART IDENTITY CASCADE"); err != nil {
			return err
		}
	} else {
		// Foreign keys impose an order: retry what failed until nothing moves.
		for pending := existing; len(pending) > 0; {
			var failed []string
			var lastErr error
			for _, table := range pending {
				if _, err := connection.Exec(ctx, "DELETE FROM "+dialect.QuoteIdent(table)); err != nil {
					failed, lastErr = append(failed, table), err
				}
			}
			if len(failed) == len(pending) {
				return fmt.Errorf("flush %s: %w", strings.Join(failed, ", "), lastErr)
			}
			pending = failed
		}
	}
	fmt.Fprintf(env.Out, "Flushed %d table(s).\n", len(existing))
	return runPostMigrate(ctx, connection)
}
