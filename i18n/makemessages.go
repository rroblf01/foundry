package i18n

import (
	"context"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/rroblf01/foundry/v3/internal/cli"
	"github.com/rroblf01/foundry/v3/templates"
)

func init() {
	cli.Register(cli.Command{
		Name:    "makemessages",
		Usage:   "makemessages [--locale=LOCALE] [--path=DIR] [--ignore=PATTERN] [--verbosity=N]",
		Summary: "Extract translatable messages and update .po catalogs.",
		Run:     runMakeMessages,
	})
}

type makeMessagesOptions struct {
	locales   map[string]bool
	paths     []string
	ignores   []*regexp.Regexp
	verbosity int
}

var (
	transTagPattern = regexp.MustCompile(`(?s)\{%\s*(?:trans|translate)\s+(?:"((?:\\.|[^"])*)"|'((?:\\.|[^'])*)')(.*?)%\}`)
	contextPattern  = regexp.MustCompile(`(?s)\bcontext\s+(?:"((?:\\.|[^"])*)"|'((?:\\.|[^'])*)')`)
	blockTagPattern = regexp.MustCompile(`(?s)\{%\s*(?:blocktranslate|blocktrans)\b([^%]*)%\}(.*?)\{%\s*endblock(?:translate|trans)\s*%\}`)
	countPattern    = regexp.MustCompile(`\bcount\s+\w+\s*=\s*\w+`)
	templateVar     = regexp.MustCompile(`\{\{\s*([A-Za-z_][A-Za-z0-9_.]*)[^}]*\}\}`)
	templateTag     = regexp.MustCompile(`(?s)\{%.*?%\}`)
	pluralTag       = regexp.MustCompile(`(?s)\{%\s*plural\s*%\}`)
	literalPattern  = regexp.MustCompile(`\b_\(\s*(?:"((?:\\.|[^"\\])*)"|'((?:\\.|[^'\\])*)')\s*\)`)
	trimmedPattern  = regexp.MustCompile(`\btrimmed\b`)
	templateSyntax  = regexp.MustCompile(`(?s)\{\{.*?\}\}|\{%.*?%\}`)
)

func runMakeMessages(ctx context.Context, env *cli.Env, args []string) error {
	options, err := parseMakeMessages(args)
	if err != nil {
		return err
	}
	paths := options.paths
	if len(paths) == 0 {
		paths = []string{"."}
	}
	messages := make(map[string]Translation)
	for _, root := range paths {
		if err := extractDirectory(ctx, root, options, messages); err != nil {
			return err
		}
	}
	if len(messages) == 0 && options.verbosity > 0 {
		fmt.Fprintln(env.Out, "No translatable messages found.")
	}
	localeRoots := env.Settings.LocalePaths
	if len(localeRoots) == 0 {
		localeRoots = []string{"locale"}
	}
	locales, err := selectedLocales(options, localeRoots)
	if err != nil {
		return err
	}
	root := localeRoots[0]
	for _, locale := range locales {
		if err := ctx.Err(); err != nil {
			return err
		}
		path := filepath.Join(root, locale, "LC_MESSAGES", "messages.po")
		catalog := NewCatalog(locale)
		if existing, err := LoadPOFile(locale, path); err == nil {
			catalog = existing
		} else if !os.IsNotExist(err) {
			return err
		}
		merged := NewCatalog(locale)
		merged.Header = catalog.Header
		merged.HeaderComments = append([]string(nil), catalog.HeaderComments...)
		keys := make([]string, 0, len(messages))
		for key := range messages {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			message := messages[key]
			if existing, ok := catalog.Messages[key]; ok {
				message = existing
				if message.Plural == "" && messages[key].Plural != "" {
					message.Plural = messages[key].Plural
				}
				if message.Plural != "" && len(message.Strings) < 2 {
					message.Strings = append(message.Strings, make([]string, 2-len(message.Strings))...)
				}
			} else if existing, ok := catalog.Obsolete[key]; ok {
				message = existing
				if message.Plural == "" && messages[key].Plural != "" {
					message.Plural = messages[key].Plural
				}
			} else if message.Plural != "" {
				message.Strings = []string{"", ""}
			} else {
				message.Strings = []string{""}
			}
			merged.Messages[key] = message
		}
		// Preserve entries that are no longer extracted as obsolete.
		for key, message := range catalog.Messages {
			if _, exists := merged.Messages[key]; !exists {
				merged.Obsolete[key] = message
			}
		}
		for key, message := range catalog.Obsolete {
			if _, exists := merged.Messages[key]; !exists {
				merged.Obsolete[key] = message
			}
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		if err := merged.WritePOFile(path); err != nil {
			return fmt.Errorf("makemessages: %s: %w", path, err)
		}
		if options.verbosity > 0 {
			fmt.Fprintf(env.Out, "processing locale %s\n", locale)
			fmt.Fprintf(env.Out, "writing %s (%d message(s))\n", path, len(merged.Messages))
		}
	}
	return nil
}

func selectedLocales(options makeMessagesOptions, roots []string) ([]string, error) {
	if len(options.locales) > 0 {
		locales := make([]string, 0, len(options.locales))
		for locale := range options.locales {
			locales = append(locales, locale)
		}
		sort.Strings(locales)
		return locales, nil
	}
	found := make(map[string]bool)
	for _, root := range roots {
		entries, err := os.ReadDir(root)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return nil, err
		}
		for _, entry := range entries {
			if !entry.IsDir() {
				continue
			}
			if info, err := os.Stat(filepath.Join(root, entry.Name(), "LC_MESSAGES")); err == nil && info.IsDir() {
				found[entry.Name()] = true
			}
		}
	}
	if len(found) == 0 {
		return nil, fmt.Errorf("makemessages: no locales found; pass --locale")
	}
	locales := make([]string, 0, len(found))
	for locale := range found {
		locales = append(locales, locale)
	}
	sort.Strings(locales)
	return locales, nil
}

