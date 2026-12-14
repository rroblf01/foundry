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
		Usage:   "dumpdata [app[.Model] ...] [--indent=N] [--output=FILE] [--natural-foreign] [--natural-primary]",
		Summary: "Dump model data as JSON fixtures.",
		Run:     runDumpData,
	})
	Register(Command{
		Name:    "loaddata",
		Usage:   "loaddata FILE [FILE ...]",
		Summary: "Load JSON fixtures into the database.",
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
			if format := strings.TrimPrefix(arg, "--format="); format != "json" {
				return fmt.Errorf("dumpdata only supports json, got %q", format)
			}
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
	for _, arg := range args {
		if strings.HasPrefix(arg, "--format=") {
			if format := strings.TrimPrefix(arg, "--format="); format != "json" {
				return fmt.Errorf("loaddata only supports json, got %q", format)
			}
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
		if err := fixtures.Load(ctx, data); err != nil {
			return fmt.Errorf("loaddata %s: %w", name, err)
		}
		fmt.Fprintf(env.Out, "Installed %d object(s) from %s.\n", countRecords(data), name)
	}
	return nil
}

func countRecords(data []byte) int {
	// The fixture decoder already validated the data; this is only for output.
	return strings.Count(strings.TrimSpace(string(data)), `"model"`)
}
