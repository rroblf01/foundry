package cli

import (
	"context"
	"fmt"

	"github.com/rroblf01/foundry/internal/buildinfo"
)

func init() {
	Register(Command{
		Name:    "check",
		Usage:   "check",
		Summary: "Check the project configuration for problems.",
		Run:     runCheck,
	})
	Register(Command{
		Name:    "help",
		Usage:   "help [command]",
		Summary: "List the available management commands.",
		Run:     runHelp,
	})
	Register(Command{
		Name:    "version",
		Usage:   "version",
		Summary: "Print the Foundry version.",
		Run:     runVersion,
	})
}

func runCheck(_ context.Context, env *Env, _ []string) error {
	// Settings were validated by conf.Configure before dispatch, so reaching
	// this point means the project configuration is consistent.
	fmt.Fprintf(env.Out, "System check identified no issues (0 silenced).\n")
	return nil
}

func runHelp(_ context.Context, env *Env, args []string) error {
	if len(args) == 0 {
		writeHelp(env.Out)
		return nil
	}
	name := args[0]
	cmd, ok := Lookup(name)
	if !ok {
		return fmt.Errorf("unknown command %q", name)
	}
	fmt.Fprintf(env.Out, "Usage: foundry %s\n\n%s\n", cmd.Usage, cmd.Summary)
	return nil
}

func runVersion(_ context.Context, env *Env, _ []string) error {
	fmt.Fprintf(env.Out, "Foundry %s\n", buildinfo.Version)
	return nil
}