func extractDirectory(ctx context.Context, root string, options makeMessagesOptions, messages map[string]Translation) error {
	return filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if entry.IsDir() {
			if path != root && skipSourceDir(entry.Name(), path, options.ignores) {
				return filepath.SkipDir
			}
			return nil
		}
		if ignoredPath(path, options.ignores) {
			return nil
		}
		ext := strings.ToLower(filepath.Ext(path))
		switch ext {
		case ".go":
			if strings.HasSuffix(path, "_test.go") {
				return nil
			}
			return extractGoFile(path, messages)
		case ".html", ".htm", ".txt", ".tmpl":
			return extractTemplateFile(path, messages)
		}
		return nil
	})
}

func skipSourceDir(name, path string, ignores []*regexp.Regexp) bool {
	switch name {
	case ".git", "vendor", "node_modules", "locale", "staticfiles", ".cache":
		return true
	}
	return ignoredPath(path, ignores)
}

func ignoredPath(path string, ignores []*regexp.Regexp) bool {
	for _, pattern := range ignores {
		if pattern.MatchString(path) {
			return true
		}
	}
	return false
}

func extractTemplateFile(path string, messages map[string]Translation) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	text := string(data)
	for _, match := range transTagPattern.FindAllStringSubmatch(text, -1) {
		id := templateLiteral(match[1], match[2])
		if id == "" {
			continue
		}
		context := ""
		if contextMatch := contextPattern.FindStringSubmatch(match[3]); contextMatch != nil {
			context = templateLiteral(contextMatch[1], contextMatch[2])
		}
		addMessage(messages, id, "", context)
	}
	// _("...") literals only count inside template tags and variables.
	for _, syntax := range templateSyntax.FindAllString(text, -1) {
		for _, match := range literalPattern.FindAllStringSubmatch(syntax, -1) {
			addMessage(messages, templateLiteral(match[1], match[2]), "", "")
		}
	}
	for _, match := range blockTagPattern.FindAllStringSubmatch(text, -1) {
		attrs := match[1]
		body := match[2]
		context := ""
		if contextMatch := contextPattern.FindStringSubmatch(attrs); contextMatch != nil {
			context = templateLiteral(contextMatch[1], contextMatch[2])
		}
		parts := pluralTag.Split(body, 2)
		trimmed := trimmedPattern.MatchString(attrs)
		singular := cleanBlockText(parts[0], trimmed)
		if singular == "" {
			continue
		}
		plural := ""
		if len(parts) > 1 {
			plural = cleanBlockText(parts[1], trimmed)
		} else if countPattern.MatchString(attrs) {
			plural = singular
		}
		addMessage(messages, singular, plural, context)
	}
	return nil
}

