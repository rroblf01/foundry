package migrations

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/rroblf01/foundry/v3/apps"
	"github.com/rroblf01/foundry/v3/internal/cli"
	"github.com/rroblf01/foundry/v3/orm"
)

func init() {
	cli.Register(cli.Command{
		Name:    "makemigrations",
		Usage:   "makemigrations [app ...] [--rename Model.old:new] [--no-input]",
		Summary: "Create migration files from model changes.",
		Run:     runMakeMigrations,
	})
	cli.Register(cli.Command{
		Name:    "migrate",
		Usage:   "migrate [app] [migration|zero] [--fake] [--lock-timeout=5s] [--statement-timeout=30s]",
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
		Name:    "optimizemigration",
		Usage:   "optimizemigration <app> <name> [--check]",
		Summary: "Optimize the operations of one migration in place.",
		Run:     runOptimizeMigration,
	})
	cli.Register(cli.Command{
		Name:    "sqlmigrate",
		Usage:   "sqlmigrate <app> <name>",
		Summary: "Print the SQL of a migration without applying it.",
		Run:     runSQLMigrate,
	})
}

type makeMigrationsPlan struct {
	app          apps.Config
	mode         string
	operations   []Operation
	dependencies []Dependency
	name         string
	replaces     []string
}

func runMakeMigrations(ctx context.Context, env *cli.Env, args []string) error {
	options, err := parseMakeMigrations(args)
	if err != nil {
		return err
	}
	selected, err := resolveApps(options.apps)
	if err != nil {
		return err
	}
	if len(selected) == 0 {
		return fmt.Errorf("no applications installed")
	}
	current := orm.Schema()
	tableApps := make(map[string]string, len(current))
	for _, model := range current {
		if model.Table != "" && model.AppLabel != "" {
			tableApps[model.Table] = model.AppLabel
		}
	}

	var plans []makeMigrationsPlan
	plannedNames := make(map[string]string, len(selected))
	for _, app := range selected {
		if app.Path == "" {
			return fmt.Errorf("app %q has no Path in its AppConfig; set it to generate migrations", app.Name)
		}
		plan := makeMigrationsPlan{app: app, mode: "changes"}
		switch {
		case options.empty:
			plan.mode = "empty"
			if options.runPython {
				plan.mode = "runpython"
			}
		case options.merge:
			plan.mode = "merge"
			leaves := LeafMigrations(app.Label)
			if len(leaves) <= 1 {
				fmt.Fprintf(env.Out, "No conflicts detected in %s\n", app.Label)
				continue
			}
			for _, leaf := range leaves {
				plan.dependencies = append(plan.dependencies, Dependency{App: app.Label, Name: leaf.Name})
			}
		case options.squash:
			plan.mode = "squash"
			plan.operations = SquashOperationsWith(app.Label, !options.noOptimize)
			if len(plan.operations) == 0 {
				fmt.Fprintf(env.Out, "No migrations to squash in %s\n", app.Label)
				continue
			}
		default:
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
			renames, state, err := confirmRenames(env, options, models, state)
			if err != nil {
				return err
			}
			plan.operations = append(renames, Detect(models, state)...)
			if len(plan.operations) == 0 {
				fmt.Fprintf(env.Out, "No changes detected in %s\n", app.Label)
				continue
			}
		}
		if plan.mode == "changes" || plan.mode == "empty" || plan.mode == "runpython" {
			for _, leaf := range LeafMigrations(app.Label) {
				plan.dependencies = append(plan.dependencies, Dependency{App: app.Label, Name: leaf.Name})
			}
		}
		plan.name = NextNameWithSuffix(app.Label, options.name)
		if plan.mode == "merge" && options.name == "" {
			plan.name = NextNameWithSuffix(app.Label, "merge")
		}
		if plan.mode == "squash" && options.name == "" {
			plan.name = NextNameWithSuffix(app.Label, "squashed")
		}
		if options.runPython && options.name == "" {
			plan.name = NextNameWithSuffix(app.Label, "runpython")
		}
		if plan.mode == "squash" {
			for _, migration := range ForApp(app.Label) {
				plan.replaces = append(plan.replaces, migrationKey(migration.App, migration.Name))
			}
		}
		plans = append(plans, plan)
		plannedNames[app.Label] = plan.name
	}

	for i := range plans {
		plans[i].dependencies = appendUniqueDependencies(
			plans[i].dependencies,
			inferCrossAppDependencies(plans[i].app.Label, plans[i].operations, tableApps, plannedNames),
		)
	}

	created := 0
	pending := 0
	for _, plan := range plans {
		var source []byte
		var err error
		switch plan.mode {
		case "runpython":
			source, err = GenerateRunPythonStub(plan.app.Label, plan.name, plan.dependencies...)
		case "squash":
			source, err = GenerateSquashedWithDependencies(plan.app.Label, plan.name, plan.replaces, plan.operations, plan.dependencies)
		default:
			source, err = GenerateWithDependencies(plan.app.Label, plan.name, plan.operations, plan.dependencies)
		}
		if err != nil {
			return err
		}
		path := filepath.Join(plan.app.Path, "migrations", plan.name+".go")
		if options.check {
			pending++
			continue
		}
		path, err = WriteFile(plan.app.Path, plan.name+".go", source)
		if err != nil {
			return err
		}
		fmt.Fprintf(env.Out, "Created %s\n", path)
		created++
	}
	if options.check {
		if pending == 0 {
			fmt.Fprintln(env.Out, "No changes detected.")
			return nil
		}
		return fmt.Errorf("migrations: %d migration(s) are pending; run makemigrations", pending)
	}
	if created == 0 {
		fmt.Fprintln(env.Out, "No changes detected.")
	}
	return nil
}

