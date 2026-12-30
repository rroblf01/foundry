package migrations

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/rroblf01/foundry/v3/db"
)

// Zero is the MigrateTo target that unapplies every migration of an app.
const Zero = "zero"

// MigrateTo brings one app to a given migration, like Django's
// "migrate app 0002". target is a migration name, a unique prefix of it or
// Zero. A pending target is applied together with its dependencies; an applied
// one causes every later migration of the app, and whatever depends on them, to
// be unapplied. It returns the migrations applied or the names unapplied.
func MigrateTo(ctx context.Context, connection db.DB, all []*Migration, app, target string, options ApplyOptions) ([]AppliedMigration, []string, error) {
	if err := ensureRecorder(ctx, connection); err != nil {
		return nil, nil, err
	}
	applied, err := Applied(ctx, connection)
	if err != nil {
		return nil, nil, err
	}
	markSquashed(all, applied)
	ordered, err := orderMigrations(all, applied)
	if err != nil {
		return nil, nil, err
	}
	index, err := findTarget(ordered, app, target)
	if err != nil {
		return nil, nil, err
	}
	if index >= 0 {
		key := migrationKey(app, ordered[index].Name)
		if !applied[key] {
			options.Target = key
			newly, err := ApplyWithOptions(ctx, connection, all, options)
			return newly, nil, err
		}
	}
	if !options.SkipLock {
		lock := &MigrationLock{DB: connection, TTL: options.LockTTL, Wait: options.LockWait}
		release, err := lock.Acquire(ctx)
		if err != nil {
			return nil, nil, err
		}
		defer release()
	}
	names, err := unapplyAfter(ctx, connection, ordered, applied, app, index, options.Fake)
	return nil, names, err
}

// findTarget returns the position of the target in ordered, or -1 for Zero.
func findTarget(ordered []*Migration, app, target string) (int, error) {
	var matches []int
	known := false
	for i, migration := range ordered {
		if migration.App != app {
			continue
		}
		known = true
		if migration.Name == target {
			return i, nil
		}
		if strings.HasPrefix(migration.Name, target) {
			matches = append(matches, i)
		}
	}
	switch {
	case !known:
		return 0, fmt.Errorf("migrations: no migrations for app %q", app)
	case target == Zero:
		return -1, nil
	case len(matches) == 1:
		return matches[0], nil
	case len(matches) > 1:
		return 0, fmt.Errorf("migrations: %q matches several migrations of app %q", target, app)
	}
	return 0, fmt.Errorf("migrations: no migration %q in app %q", target, app)
}

// unapplyAfter reverses the applied migrations of app ordered after index,
// preceded by the applied migrations that depend on them.
func unapplyAfter(ctx context.Context, connection db.DB, ordered []*Migration, applied map[string]bool, app string, index int, fake bool) ([]string, error) {
	doomed := make(map[string]bool)
	doomedApps := make(map[string]bool)
	before := make(map[string]*State)
	state := NewState()
	var history []*Migration
	for i, migration := range ordered {
		key := migrationKey(migration.App, migration.Name)
		if !applied[key] {
			continue
		}
		revert := migration.App == app && i > index
		for _, dependency := range migration.Dependencies {
			if doomed[migrationKey(dependency.App, dependency.Name)] ||
				dependency.Name == "__first__" && index < 0 && dependency.App == app && doomedApps[app] {
				revert = true
			}
		}
		if revert {
			doomed[key] = true
			doomedApps[migration.App] = true
		}
		before[key] = state.clone()
		if err := state.Apply(migration.Operations); err != nil {
			return nil, fmt.Errorf("%s: %w", key, err)
		}
		history = append(history, migration)
	}
	var names []string
	for _, migration := range slices.Backward(history) {
		key := migrationKey(migration.App, migration.Name)
		if !doomed[key] {
			continue
		}
		if !fake {
			if err := unapplyMigration(ctx, connection, migration, before[key]); err != nil {
				return names, err
			}
		}
		if err := unrecordMigration(ctx, connection, migration); err != nil {
			return names, err
		}
		names = append(names, key)
	}
	return names, nil
}

// markSquashed counts a squashed migration as applied when everything it
// replaces is, even before "migrate" has recorded it.
func markSquashed(all []*Migration, applied map[string]bool) {
	for _, migration := range all {
		if len(migration.Replaces) == 0 {
			continue
		}
		complete := true
		for _, replaced := range migration.Replaces {
			complete = complete && applied[replaced]
		}
		if complete {
			applied[migrationKey(migration.App, migration.Name)] = true
		}
	}
}

// unrecordMigration forgets a reverted migration together with the ones it
// replaces; otherwise the next run would consider it applied.
func unrecordMigration(ctx context.Context, connection db.DB, migration *Migration) error {
	if err := unrecord(ctx, connection, migration.App, migration.Name); err != nil {
		return err
	}
	for _, replaced := range migration.Replaces {
		app, name, ok := strings.Cut(replaced, ".")
		if !ok {
			continue
		}
		if err := unrecord(ctx, connection, app, name); err != nil {
			return err
		}
	}
	return nil
}
