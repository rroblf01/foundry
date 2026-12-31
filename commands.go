package foundry

import "github.com/rroblf01/foundry/v3/internal/cli"

// Command is a management command, like a Django management/commands module.
type Command = cli.Command

// CommandEnv carries the settings and standard streams of a running command.
type CommandEnv = cli.Env

// RegisterCommand adds a management command to "go run . <name>" and to the
// help output. Call it from an init function. It panics when the name is
// already taken or the command is incomplete.
func RegisterCommand(command Command) { cli.Register(command) }