type makeMigrationsOptions struct {
	apps       []string
	empty      bool
	runPython  bool
	merge      bool
	squash     bool
	noOptimize bool
	check      bool
	noInput    bool
	renames    []string
	name       string
}

func parseMakeMigrations(args []string) (makeMigrationsOptions, error) {
	var options makeMigrationsOptions
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--empty":
			options.empty = true
		case arg == "--run-python":
			options.runPython = true
		case arg == "--merge":
			options.merge = true
		case arg == "--squash":
			options.squash = true
		case arg == "--no-optimize":
			options.noOptimize = true
		case arg == "--check":
			options.check = true
		case arg == "--no-input" || arg == "--noinput":
			options.noInput = true
		case arg == "--rename":
			if i+1 >= len(args) {
				return options, fmt.Errorf("--rename needs Model.old:new or OldModel:NewModel")
			}
			i++
			options.renames = append(options.renames, args[i])
		case strings.HasPrefix(arg, "--rename="):
			options.renames = append(options.renames, strings.TrimPrefix(arg, "--rename="))
		case arg == "--name" || arg == "-n":
			if i+1 >= len(args) {
				return options, fmt.Errorf("%s needs a value", arg)
			}
			i++
			options.name = args[i]
		case strings.HasPrefix(arg, "--name="):
			options.name = strings.TrimPrefix(arg, "--name=")
		case strings.HasPrefix(arg, "-"):
			return options, fmt.Errorf("unknown makemigrations argument %q", arg)
		default:
			options.apps = append(options.apps, arg)
		}
	}
	modes := 0
	if options.runPython {
		options.empty = true
	}
	for _, enabled := range []bool{options.empty, options.merge, options.squash} {
		if enabled {
			modes++
		}
	}
	if modes > 1 {
		return options, fmt.Errorf("--empty/--run-python, --merge and --squash are mutually exclusive")
	}
	return options, nil
}

