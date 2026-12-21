//go:build !production

package cli

import (
	"context"
	"fmt"
	"os/exec"
)

func init() {
	Register(Command{
		Name:    "test",
		Usage:   "test [go test flags] [packages]",
		Summary: "Run the project's Go tests.",
		Run:     runTest,
	})
}

func runTest(ctx context.Context, env *Env, args []string) error {
	if len(args) == 0 {
		args = []string{"./..."}
	}
	command := exec.CommandContext(ctx, "go", append([]string{"test"}, args...)...)
	command.Stdin = env.In
	command.Stdout = env.Out
	command.Stderr = env.Err
	if err := command.Run(); err != nil {
		return fmt.Errorf("test: %w", err)
	}
	return nil
}