func templateLiteral(double, single string) string {
	raw := double
	if raw == "" {
		raw = single
	}
	raw = strings.ReplaceAll(raw, `\"`, `"`)
	raw = strings.ReplaceAll(raw, `\'`, `'`)
	raw = strings.ReplaceAll(raw, `\\`, `\`)
	return raw
}

// cleanBlockText builds the message id of a blocktranslate body exactly as the
// template engine does.
func cleanBlockText(text string, trimmed bool) string {
	text = pluralTag.ReplaceAllString(text, "")
	text = templateTag.ReplaceAllString(text, "")
	text = strings.ReplaceAll(text, "%", "%%")
	text = templateVar.ReplaceAllString(text, `%($1)s`)
	if trimmed {
		return templates.TrimMessage(text)
	}
	return text
}

func extractGoFile(path string, messages map[string]Translation) error {
	file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
	if err != nil {
		return fmt.Errorf("makemessages: %s: %w", path, err)
	}
	ast.Inspect(file, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		selector, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		pkg, ok := selector.X.(*ast.Ident)
		if !ok || pkg.Name != "i18n" {
			return true
		}
		switch selector.Sel.Name {
		case "Noop":
			if len(call.Args) >= 1 {
				addMessage(messages, goString(call.Args[0]), "", "")
			}
		case "Gettext":
			if len(call.Args) >= 2 {
				addMessage(messages, goString(call.Args[1]), "", "")
			}
		case "GettextContext":
			if len(call.Args) >= 3 {
				addMessage(messages, goString(call.Args[2]), "", goString(call.Args[1]))
			}
		case "NGettext":
			if len(call.Args) >= 3 {
				addMessage(messages, goString(call.Args[1]), goString(call.Args[2]), "")
			}
		}
		return true
	})
	return nil
}

func goString(expr ast.Expr) string {
	literal, ok := expr.(*ast.BasicLit)
	if !ok || literal.Kind != token.STRING {
		return ""
	}
	value, err := strconv.Unquote(literal.Value)
	if err != nil {
		return ""
	}
	return value
}

func addMessage(messages map[string]Translation, id, plural, context string) {
	if id == "" {
		return
	}
	key := id
	if context != "" {
		key = context + "\x04" + id
	}
	existing, ok := messages[key]
	if !ok {
		messages[key] = Translation{Context: context, ID: id, Plural: plural}
		return
	}
	if existing.Plural == "" && plural != "" {
		existing.Plural = plural
		messages[key] = existing
	}
}

func parseMakeMessages(args []string) (makeMessagesOptions, error) {
	options := makeMessagesOptions{locales: make(map[string]bool), verbosity: 1}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--no-wrap" || arg == "--all":
		case arg == "--locale" || arg == "-l":
			if i+1 >= len(args) {
				return options, fmt.Errorf("%s needs a value", arg)
			}
			i++
			options.locales[args[i]] = true
		case strings.HasPrefix(arg, "--locale="):
			value := strings.TrimPrefix(arg, "--locale=")
			for _, locale := range strings.Split(value, ",") {
				if locale = strings.TrimSpace(locale); locale != "" {
					options.locales[locale] = true
				}
			}
		case arg == "--path" || arg == "-p":
			if i+1 >= len(args) {
				return options, fmt.Errorf("%s needs a value", arg)
			}
			i++
			options.paths = append(options.paths, args[i])
		case strings.HasPrefix(arg, "--path="):
			options.paths = append(options.paths, strings.TrimPrefix(arg, "--path="))
		case arg == "--ignore" || arg == "-i":
			if i+1 >= len(args) {
				return options, fmt.Errorf("%s needs a pattern", arg)
			}
			i++
			pattern, err := regexp.Compile(args[i])
			if err != nil {
				return options, fmt.Errorf("invalid --ignore: %w", err)
			}
			options.ignores = append(options.ignores, pattern)
		case strings.HasPrefix(arg, "--ignore="):
			pattern, err := regexp.Compile(strings.TrimPrefix(arg, "--ignore="))
			if err != nil {
				return options, fmt.Errorf("invalid --ignore: %w", err)
			}
			options.ignores = append(options.ignores, pattern)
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
			return options, fmt.Errorf("unknown makemessages argument %q", arg)
		}
	}
	return options, nil
}