// confirmRenames turns likely renames into RenameModel/RenameField operations.
// Each one needs confirmation, either with --rename or interactively, because
// the alternative drops and recreates the column or table.
func confirmRenames(env *cli.Env, options makeMigrationsOptions, models []orm.SchemaModel, state *State) ([]Operation, *State, error) {
	var accepted []Operation
	ask := newPrompter(env, options)
	used := make(map[string]bool)

	var modelRenames []Operation
	for _, candidate := range DetectModelRenames(models, state) {
		from, to := "model "+candidate.From, "model "+candidate.To
		if used[from] || used[to] {
			continue
		}
		if ask.confirm(candidate.From+":"+candidate.To, fmt.Sprintf("Did you rename model %s to %s?", candidate.From, candidate.To)) {
			used[from], used[to] = true, true
			modelRenames = append(modelRenames, candidate)
			if len(state.Models[candidate.From].ManyToMany) > 0 {
				fmt.Fprintf(env.Out, "Warning: the join tables of %s are recreated empty; copy their rows with RunSQL if you need them.\n", candidate.From)
			}
		}
	}
	state, err := WithRenames(state, modelRenames)
	if err != nil {
		return nil, nil, err
	}
	accepted = append(accepted, modelRenames...)

	var fieldRenames []Operation
	for _, candidate := range DetectFieldRenames(models, state) {
		from, to := candidate.Model+".-"+candidate.From, candidate.Model+".+"+candidate.To
		if used[from] || used[to] {
			continue
		}
		key := candidate.Model + "." + candidate.From + ":" + candidate.To
		if ask.confirm(key, fmt.Sprintf("Did you rename %s.%s to %s.%s?", candidate.Model, candidate.From, candidate.Model, candidate.To)) {
			used[from], used[to] = true, true
			fieldRenames = append(fieldRenames, candidate)
		}
	}
	state, err = WithRenames(state, fieldRenames)
	if err != nil {
		return nil, nil, err
	}
	return append(accepted, fieldRenames...), state, nil
}

type prompter struct {
	env         *cli.Env
	explicit    map[string]bool
	interactive bool
}

func newPrompter(env *cli.Env, options makeMigrationsOptions) *prompter {
	p := &prompter{env: env, explicit: make(map[string]bool, len(options.renames))}
	for _, rename := range options.renames {
		p.explicit[rename] = true
	}
	p.interactive = env.In != nil && !options.noInput && !options.check
	if file, ok := env.In.(*os.File); ok {
		info, err := file.Stat()
		p.interactive = p.interactive && err == nil && info.Mode()&os.ModeCharDevice != 0
	}
	return p
}

func (p *prompter) confirm(key, question string) bool {
	if p.explicit[key] {
		return true
	}
	if !p.interactive {
		fmt.Fprintf(p.env.Out, "Warning: %s Assuming no, which discards the old data; pass --rename %s to keep it.\n", question, key)
		return false
	}
	fmt.Fprintf(p.env.Out, "%s [y/N] ", question)
	answer := strings.ToLower(readLine(p.env.In))
	return answer == "y" || answer == "yes"
}

// readLine reads one line without buffering past it, so later questions still
// find their answers.
func readLine(in io.Reader) string {
	var line []byte
	buffer := make([]byte, 1)
	for {
		n, err := in.Read(buffer)
		if n == 1 {
			if buffer[0] == '\n' {
				break
			}
			line = append(line, buffer[0])
		}
		if err != nil {
			break
		}
	}
	return strings.TrimSpace(string(line))
}

