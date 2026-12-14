package i18n

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/rroblf01/foundry/v2/internal/cli"
)

func init() {
	cli.Register(cli.Command{
		Name:    "compilemessages",
		Usage:   "compilemessages [--locale=LOCALE] [--exclude=PATTERN] [--verbosity=N]",
		Summary: "Compile .po catalogs into GNU .mo files.",
		Run:     runCompileMessages,
	})
}

type compileOptions struct {
	locales   map[string]bool
	exclude   *regexp.Regexp
	verbosity int
}

func runCompileMessages(ctx context.Context, env *cli.Env, args []string) error {
	options, err := parseCompileMessages(args)
	if err != nil {
		return err
	}
	roots := env.Settings.LocalePaths
	if len(roots) == 0 {
		roots = []string{"locale"}
	}
	var files []string
	for _, root := range roots {
		info, err := os.Stat(root)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return err
		}
		if !info.IsDir() {
			continue
		}
		err = filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".po") {
				return nil
			}
			locale := localeForPath(path)
			if locale == "" {
				return nil
			}
			if len(options.locales) > 0 && !options.locales[locale] {
				return nil
			}
			if options.exclude != nil && options.exclude.MatchString(path) {
				return nil
			}
			files = append(files, path)
			return nil
		})
		if err != nil {
			return err
		}
	}
	sort.Strings(files)
	if len(files) == 0 {
		if options.verbosity > 0 {
			fmt.Fprintln(env.Out, "No .po files found.")
		}
		return nil
	}
	for _, path := range files {
		if err := ctx.Err(); err != nil {
			return err
		}
		locale := localeForPath(path)
		if options.verbosity > 1 {
			fmt.Fprintf(env.Out, "processing file %s\n", path)
		}
		catalog, err := LoadPOFile(locale, path)
		if err != nil {
			return fmt.Errorf("compilemessages: %s: %w", path, err)
		}
		target := strings.TrimSuffix(path, ".po") + ".mo"
		if err := catalog.WriteMOFile(target); err != nil {
			return fmt.Errorf("compilemessages: %s: %w", target, err)
		}
		if options.verbosity > 1 {
			fmt.Fprintf(env.Out, "compiling catalog %s\n", target)
		}
	}
	if options.verbosity > 0 {
		fmt.Fprintf(env.Out, "Compiled %d catalog(s).\n", len(files))
	}
	return nil
}

func parseCompileMessages(args []string) (compileOptions, error) {
	options := compileOptions{locales: make(map[string]bool), verbosity: 1}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--all":
		case arg == "--locale" || arg == "-l":
			if i+1 >= len(args) {
				return options, fmt.Errorf("%s needs a value", arg)
			}
			i++
			options.locales[args[i]] = true
		case strings.HasPrefix(arg, "--locale="):
			value := strings.TrimPrefix(arg, "--locale=")
			if value == "" {
				return options, fmt.Errorf("--locale needs a value")
			}
			for _, locale := range strings.Split(value, ",") {
				if locale = strings.TrimSpace(locale); locale != "" {
					options.locales[locale] = true
				}
			}
		case arg == "--exclude" || arg == "-x":
			if i+1 >= len(args) {
				return options, fmt.Errorf("%s needs a pattern", arg)
			}
			i++
			pattern, err := regexp.Compile(args[i])
			if err != nil {
				return options, fmt.Errorf("invalid --exclude: %w", err)
			}
			options.exclude = pattern
		case strings.HasPrefix(arg, "--exclude="):
			pattern, err := regexp.Compile(strings.TrimPrefix(arg, "--exclude="))
			if err != nil {
				return options, fmt.Errorf("invalid --exclude: %w", err)
			}
			options.exclude = pattern
		case arg == "--verbosity" || arg == "-v":
			if i+1 >= len(args) {
				return options, fmt.Errorf("%s needs a value", arg)
			}
			i++
			value, err := parseVerbosity(args[i])
			if err != nil {
				return options, err
			}
			options.verbosity = value
		case strings.HasPrefix(arg, "--verbosity="):
			value, err := parseVerbosity(strings.TrimPrefix(arg, "--verbosity="))
			if err != nil {
				return options, err
			}
			options.verbosity = value
		default:
			return options, fmt.Errorf("unknown compilemessages argument %q", arg)
		}
	}
	return options, nil
}

func parseVerbosity(raw string) (int, error) {
	value := 0
	if _, err := fmt.Sscanf(raw, "%d", &value); err != nil || value < 0 || value > 3 {
		return 0, fmt.Errorf("invalid verbosity %q", raw)
	}
	return value, nil
}

func localeForPath(path string) string {
	dir := filepath.Dir(path)
	if filepath.Base(dir) != "LC_MESSAGES" {
		return ""
	}
	return filepath.Base(filepath.Dir(dir))
}
