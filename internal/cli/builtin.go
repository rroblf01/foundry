package cli

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/rroblf01/foundry/v3/checks"
	"github.com/rroblf01/foundry/v3/contrib/staticfiles"
	"github.com/rroblf01/foundry/v3/internal/buildinfo"
)

func init() {
	Register(Command{
		Name:    "check",
		Usage:   "check [--deploy] [--tag NAME] [--fail-level LEVEL] [--list-tags]",
		Summary: "Check the project configuration for problems.",
		Run:     runCheck,
	})
	Register(Command{
		Name:    "collectstatic",
		Usage:   "collectstatic [--clear] [--dry-run] [--hashed] [--precompress] [--ignore=PATTERN] [--noinput]",
		Summary: "Collect static files into StaticRoot.",
		Run:     runCollectStatic,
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

func runCheck(ctx context.Context, env *Env, args []string) error {
	var tags []string
	failLevel := checks.Error
	for i := 0; i < len(args); i++ {
		flag, value, inline := strings.Cut(args[i], "=")
		takeValue := func() error {
			if inline {
				return nil
			}
			if i+1 >= len(args) {
				return fmt.Errorf("%s needs a value", flag)
			}
			i++
			value = args[i]
			return nil
		}
		switch flag {
		case "--deploy":
			tags = append(tags, "deploy")
		case "--list-tags":
			for _, tag := range checks.Tags() {
				fmt.Fprintln(env.Out, tag)
			}
			return nil
		case "--tag", "-t":
			if err := takeValue(); err != nil {
				return err
			}
			if !slices.Contains(checks.Tags(), value) {
				return fmt.Errorf("there is no system check with the tag %q", value)
			}
			tags = append(tags, value)
		case "--fail-level":
			if err := takeValue(); err != nil {
				return err
			}
			level, ok := checkLevel(value)
			if !ok {
				return fmt.Errorf("invalid --fail-level %q (use CRITICAL, ERROR, WARNING, INFO or DEBUG)", value)
			}
			failLevel = level
		default:
			return fmt.Errorf("unknown check argument %q", args[i])
		}
	}
	var results []checks.Check
	silenced, errors, failures := 0, 0, 0
	for _, result := range checks.Run(ctx, env.Settings, tags...) {
		// Silencing covers messages below ERROR and errors alike, as in Django.
		if env.Settings != nil && slices.Contains(env.Settings.SilencedSystemChecks, result.ID) {
			silenced++
			continue
		}
		results = append(results, result)
		if result.Level >= checks.Error {
			errors++
		}
		if result.Level >= failLevel {
			failures++
		}
	}
	if len(results) == 0 {
		fmt.Fprintf(env.Out, "System check identified no issues (%d silenced).\n", silenced)
		return nil
	}
	for _, result := range results {
		fmt.Fprintln(env.Out, result.String())
	}
	if failures > 0 {
		return fmt.Errorf("system check identified %d issue(s) (%d error(s))", len(results), errors)
	}
	fmt.Fprintf(env.Out, "System check identified %d issue(s) (%d silenced).\n", len(results), silenced)
	return nil
}

func checkLevel(name string) (checks.Level, bool) {
	for level := checks.Debug; level <= checks.Critical; level++ {
		if strings.EqualFold(level.String(), name) {
			return level, true
		}
	}
	return 0, false
}

func runCollectStatic(ctx context.Context, env *Env, args []string) error {
	options := staticfiles.Options{}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--clear":
			options.Clear = true
		case arg == "--dry-run":
			options.DryRun = true
		case arg == "--hashed":
			options.Hashed = true
		case arg == "--precompress":
			options.Precompress = true
		case strings.HasPrefix(arg, "--manifest="):
			options.Hashed = true
			options.ManifestPath = strings.TrimPrefix(arg, "--manifest=")
		case arg == "--noinput" || arg == "--no-input":
			// The collector is non-interactive by design.
		case arg == "--verbosity" || arg == "-v":
			if i+1 >= len(args) {
				return fmt.Errorf("%s needs a value", arg)
			}
			i++
			if err := setVerbosity(&options, args[i]); err != nil {
				return err
			}
		case strings.HasPrefix(arg, "--verbosity="):
			if err := setVerbosity(&options, strings.TrimPrefix(arg, "--verbosity=")); err != nil {
				return err
			}
		case strings.HasPrefix(arg, "--ignore="):
			pattern := strings.TrimPrefix(arg, "--ignore=")
			if pattern == "" {
				return fmt.Errorf("--ignore needs a pattern")
			}
			options.Ignore = append(options.Ignore, pattern)
		default:
			return fmt.Errorf("unknown collectstatic argument %q", arg)
		}
	}
	result, err := staticfiles.Collect(ctx, env.Settings, options)
	if err != nil {
		return err
	}
	for _, message := range result.Messages {
		fmt.Fprintln(env.Out, message)
	}
	if options.DryRun {
		fmt.Fprintf(env.Out, "Would copy %d static file(s) to %q.\n", result.Copied, env.Settings.StaticRoot)
		return nil
	}
	if result.Removed {
		fmt.Fprintf(env.Out, "Cleared static root %q.\n", env.Settings.StaticRoot)
	}
	fmt.Fprintf(env.Out, "%d static file(s) copied to %q (%d skipped).\n",
		result.Copied, env.Settings.StaticRoot, result.Skipped)
	if options.Hashed {
		fmt.Fprintf(env.Out, "%d manifest entr(ies) written.\n", len(result.Manifest))
	}
	if options.Precompress {
		fmt.Fprintf(env.Out, "%d precompressed file(s) written.\n", result.Precompressed)
	}
	return nil
}

func setVerbosity(options *staticfiles.Options, raw string) error {
	value, err := strconv.Atoi(raw)
	if err != nil || value < 0 {
		return fmt.Errorf("invalid verbosity %q", raw)
	}
	options.Verbose = value > 1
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
