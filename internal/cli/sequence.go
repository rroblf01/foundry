package cli

import (
	"context"
	"fmt"
	"strings"

	"github.com/rroblf01/foundry/v3/orm"
)

func init() {
	Register(Command{
		Name:    "sqlsequencereset",
		Usage:   "sqlsequencereset [app ...]",
		Summary: "Print SQL to reset database sequences after manual imports.",
		Run:     runSQLSequenceReset,
	})
}

func runSQLSequenceReset(ctx context.Context, env *Env, args []string) error {
	connection, err := orm.Connection(ctx, "default")
	if err != nil {
		return err
	}
	if connection.Dialect().Name() != "postgres" {
		fmt.Fprintln(env.Out, "sqlsequencereset is only supported on PostgreSQL.")
		return nil
	}
	selected := make(map[string]bool, len(args))
	for _, arg := range args {
		selected[strings.TrimSpace(arg)] = true
	}
	quote := connection.Dialect().QuoteIdent
	count := 0
	for _, model := range orm.Schema() {
		if len(selected) > 0 && !selected[model.AppLabel] {
			continue
		}
		if len(model.PrimaryKey) > 0 {
			continue
		}
		for _, field := range model.Fields {
			if !field.PrimaryKey || !field.Auto {
				continue
			}
			table := quote(model.Table)
			column := quote(field.Column)
			fmt.Fprintf(env.Out,
				"SELECT setval(pg_get_serial_sequence('%s', '%s'), COALESCE(MAX(%s), 1), MAX(%s) IS NOT NULL) FROM %s;\n",
				model.Table, field.Column, column, column, table)
			count++
		}
	}
	if count == 0 {
		fmt.Fprintln(env.Out, "No sequences found.")
	}
	return nil
}
