// Package apps keeps the registry of installed Foundry applications, the
// counterpart of Django's django.apps.
//
// Every application package registers itself from an init function:
//
//	func init() {
//		foundry.RegisterApp(foundry.AppConfig{
//			Name:  "github.com/acme/blog",
//			Label: "blog",
//		})
//	}
//
// Labels must be unique across the project because they prefix table names and
// permission codenames.
package apps

import (
	"path"
	"sort"
	"strings"
	"sync"
	"unicode"

	"github.com/rroblf01/foundry/v2/errs"
)

// Config describes an installed application. It is the Foundry counterpart of
// Django's AppConfig.
type Config struct {
	// Name is the Go import path of the application package, for example
	// "github.com/acme/blog". It is required and must be unique.
	Name string

	// Label is the short identifier used in database table prefixes and
	// permission names. When empty it is derived from the last element of
	// Name. It must match [a-z][a-z0-9_]*.
	Label string

	// Path is the optional filesystem directory of the application.
	Path string

	// VerboseName is the human readable name displayed by the admin.
	VerboseName string
}

var (
	mu      sync.RWMutex
	byLabel = make(map[string]Config)
	byName  = make(map[string]Config)
)

// Register adds an application to the global registry. Registering the same
// Name twice is a no-op; registering a different application with an already
// used Label returns ErrImproperlyConfigured.
func Register(c Config) error {
	name := strings.TrimSpace(c.Name)
	if name == "" {
		return errs.ImproperlyConfigured("app config requires a Name (the import path)")
	}
	label := strings.TrimSpace(c.Label)
	if label == "" {
		label = DefaultLabel(name)
	}
	if !validLabel(label) {
		return errs.ImproperlyConfigured("invalid app label %q: labels must match [a-z][a-z0-9_]*", label)
	}

	c.Name = name
	c.Label = label

	mu.Lock()
	defer mu.Unlock()

	if existing, ok := byLabel[label]; ok {
		if existing.Name == name {
			return nil
		}
		return errs.ImproperlyConfigured("app label %q is already used by %q", label, existing.Name)
	}
	if existing, ok := byName[name]; ok {
		return errs.ImproperlyConfigured("app %q is already registered with label %q", name, existing.Label)
	}
	byLabel[label] = c
	byName[name] = c
	return nil
}

// MustRegister is Register but panics on error. It is meant for init
// functions, where returning an error is not possible.
func MustRegister(c Config) {
	if err := Register(c); err != nil {
		panic(err)
	}
}

// Get returns the application registered with label.
func Get(label string) (Config, bool) {
	mu.RLock()
	defer mu.RUnlock()
	c, ok := byLabel[label]
	return c, ok
}

// ByName returns the application registered with the given import path.
func ByName(name string) (Config, bool) {
	mu.RLock()
	defer mu.RUnlock()
	c, ok := byName[name]
	return c, ok
}

// All returns every registered application sorted by label.
func All() []Config {
	mu.RLock()
	defer mu.RUnlock()
	out := make([]Config, 0, len(byLabel))
	for _, c := range byLabel {
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Label < out[j].Label })
	return out
}

// Reset clears the registry. It exists for tests and must not be used by
// application code.
func Reset() {
	mu.Lock()
	defer mu.Unlock()
	byLabel = make(map[string]Config)
	byName = make(map[string]Config)
}

// DefaultLabel derives an application label from an import path, following
// Django's convention of using the last component. Characters that are not
// valid in a label are replaced with underscores.
func DefaultLabel(name string) string {
	base := path.Base(strings.TrimSpace(name))
	var b strings.Builder
	lastUnderscore := false
	for _, r := range base {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			b.WriteRune(unicode.ToLower(r))
			lastUnderscore = false
		case r == '_' || r == '-' || r == '.':
			if !lastUnderscore && b.Len() > 0 {
				b.WriteByte('_')
				lastUnderscore = true
			}
		}
	}
	label := strings.Trim(b.String(), "_")
	if label == "" {
		return "app"
	}
	if first := rune(label[0]); first < 'a' || first > 'z' {
		return "app_" + label
	}
	return label
}

func validLabel(label string) bool {
	if label == "" {
		return false
	}
	for i, r := range label {
		switch {
		case r >= 'a' && r <= 'z':
		case i > 0 && r >= '0' && r <= '9':
		case i > 0 && r == '_':
		default:
			return false
		}
	}
	return true
}