func runMigrate(ctx context.Context, env *cli.Env, args []string) error {
	plan := false
	lint := false
	fake := false
	fakeInitial := false
	targetApp := ""
	targetName := ""
	lintApps := []string{}
	unapplyApp := ""
	rollback := 0
	lockTimeout := time.Duration(0)
	statementTimeout := time.Duration(0)
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--plan":
			plan = true
		case arg == "--lint":
			lint = true
		case arg == "--fake":
			fake = true
		case arg == "--fake-initial":
			fakeInitial = true
		case arg == "--unapply":
			if i+1 >= len(args) {
				return fmt.Errorf("--unapply needs an application label")
			}
			i++
			unapplyApp = args[i]
		case strings.HasPrefix(arg, "--unapply="):
			unapplyApp = strings.TrimPrefix(arg, "--unapply=")
		case arg == "--rollback":
			if i+1 >= len(args) {
				return fmt.Errorf("--rollback needs a number of migrations")
			}
			i++
			value, err := strconv.Atoi(args[i])
			if err != nil || value < 1 {
				return fmt.Errorf("invalid --rollback value %q", args[i])
			}
			rollback = value
		case strings.HasPrefix(arg, "--rollback="):
			value, err := strconv.Atoi(strings.TrimPrefix(arg, "--rollback="))
			if err != nil || value < 1 {
				return fmt.Errorf("invalid --rollback value %q", arg)
			}
			rollback = value
		case arg == "--lock-timeout":
			return fmt.Errorf("migrate: --lock-timeout requires a value")
		case strings.HasPrefix(arg, "--lock-timeout="):
			value, err := time.ParseDuration(strings.TrimPrefix(arg, "--lock-timeout="))
			if err != nil || value < 0 {
				return fmt.Errorf("invalid --lock-timeout value %q", arg)
			}
			lockTimeout = value
		case arg == "--statement-timeout":
			return fmt.Errorf("migrate: --statement-timeout requires a value")
		case strings.HasPrefix(arg, "--statement-timeout="):
			value, err := time.ParseDuration(strings.TrimPrefix(arg, "--statement-timeout="))
			if err != nil || value < 0 {
				return fmt.Errorf("invalid --statement-timeout value %q", arg)
			}
			statementTimeout = value
		case strings.HasPrefix(arg, "-"):
			return fmt.Errorf("unknown migrate argument %q", arg)
		case lint:
			lintApps = append(lintApps, arg)
		case targetApp == "":
			targetApp = arg
		case targetName == "":
			targetName = arg
		default:
			return fmt.Errorf("migrate accepts an application label and a migration name, got extra %q", arg)
		}
	}
	if targetName != "" && (plan || unapplyApp != "" || rollback > 0) {
		return fmt.Errorf("migrate: a migration name cannot be combined with --plan, --unapply or --rollback")
	}
	if fake || fakeInitial {
		if plan || lint || unapplyApp != "" || rollback > 0 {
			return fmt.Errorf("migrate: --fake/--fake-initial cannot be combined with --plan, --lint, --unapply or --rollback")
		}
		if targetApp != "" && len(ForApp(targetApp)) == 0 {
			return fmt.Errorf("migrate: no migrations for app %q", targetApp)
		}
	}
	if lint {
		var selected []*Migration
		if len(lintApps) == 0 {
			selected = All()
		} else {
			for _, app := range lintApps {
				migrations := ForApp(app)
				if len(migrations) == 0 {
					return fmt.Errorf("migrate: no migrations for app %q", app)
				}
				selected = append(selected, migrations...)
			}
		}
		issues := Lint(selected)
		for _, issue := range issues {
			fmt.Fprintln(env.Out, issue.String())
		}
		if len(issues) > 0 {
			return fmt.Errorf("migration lint found %d issue(s)", len(issues))
		}
		fmt.Fprintln(env.Out, "No migration lint issues found.")
		return nil
	}
	connection, err := orm.Connection(ctx, "default")
	if err != nil {
		return err
	}
	if rollback > 0 {
		if unapplyApp != "" || plan {
			return fmt.Errorf("migrate: --rollback cannot be combined with --unapply or --plan")
		}
		names, err := UnapplySteps(ctx, connection, All(), rollback)
		if err != nil {
			return err
		}
		if len(names) == 0 {
			fmt.Fprintln(env.Out, "No applied migrations to roll back.")
			return nil
		}
		for _, name := range names {
			fmt.Fprintf(env.Out, "Unapplied %s\n", name)
		}
		return nil
	}
	if unapplyApp != "" {
		if plan {
			return fmt.Errorf("migrate: --unapply and --plan are mutually exclusive")
		}
		name, err := Unapply(ctx, connection, All(), unapplyApp)
		if err != nil {
			return err
		}
		if name == "" {
			fmt.Fprintf(env.Out, "No applied migrations for %s.\n", unapplyApp)
			return nil
		}
		fmt.Fprintf(env.Out, "Unapplied %s\n", name)
		return nil
	}
	if plan {
		if err := ensureRecorder(ctx, connection); err != nil {
			return err
		}
		applied, err := Applied(ctx, connection)
		if err != nil {
			return err
		}
		ordered, err := orderMigrations(All(), applied)
		if err != nil {
			return err
		}
		count := 0
		for _, migration := range ordered {
			if applied[migrationKey(migration.App, migration.Name)] {
				continue
			}
			fmt.Fprintf(env.Out, "%s.%s\n", migration.App, migration.Name)
			count++
		}
		if count == 0 {
			fmt.Fprintln(env.Out, "No planned migrations.")
		}
		return nil
	}
	options := ApplyOptions{
		Fake: fake, FakeInitial: fakeInitial, App: targetApp,
		LockWait: lockTimeout, StatementTimeout: statementTimeout,
	}
	var newly []AppliedMigration
	if targetName != "" {
		var unapplied []string
		newly, unapplied, err = MigrateTo(ctx, connection, All(), targetApp, targetName, options)
		for _, name := range unapplied {
			fmt.Fprintf(env.Out, "Unapplied %s\n", name)
		}
		if err != nil {
			return err
		}
		if len(unapplied) > 0 {
			return nil
		}
	} else if newly, err = ApplyWithOptions(ctx, connection, All(), options); err != nil {
		return err
	}
	if len(newly) == 0 {
		fmt.Fprintln(env.Out, "No migrations to apply.")
		return runPostMigrate(ctx, connection)
	}
	for _, applied := range newly {
		if applied.Faked {
			fmt.Fprintf(env.Out, "Faked %s\n", applied.Name)
		} else {
			fmt.Fprintf(env.Out, "Applied %s\n", applied.Name)
		}
	}
	return runPostMigrate(ctx, connection)
}

