// Package cli implements Foundry's management command registry and dispatch.
// It is the counterpart of Django's django.core.management.
//
// Commands live in command packages and register themselves during init:
//
//	func init() {
//		cli.Register(cli.Command{
//			Name:    "migrate",
//			Usage:   "migrate [app_label]",
//			Summary: "Apply database migrations.",
//			Run:     runMigrate,
//		})
//	}
package cli

import (
	"context"
	"fmt"
	"io"
	"sort"
	"sync"

	"github.com/rroblf01/foundry/v3/conf"
	"github.com/rroblf01/foundry/v3/internal/buildinfo"
)

// Env is the execution environment handed to every management command.
type Env struct {
	// Settings is the validated project configuration.
	Settings *conf.Settings

	// In, Out and Err are the standard streams. Out and Err are never nil
	// when the environment is built by Main.
	In  io.Reader
	Out io.Writer
	Err io.Writer
}

// RunFunc is the signature of a management command.
type RunFunc func(ctx context.Context, env *Env, args []string) error

// Command describes a management command.
type Command struct {
	// Name is the command name, for example "runserver".
	Name string

	// Usage is the argument summary shown in help output, for example
	// "runserver [addr:port]".
	Usage string

	// Summary is the one-line description shown in help output.
	Summary string

	// Run executes the command. Errors are printed by Main and turned into a
	// non-zero exit code.
	Run RunFunc
}

var (
	mu       sync.RWMutex
	registry = make(map[string]Command)
)

// Register adds a command to the global registry. It panics on duplicate
// names or incomplete definitions, because registration happens in init
// functions where programmer errors must surface immediately.
func Register(c Command) {
	if c.Name == "" {
		panic("cli: command without a name")
	}
	if c.Run == nil {
		panic("cli: command " + c.Name + " has no Run function")
	}
	mu.Lock()
	defer mu.Unlock()
	if _, exists := registry[c.Name]; exists {
		panic("cli: duplicate command " + c.Name)
	}
	registry[c.Name] = c
}

// Lookup returns the command registered with name.
func Lookup(name string) (Command, bool) {
	mu.RLock()
	defer mu.RUnlock()
	c, ok := registry[name]
	return c, ok
}

// All returns every registered command sorted by name.
func All() []Command {
	mu.RLock()
	defer mu.RUnlock()
	out := make([]Command, 0, len(registry))
	for _, c := range registry {
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// Main dispatches a management command and returns a process exit code: 0 on
// success, 1 on command failure and 2 on usage errors.
func Main(ctx context.Context, env *Env, args []string) int {
	if env == nil || env.Settings == nil {
		return 1
	}

	out := env.Out
	if out == nil {
		out = io.Discard
	}
	errOut := env.Err
	if errOut == nil {
		errOut = io.Discard
	}
	local := *env
	local.Out, local.Err = out, errOut
	env = &local

	if len(args) == 0 {
		args = []string{"help"}
	}

	name := args[0]
	switch name {
	case "-h", "--help":
		name = "help"
	case "-v", "--version":
		name = "version"
	}

	cmd, ok := Lookup(name)
	if !ok {
		fmt.Fprintf(errOut, "foundry: unknown command %q\n\n", name)
		writeHelp(errOut)
		return 2
	}
	if err := cmd.Run(ctx, env, args[1:]); err != nil {
		fmt.Fprintf(errOut, "foundry: %v\n", err)
		return 1
	}
	return 0
}

// helpColumn is the widest usage that keeps its summary on the same line.
const helpColumn = 40

func writeHelp(w io.Writer) {
	commands := All()
	width := 0
	for _, c := range commands {
		if len(c.Usage) > width && len(c.Usage) <= helpColumn {
			width = len(c.Usage)
		}
	}

	fmt.Fprintf(w, "Foundry %s\n\n", buildinfo.Version)
	fmt.Fprintln(w, "Usage: foundry <command> [arguments]")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "Available commands:")
	for _, c := range commands {
		if len(c.Usage) > helpColumn {
			// A long usage would push every summary off the screen.
			fmt.Fprintf(w, "  %s\n  %-*s  %s\n", c.Usage, width, "", c.Summary)
			continue
		}
		fmt.Fprintf(w, "  %-*s  %s\n", width, c.Usage, c.Summary)
	}
	fmt.Fprintln(w)
	fmt.Fprintln(w, `Run "foundry help <command>" for details on a command.`)
}
