package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"

	"github.com/rroblf01/foundry/v3/conf"
	"github.com/rroblf01/foundry/v3/contrib/staticfiles"
)

func init() {
	Register(Command{
		Name:    "diffsettings",
		Usage:   "diffsettings [--all]",
		Summary: "Show the settings that differ from their defaults.",
		Run:     runDiffSettings,
	})
	Register(Command{
		Name:    "findstatic",
		Usage:   "findstatic [--first] name...",
		Summary: "Show where static files are found.",
		Run:     runFindStatic,
	})
}

// runDiffSettings prints one "Name = value" line per changed setting; secrets
// are masked, as the output tends to end up in tickets and logs.
func runDiffSettings(_ context.Context, env *Env, args []string) error {
	flags := flag.NewFlagSet("diffsettings", flag.ContinueOnError)
	flags.SetOutput(env.Err)
	all := flags.Bool("all", false, "show every setting, marking the defaults with ###")
	if err := flags.Parse(args); err != nil {
		return err
	}
	var defaults conf.Settings
	// Normalize fills the defaults in even when it then rejects the empty
	// settings.
	_ = defaults.Normalize()
	current := reflect.ValueOf(env.Settings).Elem()
	standard := reflect.ValueOf(&defaults).Elem()
	for i := range current.NumField() {
		field := current.Type().Field(i)
		if !field.IsExported() {
			continue
		}
		value := current.Field(i)
		same := reflect.DeepEqual(value.Interface(), standard.Field(i).Interface()) ||
			value.IsZero() && standard.Field(i).IsZero()
		if same && !*all {
			continue
		}
		marker := ""
		if same {
			marker = "  ###"
		}
		fmt.Fprintf(env.Out, "%s = %s%s\n", field.Name, settingText(field.Name, value), marker)
	}
	return nil
}

func settingText(name string, value reflect.Value) string {
	if value.IsZero() {
		return fmt.Sprintf("%#v", value.Interface())
	}
	if databases, ok := value.Interface().(map[string]conf.Database); ok {
		parts := make([]string, 0, len(databases))
		for _, alias := range slices.Sorted(maps.Keys(databases)) {
			database := databases[alias]
			parts = append(parts, fmt.Sprintf("%s: {Engine: %q, Name: %q, Host: %q}",
				alias, database.Engine, database.Name, database.Host))
		}
		return "{" + strings.Join(parts, ", ") + "}"
	}
	for _, sensitive := range []string{"Secret", "Password", "Token", "Key", "DSN", "Headers"} {
		if strings.Contains(name, sensitive) && !strings.HasSuffix(name, "Name") {
			return `"********"`
		}
	}
	switch value.Kind() {
	case reflect.Func, reflect.Chan:
		return "<set>"
	case reflect.Pointer, reflect.Interface:
		return fmt.Sprintf("<%T>", value.Interface())
	case reflect.String:
		// Addresses of caches and proxies may carry credentials.
		if text := value.String(); strings.Contains(text, "://") && strings.Contains(text, "@") {
			return `"********"`
		}
	}
	return fmt.Sprintf("%#v", value.Interface())
}

func runFindStatic(_ context.Context, env *Env, args []string) error {
	flags := flag.NewFlagSet("findstatic", flag.ContinueOnError)
	flags.SetOutput(env.Err)
	first := flags.Bool("first", false, "show only the file that would be served")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() == 0 {
		return errors.New("findstatic needs at least one file name")
	}
	missing := 0
	for _, name := range flags.Args() {
		var found []string
		for _, finder := range staticfiles.DefaultFinders(env.Settings) {
			if path, ok := finder.Find(name); ok {
				found = append(found, path)
			}
		}
		if len(found) == 0 {
			missing++
			fmt.Fprintf(env.Err, "No matching file found for %q.\n", name)
			continue
		}
		if *first {
			found = found[:1]
		}
		fmt.Fprintf(env.Out, "Found %q here:\n  %s\n", name, strings.Join(found, "\n  "))
	}
	if missing > 0 {
		return fmt.Errorf("findstatic: %d file(s) not found", missing)
	}
	return nil
}
