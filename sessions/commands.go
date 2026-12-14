package sessions

import (
	"context"
	"fmt"

	"github.com/rroblf01/foundry/v2/internal/cli"
	"github.com/rroblf01/foundry/v2/orm"
)

func init() {
	cli.Register(cli.Command{
		Name:    "clearsessions",
		Usage:   "clearsessions",
		Summary: "Delete expired database sessions.",
		Run:     runClearSessions,
	})
}

func runClearSessions(ctx context.Context, env *cli.Env, _ []string) error {
	connection, err := orm.Connection(ctx, "default")
	if err != nil {
		return err
	}
	store, err := NewDBStore(ctx, connection)
	if err != nil {
		return err
	}
	count, err := store.DeleteExpired(ctx)
	if err != nil {
		return err
	}
	fmt.Fprintf(env.Out, "Deleted %d expired session(s).\n", count)
	return nil
}
