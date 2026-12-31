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
		Usage:   "dumpdata [app[.Model] ...] [--exclude app[.Model]] [--indent=N] [--output=FILE] [--format=json|xml|yaml] [--natural-foreign] [--natural-primary]",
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
	for i := 0; i < len(args); i++ {
		flag, value, inline := strings.Cut(args[i], "=")
		takeValue := func() error {
			if !inline {
				if i+1 >= len(args) {
					return fmt.Errorf("%s needs a value", flag)
				}
				i++
				value = args[i]
			}
			if value == "" {
				return fmt.Errorf("%s needs a value", flag)
			}
			return nil
		}
		var err error
		switch flag {
		case "--indent":
			if err = takeValue(); err == nil {
				options.Indent, err = strconv.Atoi(value)
				if err != nil || options.Indent < 0 {
					err = fmt.Errorf("invalid --indent value %q", value)
				}
			}
		case "--output", "-o":
			err = takeValue()
			output = value
		case "--exclude", "-e":
			err = takeValue()
			options.Exclude = append(options.Exclude, value)
		case "--format":
			if err = takeValue(); err == nil {
				options.Format, err = fixtures.NormalizeFormat(value)
			}
		case "--natural-foreign":
			options.NaturalForeign = true
		case "--natural-primary":
			options.NaturalPrimary = true
		default:
			if strings.HasPrefix(args[i], "-") {
				err = fmt.Errorf("unknown dumpdata argument %q", args[i])
			} else {
				options.Filters = append(options.Filters, args[i])
			}
		}
		if err != nil {
			return err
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
