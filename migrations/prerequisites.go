package migrations

import (
	"context"
	"fmt"
	"sort"
	"sync"

	"github.com/rroblf01/foundry/v3/db"
)

// Prerequisite prepares a connection before migrations are applied. It is used
// by built-in applications whose tables migrations may depend on.
type Prerequisite func(context.Context, db.DB) error

var prerequisites struct {
	sync.RWMutex
	funcs  []Prerequisite
	tables map[string]bool
}

// RegisterPrerequisite registers a setup function that runs before pending
// migrations are applied to a connection.
func RegisterPrerequisite(fn Prerequisite) {
	registerPrerequisite(nil, fn)
}

// RegisterTablePrerequisite registers a setup function that owns the given
// tables. Migration operations that would create those tables are skipped
// because the prerequisite has already created them.
func RegisterTablePrerequisite(tables []string, fn Prerequisite) {
	registerPrerequisite(tables, fn)
}

func registerPrerequisite(tables []string, fn Prerequisite) {
	if fn == nil {
		return
	}
	prerequisites.Lock()
	defer prerequisites.Unlock()
	prerequisites.funcs = append(prerequisites.funcs, fn)
	if len(tables) > 0 {
		if prerequisites.tables == nil {
			prerequisites.tables = make(map[string]bool, len(tables))
		}
		for _, table := range tables {
			if table != "" {
				prerequisites.tables[table] = true
			}
		}
	}
}

// PrerequisiteTables returns the tables owned by registered prerequisites in
// sorted order.
func PrerequisiteTables() []string {
	prerequisites.RLock()
	tables := make([]string, 0, len(prerequisites.tables))
	for table := range prerequisites.tables {
		tables = append(tables, table)
	}
	prerequisites.RUnlock()
	sort.Strings(tables)
	return tables
}

func isPrerequisiteTable(table string) bool {
	if table == "" {
		return false
	}
	prerequisites.RLock()
	managed := prerequisites.tables[table]
	prerequisites.RUnlock()
	return managed
}

// RunPrerequisites executes the registered prerequisites for connection.
func RunPrerequisites(ctx context.Context, connection db.DB) error {
	return runPrerequisites(ctx, connection)
}

func runPrerequisites(ctx context.Context, connection db.DB) error {
	prerequisites.RLock()
	hooks := append([]Prerequisite(nil), prerequisites.funcs...)
	prerequisites.RUnlock()
	for _, hook := range hooks {
		if err := hook(ctx, connection); err != nil {
			return err
		}
	}
	return nil
}

var postMigrate []Prerequisite

// RegisterPostMigrate registers a function the "migrate" and "flush" commands
// run once the schema is in place, like Django's post_migrate signal.
func RegisterPostMigrate(fn Prerequisite) {
	if fn == nil {
		return
	}
	prerequisites.Lock()
	defer prerequisites.Unlock()
	postMigrate = append(postMigrate, fn)
}

func runPostMigrate(ctx context.Context, connection db.DB) error {
	prerequisites.RLock()
	hooks := append([]Prerequisite(nil), postMigrate...)
	prerequisites.RUnlock()
	for _, hook := range hooks {
		if err := hook(ctx, connection); err != nil {
			return fmt.Errorf("migrations: post-migrate: %w", err)
		}
	}
	return nil
}
