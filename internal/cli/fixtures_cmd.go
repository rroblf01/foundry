package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/rroblf01/foundry/v3/fixtures"
)

func init() {
	Register(Command{
		Name:    "dumpdata",
		Usage:   "dumpdata [app[.Model] ...] [--indent=N] [--output=FILE] [--format=json|xml|yaml] [--natural-foreign] [--natural-primary]",
		Summary: "Dump model data as JSON, XML or YAML fixtures.",
		Run:     runDumpData,
	})
	Register(Command{
		Name:    "loaddata",
		Usage:   "loaddata [--format=json|xml|yaml] FILE [FILE ...]",
		Summary: "Load JSON, XML or YAML fixtures into the database.",
		Run:     runLoadData,
	})
}

func runDumpData(ctx context.Context, env *Env, args []string) error {
	options := fixtures.DumpOptions{}
	output := ""
	for _, arg := range args {
		switch {
		case strings.HasPrefix(arg, "--indent="):
			value, err := strconv.Atoi(strings.TrimPrefix(arg, "--indent="))
			if err != nil || value < 0 {
				return fmt.Errorf("invalid --indent value %q", arg)
			}
			options.Indent = value
		case strings.HasPrefix(arg, "--output="):
			output = strings.TrimPrefix(arg, "--output=")
			if output == "" {
				return fmt.Errorf("--output needs a file")
			}
		case arg == "--natural-foreign":
			options.NaturalForeign = true
		case arg == "--natural-primary":
			options.NaturalPrimary = true
		case strings.HasPrefix(arg, "--format="):
			format := strings.TrimPrefix(arg, "--format=")
			normalized, err := fixtures.NormalizeFormat(format)
			if err != nil {
				return err
			}
			options.Format = normalized
		case strings.HasPrefix(arg, "-"):
			return fmt.Errorf("unknown dumpdata argument %q", arg)
		default:
			options.Filters = append(options.Filters, arg)
		}
	}
	data, err := fixtures.Dump(ctx, options)
	if err != nil {
		return err
	}
	if output == "" || output == "-" {
		_, err = env.Out.Write(data)
		return err
	}
	return os.WriteFile(output, data, 0o644)
}

func runLoadData(ctx context.Context, env *Env, args []string) error {
	files := make([]string, 0, len(args))
	format := ""
	for _, arg := range args {
		if strings.HasPrefix(arg, "--format=") {
			requested := strings.TrimPrefix(arg, "--format=")
			normalized, err := fixtures.NormalizeFormat(requested)
			if err != nil {
				return err
			}
			format = normalized
			continue
		}
		if strings.HasPrefix(arg, "-") && arg != "-" {
			return fmt.Errorf("unknown loaddata argument %q", arg)
		}
		files = append(files, arg)
	}
	if len(files) == 0 {
		return fmt.Errorf("loaddata needs at least one fixture file")
	}
	for _, name := range files {
		var data []byte
		var err error
		if name == "-" {
			data, err = io.ReadAll(env.In)
		} else {
			data, err = os.ReadFile(name)
		}
		if err != nil {
			return fmt.Errorf("loaddata %s: %w", name, err)
		}
		var loadErr error
		if format == "" {
			loadErr = fixtures.Load(ctx, data)
		} else {
			loadErr = fixtures.LoadFormat(ctx, data, format)
		}
		if loadErr != nil {
			return fmt.Errorf("loaddata %s: %w", name, loadErr)
		}
		count, err := fixtures.RecordCount(data, format)
		if err != nil {
			return fmt.Errorf("loaddata %s: %w", name, err)
		}
		fmt.Fprintf(env.Out, "Installed %d object(s) from %s.\n", count, name)
	}
	return nil
}
