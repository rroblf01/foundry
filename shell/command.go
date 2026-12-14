package shell

import (
	"context"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/rroblf01/foundry/v2/internal/buildinfo"
	"github.com/rroblf01/foundry/v2/internal/cli"
	"github.com/rroblf01/foundry/v2/orm"
)

func init() {
	cli.Register(cli.Command{
		Name:    "shell",
		Usage:   "shell [-c line]",
		Summary: "Open an interactive Foundry shell with the models preloaded.",
		Run:     runShell,
	})
}

func runShell(ctx context.Context, env *cli.Env, args []string) error {
	flags := flag.NewFlagSet("shell", flag.ContinueOnError)
	flags.SetOutput(env.Err)
	command := flags.String("command", "", "evaluate one line and exit")
	short := flags.String("c", "", "evaluate one line and exit")
	if err := flags.Parse(args); err != nil {
		return err
	}
	line := *command
	if line == "" {
		line = *short
	}
	historyPath := os.Getenv("FOUNDRY_SHELL_HISTORY")
	if historyPath == "" {
		if home, err := os.UserHomeDir(); err == nil {
			historyPath = filepath.Join(home, ".foundry_shell_history")
		}
	}
	instance := New(Options{
		In:          env.In,
		Out:         env.Out,
		Err:         env.Err,
		HistoryPath: historyPath,
	})
	if line != "" {
		return instance.Run(line)
	}
	if env.In == nil {
		return fmt.Errorf("shell: standard input is not available")
	}
	banner := fmt.Sprintf("Foundry %s — %d model(s) loaded", buildinfo.Version, len(orm.Operations()))
	return instance.Loop(banner)
}
