package migrations

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/rroblf01/foundry/apps"
	"github.com/rroblf01/foundry/internal/cli"
	"github.com/rroblf01/foundry/orm"
)

func init() {
	cli.Register(cli.Command{
		Name:    "makemigrations",
		Usage:   "makemigrations [app ...]",
		Summary: "Create migration files from model changes.",
		Run:     runMakeMigrations,
	})
	cli.Register(cli.Command{
		Name:    "migrate",
		Usage:   "migrate [app]",
		Summary: "Apply pending database migrations.",
		Run:     runMigrate,
	})
	cli.Register(cli.Command{
		Name:    "showmigrations",
		Usage:   "showmigrations [app]",
		Summary: "List migrations and whether they are applied.",
		Run:     runShowMigrations,
	})
	cli.Register(cli.Command{
		Name:    "sqlmigrate",
		Usage:   "sqlmigrate <app> <name>",
		Summary: "Print the SQL of a migration without applying it.",
		Run:     runSQLMigrate,
	})
}

func runMakeMigrations(ctx context.Context, env *cli.Env, args []string) error {
	targets, err := resolveApps(args)
	if err != nil {
		return err
	}
	if len(targets) == 0 {
		return fmt.Errorf("no applications installed")
	}
	current := orm.Schema()
	created := 0
	for _, app := range targets {
		if app.Path == "" {
			return fmt.Errorf("app %q has no Path in its AppConfig; set it to generate migrations", app.Name)
		}
		var models []orm.SchemaModel
		for _, model := range current {
			if model.AppLabel == app.Label {
				models = append(models, model)
			}
		}
		state, err := StateFrom(ForApp(app.Label))
		if err != nil {
			return err
		}
		operations := Detect(models, state)
		if len(operations) == 0 {
			fmt.Fprintf(env.Out, "No changes detected in %s\n", app.Label)
			continue
		}
		name := NextName(app.Label)
		source, err := Generate(app.Label, name, operations)
		if err != nil {
			return err
		}
		path, err := WriteFile(app.Path, name+".go", source)
		if err != nil {
			return err
		}
		fmt.Fprintf(env.Out, "Created %s\n", path)
		created++
	}
	if created == 0 {
		fmt.Fprintln(env.Out, "No changes detected.")
	}
	return nil
}

func runMigrate(ctx context.Context, env *cli.Env, _ []string) error {
	connection, err := orm.Connection(ctx, "default")
	if err != nil {
		return err
	}
	newly, err := Apply(ctx, connection, All())
	if err != nil {
		return err
	}
	if len(newly) == 0 {
		fmt.Fprintln(env.Out, "No migrations to apply.")
		return nil
	}
	for _, name := range newly {
		fmt.Fprintf(env.Out, "Applied %s\n", name)
	}
	return nil
}

func runShowMigrations(ctx context.Context, env *cli.Env, args []string) error {
	connection, err := orm.Connection(ctx, "default")
	if err != nil {
		return err
	}
	if err := ensureRecorder(ctx, connection); err != nil {
		return err
	}
	applied, err := Applied(ctx, connection)
	if err != nil {
		return err
	}
	filter := ""
	if len(args) > 0 {
		filter = args[0]
	}
	currentApp := ""
	for _, migration := range All() {
		if filter != "" && migration.App != filter {
			continue
		}
		if migration.App != currentApp {
			currentApp = migration.App
			fmt.Fprintln(env.Out, currentApp)
		}
		mark := "[ ]"
		if applied[migrationKey(migration.App, migration.Name)] {
			mark = "[X]"
		}
		fmt.Fprintf(env.Out, " %s %s\n", mark, migration.Name)
	}
	return nil
}

func runSQLMigrate(ctx context.Context, env *cli.Env, args []string) error {
	if len(args) != 2 {
		return fmt.Errorf("usage: sqlmigrate <app> <name>")
	}
	var target *Migration
	for _, migration := range All() {
		if migration.App == args[0] && migration.Name == args[1] {
			target = migration
			break
		}
	}
	if target == nil {
		return fmt.Errorf("migration %s.%s not found", args[0], args[1])
	}
	connection, err := orm.Connection(ctx, "default")
	if err != nil {
		return err
	}
	statements, err := Preview(connection, target)
	if err != nil {
		return err
	}
	for _, statement := range statements {
		fmt.Fprintln(env.Out, statement)
	}
	return nil
}

func resolveApps(args []string) ([]apps.Config, error) {
	if len(args) == 0 {
		registered := apps.All()
		sort.Slice(registered, func(i, j int) bool { return registered[i].Label < registered[j].Label })
		return registered, nil
	}
	var out []apps.Config
	for _, arg := range args {
		arg = strings.TrimSpace(arg)
		if app, ok := apps.ByName(arg); ok {
			out = append(out, app)
			continue
		}
		if app, ok := apps.Get(arg); ok {
			out = append(out, app)
			continue
		}
		return nil, fmt.Errorf("unknown application %q", arg)
	}
	return out, nil
}
