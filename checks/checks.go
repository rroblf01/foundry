// Package checks implements Django-style system checks: configuration, model,
// field and admin validations that can be run from the check command.
package checks

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/rroblf01/foundry/v3/apps"
	"github.com/rroblf01/foundry/v3/conf"
	"github.com/rroblf01/foundry/v3/orm"
)

// Level is the severity of a check result.
type Level int

const (
	// Debug is diagnostic information.
	Debug Level = iota
	// Info is informational.
	Info
	// Warning is a non-fatal issue.
	Warning
	// Error is a fatal configuration or schema problem.
	Error
	// Critical means the project cannot start.
	Critical
)

// String returns the Django-style level name.
func (l Level) String() string {
	switch l {
	case Debug:
		return "DEBUG"
	case Info:
		return "INFO"
	case Warning:
		return "WARNING"
	case Error:
		return "ERROR"
	case Critical:
		return "CRITICAL"
	}
	return "UNKNOWN"
}

// Check is one result returned by a system check.
type Check struct {
	ID      string
	Level   Level
	Message string
	Hint    string
}

// String renders the check for command-line output.
func (c Check) String() string {
	text := fmt.Sprintf("%s: %s: %s", c.ID, c.Level, c.Message)
	if c.Hint != "" {
		text += " (" + c.Hint + ")"
	}
	return text
}

// CheckFunc returns checks for the active settings.
type CheckFunc func(context.Context, *conf.Settings) []Check

type registration struct {
	tags []string
	fn   CheckFunc
}

var (
	mu       sync.RWMutex
	registry []registration
)

// Register adds a check function. tags limit it to RunWithTags calls; an empty
// tag list runs for every selection.
func Register(tags []string, fn CheckFunc) {
	if fn == nil {
		panic("checks: nil check function")
	}
	mu.Lock()
	registry = append(registry, registration{tags: append([]string(nil), tags...), fn: fn})
	mu.Unlock()
}

// Tags returns the sorted tags of the registered checks.
func Tags() []string {
	mu.RLock()
	defer mu.RUnlock()
	var tags []string
	for _, item := range registry {
		tags = append(tags, item.tags...)
	}
	slices.Sort(tags)
	return slices.Compact(tags)
}

// Run executes every applicable check.
func Run(ctx context.Context, settings *conf.Settings, tags ...string) []Check {
	selected := make(map[string]bool, len(tags))
	for _, tag := range tags {
		selected[tag] = true
	}
	mu.RLock()
	registrations := append([]registration(nil), registry...)
	mu.RUnlock()
	var out []Check
	for _, item := range registrations {
		if len(selected) > 0 {
			if !matchesTags(item.tags, selected) {
				continue
			}
		} else if hasTag(item.tags, "deploy") {
			// Deployment checks are opt-in and must not run for a plain check.
			continue
		}
		out = append(out, item.fn(ctx, settings)...)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Level != out[j].Level {
			return out[i].Level > out[j].Level
		}
		if out[i].ID != out[j].ID {
			return out[i].ID < out[j].ID
		}
		return out[i].Message < out[j].Message
	})
	return out
}

// HasErrors reports whether any result is Error or Critical.
func HasErrors(results []Check) bool {
	for _, result := range results {
		if result.Level >= Error {
			return true
		}
	}
	return false
}

// CountErrors returns the number of Error/Critical results.
func CountErrors(results []Check) int {
	count := 0
	for _, result := range results {
		if result.Level >= Error {
			count++
		}
	}
	return count
}

// IsBlankSettings reports whether settings were never configured. Checks skip
// configuration rules in that case, which keeps zero-value test environments
// usable.
func IsBlankSettings(settings *conf.Settings) bool {
	if settings == nil {
		return true
	}
	return settings.SecretKey == "" && len(settings.InstalledApps) == 0 &&
		len(settings.Databases) == 0 && settings.RootHandler == nil &&
		settings.TimeZone == "" && settings.DefaultAutoField == ""
}

func matchesTags(tags []string, selected map[string]bool) bool {
	for _, tag := range tags {
		if selected[tag] {
			return true
		}
	}
	return false
}

func hasTag(tags []string, want string) bool {
	for _, tag := range tags {
		if tag == want {
			return true
		}
	}
	return false
}

func init() {
	Register([]string{"config"}, func(_ context.Context, settings *conf.Settings) []Check {
		return checkSettings(settings)
	})
	Register([]string{"models"}, func(_ context.Context, _ *conf.Settings) []Check {
		return checkModels(orm.Schema())
	})
	Register([]string{"fields"}, func(_ context.Context, _ *conf.Settings) []Check {
		return checkFields(orm.Schema())
	})
}

