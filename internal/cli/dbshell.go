//go:build !production

package cli

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"

	"github.com/rroblf01/foundry/v3/conf"
)

func init() {
	Register(Command{
		Name:    "dbshell",
		Usage:   "dbshell [--database=default]",
		Summary: "Open the database's interactive shell.",
		Run:     runDBShell,
	})
}

func runDBShell(ctx context.Context, env *Env, args []string) error {
	flags := flag.NewFlagSet("dbshell", flag.ContinueOnError)
	flags.SetOutput(env.Err)
	alias := flags.String("database", "default", "database alias")
	if err := flags.Parse(args); err != nil {
		return err
	}
	database, ok := env.Settings.Databases[*alias]
	if !ok {
		return fmt.Errorf("dbshell: database %q is not configured", *alias)
	}
	engine := strings.ToLower(strings.TrimSpace(database.Engine))
	var command *exec.Cmd
	switch engine {
	case conf.EngineSQLite, "sqlite3":
		path := database.Path
		if path == "" {
			path = database.Name
		}
		if path == "" {
			return fmt.Errorf("dbshell: SQLite database has no path")
		}
		command = exec.CommandContext(ctx, "sqlite3", path)
	case conf.EngineMySQL, "mariadb":
		host := database.Host
		if host == "" {
			host = "127.0.0.1"
		}
		port := database.Port
		if port == 0 {
			port = conf.DefaultMySQLPort
		}
		command = exec.CommandContext(ctx, "mysql",
			"-h", host, "-P", strconv.Itoa(port), "-u", database.User, database.Name)
		command.Env = append(os.Environ(), "MYSQL_PWD="+database.Password)
	case conf.EnginePostgres, "postgresql":
		host := database.Host
		if host == "" {
			host = "127.0.0.1"
		}
		port := database.Port
		if port == 0 {
			port = conf.DefaultPostgresPort
		}
		command = exec.CommandContext(ctx, "psql",
			"-h", host, "-p", strconv.Itoa(port), "-U", database.User, database.Name)
		command.Env = append(os.Environ(), "PGPASSWORD="+database.Password)
	default:
		return fmt.Errorf("dbshell: unsupported database engine %q", database.Engine)
	}
	command.Stdin = env.In
	command.Stdout = env.Out
	command.Stderr = env.Err
	if err := command.Run(); err != nil {
		return fmt.Errorf("dbshell: %w", err)
	}
	return nil
}
