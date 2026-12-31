package templates

import (
	"fmt"
	"io"
	"path"
	"slices"
	"strings"

	"github.com/rroblf01/foundry/v3/conf"
)

func isRelativeName(name string) bool {
	return strings.HasPrefix(name, "./") || strings.HasPrefix(name, "../")
}

// resolveTemplateName resolves the "./" and "../" names of {% extends %} and
// {% include %} against the directory of the current template, as Django does.
func resolveTemplateName(current, name string) (string, error) {
	if !isRelativeName(name) {
		return name, nil
	}
	current, _, _ = strings.Cut(current, "#")
	file, partial, hasPartial := strings.Cut(name, "#")
	resolved := path.Join(path.Dir(current), file)
	if resolved == "." || resolved == ".." || strings.HasPrefix(resolved, "../") {
		return "", fmt.Errorf("templates: %q points outside the template directory of %q", name, current)
	}
	if resolved == current {
		return "", fmt.Errorf("templates: %q in %q includes itself", name, current)
	}
	if hasPartial {
		resolved += "#" + partial
	}
	return resolved, nil
}

// debugNode implements {% debug %}: the context, only with Settings.Debug or
// Engine.Debug.
type debugNode struct{}

func writeDebug(w io.Writer, state *renderState, ctx *context) error {
	settings, ok := conf.Lookup()
	if !state.engine.Debug && !(ok && settings.Debug) {
		return nil
	}
	data := ctx.flatten()
	keys := make([]string, 0, len(data))
	for key := range data {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	var out strings.Builder
	for _, key := range keys {
		fmt.Fprintf(&out, "%s = %+v\n", key, data[key])
	}
	_, err := io.WriteString(w, escapeHTML(out.String()))
	return err
}
