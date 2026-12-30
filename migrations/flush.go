package migrations

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/rroblf01/foundry/v3/db"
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
	} else if dialect.Name() == "mysql" {
		if err := flushWithoutForeignKeys(ctx, connection, existing); err != nil {
			return err
		}
	} else if err := deleteRows(ctx, connection, dialect, existing); err != nil {
		// Rows that reference each other in a cycle admit no order either;
		// cutting the optional links breaks it.
		clearOptionalReferences(ctx, connection, dialect, existing)
		if err := deleteRows(ctx, connection, dialect, existing); err != nil {
			return err
		}
	}
	fmt.Fprintf(env.Out, "Flushed %d table(s).\n", len(existing))
	return runPostMigrate(ctx, connection)
}

// deleteRows empties the tables. Foreign keys impose an order, so what failed
// is retried until nothing moves.
func deleteRows(ctx context.Context, connection db.Querier, dialect db.Dialect, tables []string) error {
	for pending := tables; len(pending) > 0; {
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
	return nil
}

// flushWithoutForeignKeys empties MySQL tables with the checks off, as Django
// does: InnoDB checks row by row, so self references and cycles admit no order.
// A transaction keeps every statement on the connection that has them off.
func flushWithoutForeignKeys(ctx context.Context, connection db.DB, tables []string) (err error) {
	tx, err := connection.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, tx.Rollback(ctx))
		}
	}()
	if _, err = tx.Exec(ctx, "SET FOREIGN_KEY_CHECKS = 0"); err != nil {
		return err
	}
	deleteErr := deleteRows(ctx, tx, connection.Dialect(), tables)
	// The setting belongs to the pooled connection and survives a rollback.
	if _, err = tx.Exec(context.WithoutCancel(ctx), "SET FOREIGN_KEY_CHECKS = 1"); err != nil {
		return errors.Join(deleteErr, err)
	}
	if deleteErr != nil {
		return deleteErr
	}
	return tx.Commit(ctx)
}

// clearOptionalReferences sets the nullable foreign keys of the tables to NULL.
// Failures are left for the following deletion to report.
func clearOptionalReferences(ctx context.Context, connection db.Querier, dialect db.Dialect, tables []string) {
	for _, model := range orm.Schema() {
		if !slices.Contains(tables, model.Table) {
			continue
		}
		for _, field := range model.Fields {
			if field.TargetTable != "" && field.Null && !field.PrimaryKey {
				_, _ = connection.Exec(ctx, "UPDATE "+dialect.QuoteIdent(model.Table)+" SET "+dialect.QuoteIdent(field.Column)+" = NULL")
			}
		}
	}
}