func runOptimizeMigration(ctx context.Context, env *cli.Env, args []string) error {
	check := false
	positional := []string{}
	for _, arg := range args {
		switch {
		case arg == "--check":
			check = true
		case strings.HasPrefix(arg, "-"):
			return fmt.Errorf("unknown optimizemigration argument %q", arg)
		default:
			positional = append(positional, arg)
		}
	}
	if len(positional) != 2 {
		return fmt.Errorf("usage: optimizemigration <app> <name> [--check]")
	}
	appLabel, name := positional[0], positional[1]
	app, ok := apps.Get(appLabel)
	if !ok {
		app, ok = apps.ByName(appLabel)
	}
	if !ok {
		return fmt.Errorf("optimizemigration: unknown application %q", appLabel)
	}
	if strings.TrimSpace(app.Path) == "" {
		return fmt.Errorf("optimizemigration: app %q has no Path in its AppConfig", appLabel)
	}
	var migration *Migration
	for _, candidate := range ForApp(app.Label) {
		if candidate.Name == name {
			migration = candidate
			break
		}
	}
	if migration == nil {
		return fmt.Errorf("optimizemigration: migration %s.%s not found", app.Label, name)
	}
	optimized := optimizeOperations(migration.Operations)
	path := filepath.Join(app.Path, "migrations", migration.Name+".go")
	existing, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("optimizemigration: read %s: %w", path, err)
	}
	if operationsContainRunPython(optimized) {
		fmt.Fprintf(env.Out, "No automatic optimization for %s.%s: it contains RunPython operations that must be preserved manually.\n", migration.App, migration.Name)
		return nil
	}
	var source []byte
	if len(migration.Replaces) > 0 {
		source, err = GenerateSquashedWithDependencies(app.Label, migration.Name, migration.Replaces, optimized, migration.Dependencies)
	} else {
		source, err = GenerateWithDependencies(app.Label, migration.Name, optimized, migration.Dependencies)
	}
	if err != nil {
		return err
	}
	if migration.Atomic != nil {
		source = append(source, fmt.Sprintf("\nfunc init() {\n\t_ = migrations.SetAtomic(%q, %q, %t)\n}\n",
			migration.App, migration.Name, *migration.Atomic)...)
	}
	if string(existing) == string(source) {
		fmt.Fprintf(env.Out, "No optimization needed for %s.%s.\n", migration.App, migration.Name)
		return nil
	}
	if check {
		return fmt.Errorf("optimizemigration: %s.%s can be optimized; run optimizemigration", migration.App, migration.Name)
	}
	if err := os.WriteFile(path+".bak", existing, 0o644); err != nil {
		return fmt.Errorf("optimizemigration: backup: %w", err)
	}
	if err := os.WriteFile(path, source, 0o644); err != nil {
		return fmt.Errorf("optimizemigration: write: %w", err)
	}
	fmt.Fprintf(env.Out, "Optimized %s.%s (%d -> %d operations)\n",
		migration.App, migration.Name, len(migration.Operations), len(optimized))
	return nil
}