func checkSettings(settings *conf.Settings) []Check {
	if IsBlankSettings(settings) {
		return nil
	}
	var out []Check
	if strings.TrimSpace(settings.SecretKey) == "" {
		out = append(out, Check{ID: "config.E001", Level: Error,
			Message: "SecretKey is not set.",
			Hint:    "Set a strong, random SecretKey of at least 32 characters."})
	} else if !settings.Debug && len(settings.SecretKey) < 32 {
		out = append(out, Check{ID: "config.E002", Level: Error,
			Message: "SecretKey is shorter than 32 characters.",
			Hint:    "Use a random key of at least 32 characters outside development."})
	}
	if !settings.Debug && len(settings.AllowedHosts) == 0 {
		out = append(out, Check{ID: "config.E003", Level: Error,
			Message: "AllowedHosts is empty while Debug is false.",
			Hint:    "Add the host names that serve this application."})
	}
	if _, ok := settings.Databases["default"]; !ok {
		out = append(out, Check{ID: "config.E004", Level: Error,
			Message: `No "default" database is configured.`,
			Hint:    "Add Databases[\"default\"]."})
	}
	for alias, database := range settings.Databases {
		engine := strings.ToLower(strings.TrimSpace(database.Engine))
		switch engine {
		case conf.EnginePostgres, conf.EngineSQLite, conf.EngineMySQL, "postgresql", "pg", "sqlite3", "mariadb":
		default:
			out = append(out, Check{ID: "config.E005", Level: Error,
				Message: fmt.Sprintf("Database %q has unknown engine %q.", alias, database.Engine),
				Hint:    "Use postgres, mysql or sqlite."})
		}
	}
	if settings.RootHandler == nil && !settings.Debug {
		out = append(out, Check{ID: "config.W001", Level: Warning,
			Message: "RootHandler is nil.", Hint: "Assign the URL router to Settings.RootHandler."})
	}
	if settings.TimeZone != "" {
		if _, err := time.LoadLocation(settings.TimeZone); err != nil {
			out = append(out, Check{ID: "config.E006", Level: Error,
				Message: fmt.Sprintf("Invalid TimeZone %q.", settings.TimeZone), Hint: err.Error()})
		}
	}
	if settings.DefaultAutoField != "" {
		switch settings.DefaultAutoField {
		case "AutoField", "BigAutoField", "SmallAutoField":
		default:
			out = append(out, Check{ID: "config.E007", Level: Error,
				Message: fmt.Sprintf("Unknown DefaultAutoField %q.", settings.DefaultAutoField)})
		}
	}
	for _, name := range settings.InstalledApps {
		if _, ok := apps.ByName(name); !ok {
			out = append(out, Check{ID: "config.E008", Level: Error,
				Message: fmt.Sprintf("Installed app %q is not registered.", name),
				Hint:    "Import the app package and register it in init."})
		}
	}
	return out
}

func checkModels(models []orm.SchemaModel) []Check {
	var out []Check
	tables := make(map[string]string)
	for _, model := range models {
		if strings.TrimSpace(model.Table) == "" {
			out = append(out, Check{ID: "models.E001", Level: Error,
				Message: fmt.Sprintf("Model %s has no table name.", model.Name)})
		} else if previous, exists := tables[model.Table]; exists {
			out = append(out, Check{ID: "models.E002", Level: Error,
				Message: fmt.Sprintf("Models %s and %s share table %q.", previous, model.Name, model.Table)})
		} else {
			tables[model.Table] = model.Name
		}
		if len(model.Fields) == 0 {
			out = append(out, Check{ID: "models.E003", Level: Error,
				Message: fmt.Sprintf("Model %s has no fields.", model.Name)})
			continue
		}
		columns := make(map[string]string)
		primaryKeys := 0
		for _, field := range model.Fields {
			if field.Column == "" {
				out = append(out, Check{ID: "models.E004", Level: Error,
					Message: fmt.Sprintf("Field %s.%s has no column.", model.Name, field.Name)})
			} else if previous, exists := columns[field.Column]; exists {
				out = append(out, Check{ID: "models.E005", Level: Error,
					Message: fmt.Sprintf("Model %s fields %s and %s share column %q.",
						model.Name, previous, field.Name, field.Column)})
			} else {
				columns[field.Column] = field.Name
			}
			if field.PrimaryKey {
				primaryKeys++
			}
		}
		if primaryKeys == 0 {
			out = append(out, Check{ID: "models.E006", Level: Error,
				Message: fmt.Sprintf("Model %s has no primary key.", model.Name)})
		}
	}
	return out
}

func checkFields(models []orm.SchemaModel) []Check {
	var out []Check
	for _, model := range models {
		for _, field := range model.Fields {
			if field.PrimaryKey && field.Null {
				out = append(out, Check{ID: "fields.E001", Level: Error,
					Message: fmt.Sprintf("Primary key %s.%s cannot be null.", model.Name, field.Name)})
			}
			if field.Auto && !field.PrimaryKey {
				out = append(out, Check{ID: "fields.E002", Level: Error,
					Message: fmt.Sprintf("Auto field %s.%s is not a primary key.", model.Name, field.Name)})
			}
			if field.Type == "ForeignKey" || field.Type == "OneToOne" {
				if field.TargetTable == "" || field.TargetColumn == "" {
					out = append(out, Check{ID: "fields.E003", Level: Error,
						Message: fmt.Sprintf("Relation %s.%s has no valid target.", model.Name, field.Name)})
				}
				switch strings.ToUpper(field.OnDelete) {
				case "", "CASCADE", "SET_NULL", "SET NULL", "RESTRICT", "NO ACTION", "PROTECT", "SET_DEFAULT", "SET DEFAULT", "DO_NOTHING":
				default:
					out = append(out, Check{ID: "fields.E004", Level: Error,
						Message: fmt.Sprintf("Relation %s.%s has invalid on_delete %q.",
							model.Name, field.Name, field.OnDelete)})
				}
			}
			if field.Type == "CharField" && field.MaxLength <= 0 {
				out = append(out, Check{ID: "fields.E005", Level: Error,
					Message: fmt.Sprintf("CharField %s.%s has no max_length.", model.Name, field.Name)})
			}
		}
	}
	return out
}
