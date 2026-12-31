package migrations

import (
	"context"
	"fmt"
	"strings"

	"github.com/rroblf01/foundry/v3/db"
	"github.com/rroblf01/foundry/v3/internal/cli"
	"github.com/rroblf01/foundry/v3/orm"
)

func init() {
	cli.Register(cli.Command{
		Name:    "sqlflush",
		Usage:   "sqlflush",
		Summary: "Print the SQL that \"flush\" would run.",
		Run:     runSQLFlush,
	})
}

func runSQLFlush(ctx context.Context, env *cli.Env, args []string) error {
	if len(args) > 0 {
		return fmt.Errorf("sqlflush: unknown argument %q", args[0])
	}
	connection, err := orm.Connection(ctx, "default")
	if err != nil {
		return err
	}
	for _, statement := range flushStatements(connection.Dialect(), flushTables()) {
		fmt.Fprintln(env.Out, statement+";")
	}
	return nil
}

// flushStatements lists the statements that empty tables. SQLite deletions
// follow the table list: "flush" retries those a foreign key rejects.
func flushStatements(dialect db.Dialect, tables []string) []string {
	if len(tables) == 0 {
		return nil
	}
	quoted := make([]string, len(tables))
	for i, table := range tables {
		quoted[i] = dialect.QuoteIdent(table)
	}
	if dialect.Name() == "postgres" {
		return []string{"TRUNCATE " + strings.Join(quoted, ", ") + " RESTART IDENTITY CASCADE"}
	}
	var statements []string
	for _, table := range quoted {
		statements = append(statements, "DELETE FROM "+table)
	}
	if dialect.Name() == "mysql" {
		statements = append(append([]string{"SET FOREIGN_KEY_CHECKS = 0"}, statements...), "SET FOREIGN_KEY_CHECKS = 1")
	}
	return statements
}