func runShowMigrations(ctx context.Context, env *cli.Env, args []string) error {
	filter := ""
	plan := false
	graph := false
	var positional []string
	for _, arg := range args {
		switch {
		case arg == "--plan":
			plan = true
		case arg == "--graph":
			graph = true
		case strings.HasPrefix(arg, "-"):
			return fmt.Errorf("unknown showmigrations argument %q", arg)
		default:
			positional = append(positional, arg)
		}
	}
	if len(positional) > 0 {
		filter = positional[0]
	}
	if graph {
		dependencyGraph, err := BuildGraph(All())
		if err != nil {
			return err
		}
		if len(dependencyGraph.Missing) > 0 {
			return fmt.Errorf("migrations: missing dependencies: %s", strings.Join(dependencyGraph.Missing, ", "))
		}
		fmt.Fprint(env.Out, dependencyGraph.String(filter))
		leaves := dependencyGraph.Leaves()
		if filter != "" {
			filtered := leaves[:0]
			for _, leaf := range leaves {
				if strings.HasPrefix(leaf, filter+".") {
					filtered = append(filtered, leaf)
				}
			}
			leaves = filtered
		}
		if len(leaves) > 0 {
			fmt.Fprintf(env.Out, "Leaves: %s\n", strings.Join(leaves, ", "))
		}
		branches := dependencyGraph.Branches()
		apps := make([]string, 0, len(branches))
		for app := range branches {
			if filter == "" || app == filter {
				apps = append(apps, app)
			}
		}
		sort.Strings(apps)
		for _, app := range apps {
			fmt.Fprintf(env.Out, "Branch: %s has %d leaves (%s); run makemigrations --merge\n",
				app, len(branches[app]), strings.Join(branches[app], ", "))
		}
		return nil
	}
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
	if plan {
		ordered, err := orderMigrations(All(), applied)
		if err != nil {
			return err
		}
		for _, migration := range ordered {
			if filter != "" && migration.App != filter {
				continue
			}
			mark := "[ ]"
			if applied[migrationKey(migration.App, migration.Name)] {
				mark = "[X]"
			}
			fmt.Fprintf(env.Out, "%s %s.%s\n", mark, migration.App, migration.Name)
		}
		return nil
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

func operationsContainRunPython(operations []Operation) bool {
	for _, operation := range operations {
		switch typed := operation.(type) {
		case RunPython:
			return true
		case SeparateDatabaseAndState:
			if operationsContainRunPython(typed.DatabaseOperations) || operationsContainRunPython(typed.StateOperations) {
				return true
			}
		}
	}
	return false
}
