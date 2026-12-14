package admin

import (
	"context"
	"flag"

	"github.com/rroblf01/foundry/v2/internal/cli"
	"github.com/rroblf01/foundry/v2/orm"
)

func init() {
	cli.Register(cli.Command{
		Name:    "installadmin",
		Usage:   "installadmin",
		Summary: "Create the admin history table for the default database.",
		Run:     runInstallAdmin,
	})
}

func runInstallAdmin(ctx context.Context, env *cli.Env, args []string) error {
	flags := flag.NewFlagSet("installadmin", flag.ContinueOnError)
	flags.SetOutput(env.Err)
	if err := flags.Parse(args); err != nil {
		return err
	}
	connection, err := orm.Connection(ctx, "default")
	if err != nil {
		return err
	}
	return Install(ctx, connection)
}
