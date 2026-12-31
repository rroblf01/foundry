package migrations

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/rroblf01/foundry/v3/db"
	"github.com/rroblf01/foundry/v3/db/sqlite"
	"github.com/rroblf01/foundry/v3/errs"
	"github.com/rroblf01/foundry/v3/internal/query"
	"github.com/rroblf01/foundry/v3/orm"
)

// ApplyOptions customises a migration run.
type ApplyOptions struct {
	Fake        bool
	FakeInitial bool
	App         string
	// Target limits the run to one migration ("app.name") and its
	// dependencies. It takes precedence over App.
	Target   string
	SkipLock bool
	LockTTL  time.Duration
	// LockWait bounds how long to wait for another migration process to
	// release the migration lock. Zero fails immediately with ErrLocked.
	LockWait time.Duration
	// StatementTimeout applies SET LOCAL statement_timeout for PostgreSQL
	// atomic migrations. Zero leaves the server default unchanged.
	StatementTimeout time.Duration
}

// AppliedMigration reports one migration handled by a run.
type AppliedMigration struct {
	Name  string
	Faked bool
}

// Apply executes every pending migration in order and records it. It returns
// the names of the migrations that were applied.
func Apply(ctx context.Context, connection db.DB, all []*Migration) ([]string, error) {
	applied, err := ApplyWithOptions(ctx, connection, all, ApplyOptions{})
	if err != nil {
		return nil, err
	}
	names := make([]string, len(applied))
	for i := range applied {
		names[i] = applied[i].Name
	}
	return names, nil
}

// ApplyWithOptions applies migrations and reports whether each was faked.
func ApplyWithOptions(ctx context.Context, connection db.DB, all []*Migration, options ApplyOptions) ([]AppliedMigration, error) {
	if err := ensureRecorder(ctx, connection); err != nil {
		return nil, err
	}
	if !options.SkipLock {
		lock := &MigrationLock{DB: connection, TTL: options.LockTTL, Wait: options.LockWait}
		release, err := lock.Acquire(ctx)
		if err != nil {
			return nil, err
		}
		defer release()
	}
	if !options.Fake {
		if err := runPrerequisites(ctx, connection); err != nil {
			return nil, err
		}
	}
	applied, err := Applied(ctx, connection)
	if err != nil {
		return nil, err
	}
	if err := checkMigrationConflicts(all); err != nil {
		return nil, err
	}
	state := NewState()
	var newlyApplied []AppliedMigration
	ordered, err := orderMigrations(all, applied)
	if err != nil {
		return nil, err
	}
	var selected map[string]bool
	switch {
	case options.Target != "":
		selected = migrationClosure(all, func(m *Migration) bool {
			return migrationKey(m.App, m.Name) == options.Target
		})
	case options.App != "":
		selected = migrationClosure(all, func(m *Migration) bool { return m.App == options.App })
	}

	for _, migration := range ordered {
		key := migrationKey(migration.App, migration.Name)
		if applied[key] {
			if err := state.Apply(migration.Operations); err != nil {
				return nil, fmt.Errorf("%s: %w", key, err)
			}
			continue
		}
		if selected != nil && !selected[key] {
			continue
		}
		faked := options.Fake
		if !faked && options.FakeInitial && strings.HasSuffix(migration.Name, "initial") {
			exists, err := initialTablesExist(ctx, connection, migration)
			if err != nil {
				return nil, err
			}
			faked = exists
		}
		if faked {
			if err := state.Apply(migration.Operations); err != nil {
				return nil, fmt.Errorf("%s: %w", key, err)
			}
			if err := record(ctx, connection, migration.App, migration.Name); err != nil {
				return nil, err
			}
			applied[key] = true
			newlyApplied = append(newlyApplied, AppliedMigration{Name: key, Faked: true})
			continue
		}
		if len(migration.Replaces) > 0 {
			replacedCount := 0
			for _, replaced := range migration.Replaces {
				if applied[replaced] {
					replacedCount++
				}
			}
			if replacedCount == len(migration.Replaces) {
				if err := state.Apply(migration.Operations); err != nil {
					return nil, fmt.Errorf("%s: %w", key, err)
				}
				if err := record(ctx, connection, migration.App, migration.Name); err != nil {
					return nil, err
				}
				applied[key] = true
				newlyApplied = append(newlyApplied, AppliedMigration{Name: key})
				continue
			}
			if replacedCount > 0 {
				return nil, fmt.Errorf("migrations: squashed migration %s is partially applied", key)
			}
		}
		if err := applyMigration(ctx, connection, migration, options, state); err != nil {
			return nil, err
		}
		if err := record(ctx, connection, migration.App, migration.Name); err != nil {
			return nil, err
		}
		applied[key] = true
		newlyApplied = append(newlyApplied, AppliedMigration{Name: key})
	}
	return newlyApplied, nil
}

func operationsRequireNonAtomic(operations []Operation) bool {
	for _, operation := range operations {
		switch typed := operation.(type) {
		case CreateIndex:
			if typed.Concurrently {
				return true
			}
		case AddIndex:
			if typed.Index.Concurrently {
				return true
			}
		case CreateModel:
			for _, index := range typed.Indexes {
				if index.Concurrently {
					return true
				}
			}
		}
	}
	return false
}

func applyMigration(ctx context.Context, connection db.DB, migration *Migration, options ApplyOptions, state *State) error {
	atomic := migration.Atomic == nil || *migration.Atomic
	if operationsRequireNonAtomic(migration.Operations) {
		if migration.Atomic != nil && *migration.Atomic {
			return fmt.Errorf("%s.%s: migration uses CONCURRENTLY and must run non-atomically", migration.App, migration.Name)
		}
		atomic = false
	}
	var tx db.Tx
	if atomic {
		opened, err := connection.Begin(ctx)
		if err != nil {
			return err
		}
		tx = opened
		if options.StatementTimeout > 0 && strings.EqualFold(connection.Dialect().Name(), "postgres") {
			if _, err := tx.Exec(ctx, fmt.Sprintf("SET LOCAL statement_timeout = '%dms'", options.StatementTimeout.Milliseconds())); err != nil {
				_ = tx.Rollback(ctx)
				return fmt.Errorf("migrations: set statement timeout: %w", err)
			}
		}
	} else {
		tx = directTx{DB: connection}
	}
	for _, operation := range migration.Operations {
		if err := applyOperation(ctx, tx, operation, state); err != nil {
			_ = tx.Rollback(ctx)
			return fmt.Errorf("%s.%s: %w", migration.App, migration.Name, err)
		}
		if err := state.Apply([]Operation{operation}); err != nil {
			_ = tx.Rollback(ctx)
			return err
		}
	}
	if atomic {
		if err := tx.Commit(ctx); err != nil {
			return fmt.Errorf("%s.%s: %w", migration.App, migration.Name, err)
		}
	} else if err := tx.Commit(ctx); err != nil {
		return err
	}
	return nil
}

type directTx struct{ db.DB }

func (directTx) Commit(context.Context) error   { return nil }
func (directTx) Rollback(context.Context) error { return nil }

func checkMigrationConflicts(all []*Migration) error {
	byApp := make(map[string][]*Migration)
	for _, migration := range all {
		byApp[migration.App] = append(byApp[migration.App], migration)
	}
	for app, migrations := range byApp {
		hasDependencies := false
		referenced := make(map[string]bool)
		for _, migration := range migrations {
			if len(migration.Dependencies) > 0 {
				hasDependencies = true
			}
			for _, dependency := range migration.Dependencies {
				if dependency.App == app {
					referenced[migrationKey(app, dependency.Name)] = true
				}
			}
		}
		if !hasDependencies {
			continue
		}
		var leaves []*Migration
		for _, migration := range migrations {
			if !referenced[migrationKey(app, migration.Name)] {
				leaves = append(leaves, migration)
			}
		}
		if len(leaves) <= 1 {
			continue
		}
		leafKeys := make(map[string]bool, len(leaves))
		for _, leaf := range leaves {
			leafKeys[migrationKey(app, leaf.Name)] = true
		}
		merged := false
		for _, migration := range migrations {
			dependencies := make(map[string]bool)
			for _, dependency := range migration.Dependencies {
				if dependency.App == app {
					dependencies[migrationKey(app, dependency.Name)] = true
				}
			}
			allLeaves := true
			for key := range leafKeys {
				if !dependencies[key] {
					allLeaves = false
					break
				}
			}
			if allLeaves {
				merged = true
				break
			}
		}
		if !merged {
			names := make([]string, len(leaves))
			for i, leaf := range leaves {
				names[i] = leaf.Name
			}
			return fmt.Errorf("migrations: conflicting leaf migrations in %s: %s (create a merge with makemigrations --merge)", app, strings.Join(names, ", "))
		}
	}
	return nil
}

// migrationClosure selects the wanted migrations and everything they depend on.
func migrationClosure(all []*Migration, wanted func(*Migration) bool) map[string]bool {
	byKey := make(map[string]*Migration, len(all))
	aliases := make(map[string]string)
	firstByApp := make(map[string]string)
	for _, migration := range all {
		key := migrationKey(migration.App, migration.Name)
		byKey[key] = migration
		for _, replaced := range migration.Replaces {
			aliases[replaced] = key
		}
		if _, ok := firstByApp[migration.App]; !ok {
			firstByApp[migration.App] = key
		}
	}
	selected := make(map[string]bool)
	var include func(*Migration)
	include = func(migration *Migration) {
		key := migrationKey(migration.App, migration.Name)
		if selected[key] {
			return
		}
		selected[key] = true
		for _, dependency := range migration.Dependencies {
			depKey := migrationKey(dependency.App, dependency.Name)
			if dependency.Name == "__first__" {
				if first, ok := firstByApp[dependency.App]; ok {
					depKey = first
				}
			}
			if alias, ok := aliases[depKey]; ok {
				depKey = alias
			}
			if target, ok := byKey[depKey]; ok {
				include(target)
			}
		}
	}
	for _, migration := range all {
		if wanted(migration) {
			include(migration)
		}
	}
	return selected
}

func orderMigrations(all []*Migration, applied map[string]bool) ([]*Migration, error) {
	byKey := make(map[string]*Migration, len(all))
	aliases := make(map[string]string)
	for _, migration := range all {
		key := migrationKey(migration.App, migration.Name)
		byKey[key] = migration
		for _, replaced := range migration.Replaces {
			aliases[replaced] = key
		}
	}
	state := make(map[string]int, len(all))
	ordered := make([]*Migration, 0, len(all))
	var visit func(string) error
	visit = func(key string) error {
		if target, ok := aliases[key]; ok {
			key = target
		}
		if state[key] == 2 {
			return nil
		}
		if state[key] == 1 {
			return fmt.Errorf("migrations: dependency cycle at %s", key)
		}
		migration, ok := byKey[key]
		if !ok {
			if applied[key] {
				return nil
			}
			return fmt.Errorf("migrations: missing dependency %s", key)
		}
		state[key] = 1
		for _, dependency := range migration.Dependencies {
			dependencyKey := migrationKey(dependency.App, dependency.Name)
			if dependency.Name == "__first__" {
				first := ""
				for candidate := range byKey {
					if strings.HasPrefix(candidate, dependency.App+".") && (first == "" || candidate < first) {
						first = candidate
					}
				}
				if first == "" {
					if applied[dependencyKey] {
						continue
					}
					return fmt.Errorf("migrations: missing dependency %s", dependencyKey)
				}
				dependencyKey = first
			}
			if err := visit(dependencyKey); err != nil {
				return err
			}
		}
		state[key] = 2
		ordered = append(ordered, migration)
		return nil
	}
	for _, migration := range all {
		if err := visit(migrationKey(migration.App, migration.Name)); err != nil {
			return nil, err
		}
	}
	return ordered, nil
}

// sqliteAlterer is optionally implemented by the SQLite transaction. It allows
// migrations to change table structure, which SQLite does not express with
// plain ALTER TABLE statements.
type sqliteAlterer interface {
	AddColumn(ctx context.Context, table, name, declType string, defaultValue any) error
	DropColumn(ctx context.Context, table, name string) error
	RenameColumn(ctx context.Context, table, from, to string) error
	RenameTable(ctx context.Context, table, to string) error
	AlterColumnType(ctx context.Context, table, column, declType string) error
	AlterColumnOptions(ctx context.Context, table, column, declType string, notNull bool, defaultSQL string) error
	AlterColumnReference(ctx context.Context, table, column, targetTable, targetColumn, onDelete string) error
	AlterPrimaryKey(ctx context.Context, table string, columns []string) error
	AddCheckConstraint(ctx context.Context, table, name, check string) error
	RemoveConstraint(ctx context.Context, table, name string) error
	AddForeignKey(ctx context.Context, table, name string, columns []string, refTable string, refColumns []string, onDelete string) error
	RenameIndex(ctx context.Context, from, to string) error
}

func joinColumnType(dialectName, sqlType string) string {
	lower := strings.ToLower(sqlType)
	switch {
	case strings.Contains(lower, "bigserial"), strings.Contains(lower, "bigint"):
		return columnType(dialectName, "bigint")
	case strings.Contains(lower, "serial"), strings.Contains(lower, "int"):
		return columnType(dialectName, "integer")
	}
	return columnType(dialectName, sqlType)
}

func joinTableCreate(def JoinTableDef, dialectName string) *query.CreateTable {
	return &query.CreateTable{
		Name: def.Table,
		Columns: []query.ColumnDef{
			{
				Name:    def.OwnerColumn,
				Type:    joinColumnType(dialectName, def.OwnerColumnType),
				NotNull: true,
				References: &query.Reference{
					Table:    def.OwnerTable,
					Column:   def.OwnerPrimaryKey,
					OnDelete: "CASCADE",
				},
			},
			{
				Name:    def.TargetColumn,
				Type:    joinColumnType(dialectName, def.TargetColumnType),
				NotNull: true,
				References: &query.Reference{
					Table:    def.TargetTable,
					Column:   def.TargetPrimaryKey,
					OnDelete: "CASCADE",
				},
			},
		},
		Uniques: [][]string{{def.OwnerColumn, def.TargetColumn}},
	}
}

func execJoinTable(ctx context.Context, tx db.Tx, isSQLite bool, def JoinTableDef) (string, error) {
	statement := joinTableCreate(def, tx.Dialect().Name())
	sql, _, err := query.Compile(tx.Dialect(), statement)
	if err != nil {
		return "", err
	}
	if err := execStatement(ctx, tx, statement); err != nil {
		return "", err
	}
	index := IndexDef{
		Name:   def.Table + "_" + def.TargetColumn + "_idx",
		Fields: []string{def.TargetColumn},
	}
	if err := applyCreateIndex(ctx, tx, isSQLite, def.Table, index); err != nil {
		return "", err
	}
	return sql, nil
}

// createModelTable issues the CREATE TABLE (and indexes) of op.
func createModelTable(ctx context.Context, tx db.Tx, op CreateModel) error {
	dialectName := tx.Dialect().Name()
	isSQLite := strings.EqualFold(dialectName, "sqlite")
	// Checked before the table exists: MySQL DDL cannot be rolled back.
	for _, index := range op.Indexes {
		if err := checkExpressionSupport(ctx, tx, index); err != nil {
			return err
		}
	}
	columns := make([]query.ColumnDef, 0, len(op.Fields))
	for _, field := range op.Fields {
		def := query.ColumnDef{
			Name:          field.Column,
			Type:          fieldColumnType(dialectName, field),
			NotNull:       !field.Null && !field.PrimaryKey,
			PrimaryKey:    field.PrimaryKey,
			AutoIncrement: field.Auto,
			Unique:        field.Unique,
			Default:       defaultExpr(dialectName, field),
			Generated:     field.Generated,
		}
		if field.TargetTable != "" && field.TargetColumn != "" && len(field.TargetColumns) == 0 {
			def.References = &query.Reference{
				Table:    field.TargetTable,
				Column:   field.TargetColumn,
				OnDelete: query.NormalizeOnDelete(field.OnDelete),
			}
		}
		columns = append(columns, def)
	}
	if err := execStatement(ctx, tx, &query.CreateTable{
		Name:       op.Table,
		Columns:    columns,
		PrimaryKey: append([]string(nil), op.PrimaryKey...),
		Uniques:    uniqueColumns(op.Fields, op.UniqueTogether),
	}); err != nil {
		return err
	}
	for _, index := range op.Indexes {
		if err := applyCreateIndex(ctx, tx, isSQLite, op.Table, index); err != nil {
			return err
		}
	}
	if isSQLite {
		if err := createSQLiteUniqueIndexes(ctx, tx, op.Table, op.Fields, op.UniqueTogether); err != nil {
			return err
		}
	}
	return nil
}

func applyOperation(ctx context.Context, tx db.Tx, operation Operation, state *State) error {
	dialectName := tx.Dialect().Name()
	isSQLite := strings.EqualFold(dialectName, "sqlite")
	isMySQL := strings.EqualFold(dialectName, "mysql")
	alterer, _ := tx.(sqliteAlterer)

	switch op := operation.(type) {
	case CreateModel:
		if op.Unmanaged || isPrerequisiteTable(op.Table) {
			return nil
		}
		return createModelTable(ctx, tx, op)

	case CreateJoinTable:
		if isPrerequisiteTable(op.JoinTable.Table) {
			return nil
		}
		sql, err := execJoinTable(ctx, tx, isSQLite, op.JoinTable)
		_ = sql
		return err

	case DeleteJoinTable:
		if isPrerequisiteTable(op.Table) {
			return nil
		}
		return execStatement(ctx, tx, &query.DropTable{Name: op.Table})

	case AlterJoinTable:
		if isPrerequisiteTable(op.From) {
			return nil
		}
		renames, err := joinTableRenames(state, op)
		if err != nil {
			return err
		}
		if op.From != op.JoinTable.Table {
			if alterer != nil {
				err = alterer.RenameTable(ctx, op.From, op.JoinTable.Table)
			} else {
				err = execSQL(ctx, tx, fmt.Sprintf("ALTER TABLE %s RENAME TO %s",
					tx.Dialect().QuoteIdent(op.From), tx.Dialect().QuoteIdent(op.JoinTable.Table)))
			}
			if err != nil {
				return err
			}
		}
		for _, rename := range renames {
			if alterer != nil {
				err = alterer.RenameColumn(ctx, rename.Table, rename.From, rename.To)
			} else {
				err = execStatement(ctx, tx, &rename)
			}
			if err != nil {
				return err
			}
		}
		return nil

	case AlterUniqueTogether:
		model, err := modelByName(state, op.Model)
		if err != nil {
			return err
		}
		if isSQLite {
			return alterSQLiteUniqueTogether(ctx, tx, model, op.UniqueTogether)
		}
		if isMySQL {
			return alterMySQLUniqueTogether(ctx, tx, model, op.UniqueTogether)
		}
		return alterPostgresUniqueTogether(ctx, tx, model, op.UniqueTogether)

	case AddIndex:
		model, err := modelByName(state, op.Model)
		if err != nil {
			return err
		}
		return applyCreateIndex(ctx, tx, isSQLite, model.Table, op.Index)

	case RemoveIndex:
		model, err := modelByName(state, op.Model)
		if err != nil {
			return err
		}
		found := false
		for _, index := range model.Indexes {
			if index.Name == op.Name {
				found = true
				break
			}
		}
		if !found {
			return nil
		}
		return applyDropIndex(ctx, tx, isSQLite, model.Table, op.Name)

	case RenameIndex:
		if alterer != nil {
			return alterer.RenameIndex(ctx, op.OldName, op.NewName)
		}
		if isMySQL {
			model, err := modelByName(state, op.Model)
			if err != nil {
				return err
			}
			return execSQL(ctx, tx, fmt.Sprintf("ALTER TABLE %s RENAME INDEX %s TO %s",
				tx.Dialect().QuoteIdent(model.Table), tx.Dialect().QuoteIdent(op.OldName),
				tx.Dialect().QuoteIdent(op.NewName)))
		}
		return execSQL(ctx, tx, fmt.Sprintf("ALTER INDEX %s RENAME TO %s",
			tx.Dialect().QuoteIdent(op.OldName), tx.Dialect().QuoteIdent(op.NewName)))

	case AlterModelTable:
		model, err := modelByName(state, op.Model)
		if err != nil {
			return err
		}
		if alterer != nil {
			return alterer.RenameTable(ctx, model.Table, op.Table)
		}
		if isMySQL {
			return execSQL(ctx, tx, fmt.Sprintf("RENAME TABLE %s TO %s",
				tx.Dialect().QuoteIdent(model.Table), tx.Dialect().QuoteIdent(op.Table)))
		}
		return execSQL(ctx, tx, fmt.Sprintf("ALTER TABLE %s RENAME TO %s",
			tx.Dialect().QuoteIdent(model.Table), tx.Dialect().QuoteIdent(op.Table)))

	case AlterOrderWithRespectTo:
		model, err := modelByName(state, op.Model)
		if err != nil {
			return err
		}
		parent, err := fieldByName(model, op.OrderWithRespectTo)
		if err != nil {
			return err
		}
		if parent.Type != "ForeignKey" && parent.Type != "OneToOne" {
			return fmt.Errorf("migrations: order_with_respect_to field %s.%s is not a relation", op.Model, op.OrderWithRespectTo)
		}
		for _, field := range model.Fields {
			if field.Column == "_order" {
				return nil
			}
		}
		if alterer != nil {
			if err := alterer.AddColumn(ctx, model.Table, "_order", "INTEGER", nil); err != nil {
				return err
			}
			indexer, ok := tx.(sqliteIndexer)
			if !ok {
				return fmt.Errorf("migrations: SQLite index support is unavailable")
			}
			return indexer.CreateIndex(ctx, model.Table,
				orderWithRespectToIndex(model.Table, parent.Column),
				[]string{parent.Column, "_order"}, true)
		}
		quote := tx.Dialect().QuoteIdent
		if err := execSQL(ctx, tx, fmt.Sprintf("ALTER TABLE %s ADD COLUMN %s integer",
			quote(model.Table), quote("_order"))); err != nil {
			return err
		}
		return execSQL(ctx, tx, fmt.Sprintf("ALTER TABLE %s ADD CONSTRAINT %s UNIQUE (%s, %s)",
			quote(model.Table), quote(orderWithRespectToIndex(model.Table, parent.Column)),
			quote(parent.Column), quote("_order")))

	case AlterModelOptions:
		return nil

	case SeparateDatabaseAndState:
		for _, databaseOperation := range op.DatabaseOperations {
			if err := applyOperation(ctx, tx, databaseOperation, state); err != nil {
				return err
			}
		}
		return nil

	case AddConstraint:
		model, err := modelByName(state, op.Model)
		if err != nil {
			return err
		}
		switch constraint := op.Constraint.(type) {
		case UniqueConstraint:
			if constraint.Condition != "" || len(constraint.Expressions) > 0 {
				return applyCreateIndex(ctx, tx, isSQLite, model.Table, IndexDef{
					Name: constraint.Name, Fields: constraint.Fields, Unique: true, Condition: constraint.Condition,
					Expressions: constraint.Expressions,
				})
			}
			if alterer != nil {
				indexer, ok := tx.(sqliteIndexer)
				if !ok {
					return fmt.Errorf("migrations: SQLite index support is unavailable")
				}
				return indexer.CreateIndex(ctx, model.Table, constraint.Name, constraint.Fields, true)
			}
			return execSQL(ctx, tx, fmt.Sprintf("ALTER TABLE %s ADD CONSTRAINT %s UNIQUE (%s)",
				tx.Dialect().QuoteIdent(model.Table), tx.Dialect().QuoteIdent(constraint.Name),
				quotedList(tx, constraint.Fields)))
		case CheckConstraint:
			if alterer != nil {
				return alterer.AddCheckConstraint(ctx, model.Table, constraint.Name, constraint.Check)
			}
			return execSQL(ctx, tx, fmt.Sprintf("ALTER TABLE %s ADD CONSTRAINT %s CHECK (%s)",
				tx.Dialect().QuoteIdent(model.Table), tx.Dialect().QuoteIdent(constraint.Name), constraint.Check))
		case ForeignKeyConstraint:
			if alterer != nil {
				return alterer.AddForeignKey(ctx, model.Table, constraint.Name, constraint.Fields,
					constraint.ToTable, constraint.ToColumns, query.NormalizeOnDelete(constraint.OnDelete))
			}
			return execSQL(ctx, tx, addForeignKeySQL(tx.Dialect(), model.Table, constraint))
		default:
			return fmt.Errorf("migrations: unsupported constraint %T", op.Constraint)
		}

	case RemoveConstraint:
		model, err := modelByName(state, op.Model)
		if err != nil {
			return err
		}
		if slices.ContainsFunc(model.Constraints, func(c ConstraintDef) bool {
			return c.Name == op.Name && (c.Condition != "" || len(c.Expressions) > 0)
		}) {
			return applyDropIndex(ctx, tx, isSQLite, model.Table, op.Name)
		}
		if alterer != nil {
			return alterer.RemoveConstraint(ctx, model.Table, op.Name)
		}
		if isMySQL {
			if slices.ContainsFunc(model.Constraints, func(c ConstraintDef) bool {
				return c.Name == op.Name && c.Type == "foreignkey"
			}) {
				return execSQL(ctx, tx, fmt.Sprintf("ALTER TABLE %s DROP FOREIGN KEY %s",
					tx.Dialect().QuoteIdent(model.Table), tx.Dialect().QuoteIdent(op.Name)))
			}
			kind := "check"
			for _, constraint := range model.Constraints {
				if constraint.Name == op.Name && constraint.Type == "unique" {
					kind = "unique"
					break
				}
			}
			if kind == "unique" {
				return execSQL(ctx, tx, fmt.Sprintf("ALTER TABLE %s DROP INDEX %s",
					tx.Dialect().QuoteIdent(model.Table), tx.Dialect().QuoteIdent(op.Name)))
			}
			return execSQL(ctx, tx, fmt.Sprintf("ALTER TABLE %s DROP CHECK %s",
				tx.Dialect().QuoteIdent(model.Table), tx.Dialect().QuoteIdent(op.Name)))
		}
		return execSQL(ctx, tx, fmt.Sprintf("ALTER TABLE %s DROP CONSTRAINT IF EXISTS %s",
			tx.Dialect().QuoteIdent(model.Table), tx.Dialect().QuoteIdent(op.Name)))

	case AlterPrimaryKey:
		model, err := modelByName(state, op.Model)
		if err != nil {
			return err
		}
		if len(op.PrimaryKey) == 0 {
			return fmt.Errorf("migrations: AlterPrimaryKey %s has no columns", op.Model)
		}
		if alterer != nil {
			return alterer.AlterPrimaryKey(ctx, model.Table, op.PrimaryKey)
		}
		quote := tx.Dialect().QuoteIdent
		if isMySQL {
			return execSQL(ctx, tx, fmt.Sprintf("ALTER TABLE %s DROP PRIMARY KEY, ADD PRIMARY KEY (%s)",
				quote(model.Table), quotedList(tx, op.PrimaryKey)))
		}
		if err := execSQL(ctx, tx, fmt.Sprintf("ALTER TABLE %s DROP CONSTRAINT IF EXISTS %s",
			quote(model.Table), quote(model.Table+"_pkey"))); err != nil {
			return err
		}
		return execSQL(ctx, tx, fmt.Sprintf("ALTER TABLE %s ADD PRIMARY KEY (%s)",
			quote(model.Table), quotedList(tx, op.PrimaryKey)))

	case CreateIndex:
		return applyCreateIndex(ctx, tx, isSQLite, op.Table, IndexDef{
			Name: op.Name, Fields: op.Fields, Unique: op.Unique, Using: op.Using, OpClasses: op.OpClasses,
			Concurrently: op.Concurrently, Condition: op.Condition, Descending: op.Descending, Expressions: op.Expressions,
		})

	case DeleteIndex:
		model, err := modelByTable(state, op.Table)
		if err == nil {
			found := false
			for _, index := range model.Indexes {
				if index.Name == op.Name {
					found = true
					break
				}
			}
			if !found {
				return nil
			}
		}
		return applyDropIndex(ctx, tx, isSQLite, op.Table, op.Name)

	case DeleteModel:
		model, err := modelByName(state, op.Name)
		if err != nil {
			return err
		}
		if model.Unmanaged || isPrerequisiteTable(model.Table) {
			return nil
		}
		return execStatement(ctx, tx, &query.DropTable{Name: model.Table})

	case AddField:
		model, err := modelByName(state, op.Model)
		if err != nil {
			return err
		}
		if alterer != nil {
			columnType := fieldColumnType(dialectName, op.Field)
			if op.Field.Generated != "" {
				columnType += " GENERATED ALWAYS AS (" + op.Field.Generated + ") STORED"
			}
			if err := alterer.AddColumn(ctx, model.Table, op.Field.Column,
				columnType, fieldDefault(op.Field)); err != nil {
				return err
			}
			if !op.Field.Null && !op.Field.PrimaryKey {
				if err := alterer.AlterColumnOptions(ctx, model.Table, op.Field.Column,
					fieldColumnType(dialectName, op.Field), true,
					defaultSQLForField(dialectName, op.Field)); err != nil {
					return err
				}
			}
			if op.Field.TargetTable != "" && op.Field.TargetColumn != "" && len(op.Field.TargetColumns) == 0 {
				if err := alterer.AlterColumnReference(ctx, model.Table, op.Field.Column,
					op.Field.TargetTable, op.Field.TargetColumn, query.NormalizeOnDelete(op.Field.OnDelete)); err != nil {
					return err
				}
			}
			if op.Field.Unique && !op.Field.PrimaryKey {
				if indexer, ok := tx.(sqliteIndexer); ok {
					return indexer.CreateIndex(ctx, model.Table,
						uniqueIndexName(model.Table, []string{op.Field.Column}),
						[]string{op.Field.Column}, true)
				}
			}
			return nil
		}
		def := query.ColumnDef{
			Name:      op.Field.Column,
			Type:      fieldColumnType(dialectName, op.Field),
			NotNull:   !op.Field.Null && !op.Field.PrimaryKey,
			Unique:    op.Field.Unique,
			Default:   defaultExpr(dialectName, op.Field),
			Generated: op.Field.Generated,
		}
		if op.Field.TargetTable != "" && op.Field.TargetColumn != "" && len(op.Field.TargetColumns) == 0 {
			def.References = &query.Reference{
				Table:    op.Field.TargetTable,
				Column:   op.Field.TargetColumn,
				OnDelete: query.NormalizeOnDelete(op.Field.OnDelete),
			}
		}
		return execStatement(ctx, tx, &query.AddColumn{Table: model.Table, Column: def})

	case RemoveField:
		model, err := modelByName(state, op.Model)
		if err != nil {
			return err
		}
		field, err := fieldByName(model, op.Field)
		if err != nil {
			return err
		}
		if alterer != nil {
			return alterer.DropColumn(ctx, model.Table, field.Column)
		}
		// MySQL refuses to drop a column that still has its foreign key.
		if isMySQL && field.TargetTable != "" {
			if err := dropMySQLForeignKeys(ctx, tx, model.Table, field.Column); err != nil {
				return err
			}
		}
		return execStatement(ctx, tx, &query.DropColumn{Table: model.Table, Name: field.Column})

	case AlterField:
		model, err := modelByName(state, op.Model)
		if err != nil {
			return err
		}
		old, err := fieldByName(model, op.Field.Name)
		if err != nil {
			return err
		}
		if isMySQL {
			return alterMySQLField(ctx, tx, model.Table, old, op.Field)
		}
		if alterer != nil {
			if old.Column != op.Field.Column {
				if err := alterer.RenameColumn(ctx, model.Table, old.Column, op.Field.Column); err != nil {
					return err
				}
			}
			if err := alterer.AlterColumnOptions(ctx, model.Table, op.Field.Column,
				fieldColumnType(dialectName, op.Field), !op.Field.Null && !op.Field.PrimaryKey,
				defaultSQLForField(dialectName, op.Field)); err != nil {
				return err
			}
			if referenceChanged(old, op.Field) && op.Field.TargetTable != "" && op.Field.TargetColumn != "" && len(op.Field.TargetColumns) == 0 {
				if err := alterer.AlterColumnReference(ctx, model.Table, op.Field.Column,
					op.Field.TargetTable, op.Field.TargetColumn, query.NormalizeOnDelete(op.Field.OnDelete)); err != nil {
					return err
				}
			} else if referenceChanged(old, op.Field) && old.TargetTable != "" && old.TargetColumn != "" && len(old.TargetColumns) == 0 {
				if err := alterer.AlterColumnReference(ctx, model.Table, op.Field.Column, "", "", ""); err != nil {
					return err
				}
			}
			if old.Unique != op.Field.Unique || old.Column != op.Field.Column {
				if err := alterSQLiteUniqueField(ctx, tx, model.Table, old, op.Field); err != nil {
					return err
				}
			}
			return nil
		}
		return alterPostgresField(ctx, tx, model.Table, old, op.Field)

	case RenameModel:
		model, err := modelByName(state, op.From)
		if err != nil {
			return err
		}
		newTable := op.NewTable
		if newTable == "" {
			newTable = model.Table
		}
		if alterer != nil {
			return alterer.RenameTable(ctx, model.Table, newTable)
		}
		return execSQL(ctx, tx, fmt.Sprintf("ALTER TABLE %s RENAME TO %s",
			tx.Dialect().QuoteIdent(model.Table), tx.Dialect().QuoteIdent(newTable)))

	case RenameField:
		model, err := modelByName(state, op.Model)
		if err != nil {
			return err
		}
		field, err := fieldByName(model, op.From)
		if err != nil {
			return err
		}
		newColumn := op.NewColumn
		if newColumn == "" {
			newColumn = op.To
		}
		if alterer != nil {
			return alterer.RenameColumn(ctx, model.Table, field.Column, newColumn)
		}
		if isMySQL && field.Column != newColumn {
			return renameMySQLColumn(ctx, tx, model, field.Column, newColumn)
		}
		return execSQL(ctx, tx, fmt.Sprintf("ALTER TABLE %s RENAME COLUMN %s TO %s",
			tx.Dialect().QuoteIdent(model.Table),
			tx.Dialect().QuoteIdent(field.Column),
			tx.Dialect().QuoteIdent(newColumn)))

	case RunPython:
		if op.Forward == nil {
			return fmt.Errorf("migrations: RunPython has no Forward function")
		}
		return op.Forward(orm.WithTx(ctx, tx))

	case RunSQL:
		return execSQL(ctx, tx, op.SQL)
	}
	return fmt.Errorf("migrations: cannot execute %T", operation)
}

func execStatement(ctx context.Context, tx db.Tx, statement query.Statement) error {
	sql, args, err := query.Compile(tx.Dialect(), statement)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, sql, args...)
	return err
}

func execSQL(ctx context.Context, tx db.Tx, statement string) error {
	_, err := tx.Exec(ctx, statement)
	return err
}

func dropMySQLForeignKeys(ctx context.Context, tx db.Tx, table, column string) error {
	rows, err := tx.Query(ctx, "SELECT CONSTRAINT_NAME FROM information_schema.KEY_COLUMN_USAGE "+
		"WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = ? AND COLUMN_NAME = ? AND REFERENCED_TABLE_NAME IS NOT NULL",
		table, column)
	if err != nil {
		return err
	}
	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return errors.Join(err, rows.Close())
		}
		names = append(names, name)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return err
	}
	quote := tx.Dialect().QuoteIdent
	for _, name := range names {
		if err := execSQL(ctx, tx, fmt.Sprintf("ALTER TABLE %s DROP FOREIGN KEY %s", quote(table), quote(name))); err != nil {
			return err
		}
	}
	return nil
}

func alterMySQLField(ctx context.Context, tx db.Tx, table string, old, current FieldDef) error {
	quote := tx.Dialect().QuoteIdent
	dialectName := tx.Dialect().Name()
	if referenceChanged(old, current) && old.TargetTable != "" && old.TargetColumn != "" && len(old.TargetColumns) == 0 {
		if err := execSQL(ctx, tx, fmt.Sprintf("ALTER TABLE %s DROP FOREIGN KEY %s",
			quote(table), quote(foreignKeyConstraintName(table, old.Column)))); err != nil {
			return err
		}
	}
	if old.Unique && (!current.Unique || old.Column != current.Column) {
		if err := execSQL(ctx, tx, fmt.Sprintf("ALTER TABLE %s DROP INDEX %s",
			quote(table), quote(old.Column))); err != nil {
			return err
		}
	}
	if old.Column != current.Column {
		if err := execSQL(ctx, tx, fmt.Sprintf("ALTER TABLE %s RENAME COLUMN %s TO %s",
			quote(table), quote(old.Column), quote(current.Column))); err != nil {
			return err
		}
	}
	definition := fmt.Sprintf("%s %s", quote(current.Column), fieldColumnType(dialectName, current))
	if current.Null {
		definition += " NULL"
	} else {
		definition += " NOT NULL"
	}
	if value := fieldDefault(current); value != nil {
		definition += " DEFAULT " + sqlLiteralFor(dialectName, value)
	}
	if err := execSQL(ctx, tx, fmt.Sprintf("ALTER TABLE %s MODIFY COLUMN %s",
		quote(table), definition)); err != nil {
		return err
	}
	if referenceChanged(old, current) && current.TargetTable != "" && current.TargetColumn != "" && len(current.TargetColumns) == 0 {
		if err := addPostgresForeignKey(ctx, tx, table, current); err != nil {
			return err
		}
	}
	if current.Unique && (!old.Unique || old.Column != current.Column) {
		if err := execSQL(ctx, tx, fmt.Sprintf("ALTER TABLE %s ADD UNIQUE KEY %s (%s)",
			quote(table), quote(uniqueIndexName(table, []string{current.Column})),
			quote(current.Column))); err != nil {
			return err
		}
	}
	return nil
}

func alterMySQLUniqueTogether(ctx context.Context, tx db.Tx, model *ModelState, current [][]string) error {
	oldGroups := groupSet(uniqueColumns(model.Fields, model.UniqueTogether))
	newGroups := groupSet(uniqueColumns(model.Fields, current))
	quote := tx.Dialect().QuoteIdent
	for key, columns := range oldGroups {
		if _, kept := newGroups[key]; kept {
			continue
		}
		if err := execSQL(ctx, tx, fmt.Sprintf("ALTER TABLE %s DROP INDEX %s",
			quote(model.Table), quote(uniqueConstraintName(model.Table, columns)))); err != nil {
			return err
		}
	}
	for key, columns := range newGroups {
		if _, exists := oldGroups[key]; exists {
			continue
		}
		if err := execSQL(ctx, tx, fmt.Sprintf("ALTER TABLE %s ADD UNIQUE KEY %s (%s)",
			quote(model.Table), quote(uniqueConstraintName(model.Table, columns)),
			quotedList(tx, columns))); err != nil {
			return err
		}
	}
	return nil
}

func alterPostgresField(ctx context.Context, tx db.Tx, table string, old, current FieldDef) error {
	quote := tx.Dialect().QuoteIdent
	oldFK := foreignKeyConstraintName(table, old.Column)
	oldUnique := uniqueConstraintName(table, []string{old.Column})
	if referenceChanged(old, current) && old.TargetTable != "" && old.TargetColumn != "" && len(old.TargetColumns) == 0 {
		if err := execSQL(ctx, tx, fmt.Sprintf("ALTER TABLE %s DROP CONSTRAINT IF EXISTS %s",
			quote(table), quote(oldFK))); err != nil {
			return err
		}
	}
	if old.Column != current.Column {
		if err := execSQL(ctx, tx, fmt.Sprintf("ALTER TABLE %s RENAME COLUMN %s TO %s",
			quote(table), quote(old.Column), quote(current.Column))); err != nil {
			return err
		}
	}
	if oldType, currentType := fieldSQLType(old), fieldSQLType(current); oldType != currentType && currentType != "" {
		if err := execSQL(ctx, tx, fmt.Sprintf("ALTER TABLE %s ALTER COLUMN %s TYPE %s",
			quote(table), quote(current.Column), columnType(tx.Dialect().Name(), currentType))); err != nil {
			return err
		}
	}
	if old.Null != current.Null {
		action := "SET NOT NULL"
		if current.Null {
			action = "DROP NOT NULL"
		}
		if err := execSQL(ctx, tx, fmt.Sprintf("ALTER TABLE %s ALTER COLUMN %s %s",
			quote(table), quote(current.Column), action)); err != nil {
			return err
		}
	}
	if old.Unique && (!current.Unique || old.Column != current.Column) {
		if err := execSQL(ctx, tx, fmt.Sprintf("ALTER TABLE %s DROP CONSTRAINT IF EXISTS %s",
			quote(table), quote(oldUnique))); err != nil {
			return err
		}
	}
	if current.HasDefault || old.HasDefault {
		action := "DROP DEFAULT"
		if current.HasDefault {
			action = "SET DEFAULT " + sqlLiteralFor(tx.Dialect().Name(), current.Default)
		}
		if err := execSQL(ctx, tx, fmt.Sprintf("ALTER TABLE %s ALTER COLUMN %s %s",
			quote(table), quote(current.Column), action)); err != nil {
			return err
		}
	}
	if referenceChanged(old, current) && current.TargetTable != "" && current.TargetColumn != "" && len(current.TargetColumns) == 0 {
		if err := addPostgresForeignKey(ctx, tx, table, current); err != nil {
			return err
		}
	}
	if current.Unique && (!old.Unique || old.Column != current.Column) {
		if err := execSQL(ctx, tx, fmt.Sprintf("ALTER TABLE %s ADD CONSTRAINT %s UNIQUE (%s)",
			quote(table), quote(uniqueConstraintName(table, []string{current.Column})),
			quote(current.Column))); err != nil {
			return err
		}
	}
	return nil
}

func referenceChanged(old, current FieldDef) bool {
	return !strings.EqualFold(old.TargetTable, current.TargetTable) ||
		!strings.EqualFold(old.TargetColumn, current.TargetColumn) ||
		strings.Join(old.TargetColumns, "\x00") != strings.Join(current.TargetColumns, "\x00") ||
		!strings.EqualFold(old.OnDelete, current.OnDelete)
}

func addPostgresForeignKey(ctx context.Context, tx db.Tx, table string, field FieldDef) error {
	quote := tx.Dialect().QuoteIdent
	statement := fmt.Sprintf("ALTER TABLE %s ADD CONSTRAINT %s FOREIGN KEY (%s) REFERENCES %s (%s)",
		quote(table), quote(foreignKeyConstraintName(table, field.Column)),
		quote(field.Column), quote(field.TargetTable), quote(field.TargetColumn))
	action := query.NormalizeOnDelete(field.OnDelete)
	if action != "" && !strings.EqualFold(action, "NO ACTION") {
		statement += " ON DELETE " + action
	}
	return execSQL(ctx, tx, statement)
}

func foreignKeyConstraintName(table, column string) string {
	return postgresIdentifier(table + "_" + column + "_fkey")
}

func uniqueConstraintName(table string, columns []string) string {
	return postgresIdentifier(table + "_" + strings.Join(columns, "_") + "_key")
}

func uniqueIndexName(table string, columns []string) string {
	return table + "_" + strings.Join(columns, "_") + "_uniq"
}

func postgresIdentifier(name string) string {
	if len(name) <= 63 {
		return name
	}
	return name[:63]
}

func groupKey(columns []string) string {
	return strings.Join(columns, "\x00")
}

func groupSet(groups [][]string) map[string][]string {
	out := make(map[string][]string, len(groups))
	for _, group := range groups {
		out[groupKey(group)] = group
	}
	return out
}

func alterPostgresUniqueTogether(ctx context.Context, tx db.Tx, model *ModelState, current [][]string) error {
	oldGroups := groupSet(uniqueColumns(model.Fields, model.UniqueTogether))
	newGroups := groupSet(uniqueColumns(model.Fields, current))
	quote := tx.Dialect().QuoteIdent
	for key, columns := range oldGroups {
		if _, kept := newGroups[key]; kept {
			continue
		}
		if err := execSQL(ctx, tx, fmt.Sprintf("ALTER TABLE %s DROP CONSTRAINT IF EXISTS %s",
			quote(model.Table), quote(uniqueConstraintName(model.Table, columns)))); err != nil {
			return err
		}
	}
	for key, columns := range newGroups {
		if _, exists := oldGroups[key]; exists {
			continue
		}
		if err := execSQL(ctx, tx, fmt.Sprintf("ALTER TABLE %s ADD CONSTRAINT %s UNIQUE (%s)",
			quote(model.Table), quote(uniqueConstraintName(model.Table, columns)),
			quotedList(tx, columns))); err != nil {
			return err
		}
	}
	return nil
}

func alterSQLiteUniqueTogether(ctx context.Context, tx db.Tx, model *ModelState, current [][]string) error {
	indexer, ok := tx.(sqliteIndexer)
	if !ok {
		return nil
	}
	oldGroups := groupSet(uniqueColumns(model.Fields, model.UniqueTogether))
	newGroups := groupSet(uniqueColumns(model.Fields, current))
	for key, columns := range oldGroups {
		if _, kept := newGroups[key]; kept {
			continue
		}
		if err := dropSQLiteIndex(ctx, tx, uniqueIndexName(model.Table, columns)); err != nil {
			return err
		}
	}
	for key, columns := range newGroups {
		if _, exists := oldGroups[key]; exists {
			continue
		}
		if err := indexer.CreateIndex(ctx, model.Table, uniqueIndexName(model.Table, columns), columns, true); err != nil {
			return err
		}
	}
	return nil
}

func createSQLiteUniqueIndexes(ctx context.Context, tx db.Tx, table string, fields []FieldDef, groups [][]string) error {
	indexer, ok := tx.(sqliteIndexer)
	if !ok {
		return nil
	}
	seen := make(map[string]bool)
	for _, columns := range uniqueColumns(fields, groups) {
		name := uniqueIndexName(table, columns)
		if seen[name] {
			continue
		}
		seen[name] = true
		if err := indexer.CreateIndex(ctx, table, name, columns, true); err != nil {
			return err
		}
	}
	for _, field := range fields {
		if !field.Unique || field.PrimaryKey {
			continue
		}
		name := uniqueIndexName(table, []string{field.Column})
		if seen[name] {
			continue
		}
		seen[name] = true
		if err := indexer.CreateIndex(ctx, table, name, []string{field.Column}, true); err != nil {
			return err
		}
	}
	return nil
}

func alterSQLiteUniqueField(ctx context.Context, tx db.Tx, table string, old, current FieldDef) error {
	indexer, ok := tx.(sqliteIndexer)
	if !ok {
		return nil
	}
	if old.Unique {
		if err := dropSQLiteIndex(ctx, tx, uniqueIndexName(table, []string{old.Column})); err != nil {
			return err
		}
	}
	if current.Unique {
		if err := indexer.CreateIndex(ctx, table, uniqueIndexName(table, []string{current.Column}), []string{current.Column}, true); err != nil {
			return err
		}
	}
	return nil
}

type sqliteIndexDropper interface {
	DropIndexIfExists(ctx context.Context, name string) error
}

func dropSQLiteIndex(ctx context.Context, tx db.Tx, name string) error {
	if dropper, ok := tx.(sqliteIndexDropper); ok {
		return dropper.DropIndexIfExists(ctx, name)
	}
	if dropper, ok := tx.(sqliteIndexer); ok {
		return dropper.DropIndex(ctx, name)
	}
	return nil
}

func addForeignKeySQL(dialect db.Dialect, table string, constraint ForeignKeyConstraint) string {
	quoted := func(columns []string) string {
		out := make([]string, len(columns))
		for i, column := range columns {
			out[i] = dialect.QuoteIdent(column)
		}
		return strings.Join(out, ", ")
	}
	statement := fmt.Sprintf("ALTER TABLE %s ADD CONSTRAINT %s FOREIGN KEY (%s) REFERENCES %s (%s)",
		dialect.QuoteIdent(table), dialect.QuoteIdent(constraint.Name), quoted(constraint.Fields),
		dialect.QuoteIdent(constraint.ToTable), quoted(constraint.ToColumns))
	if action := query.NormalizeOnDelete(constraint.OnDelete); action != "" {
		statement += " ON DELETE " + action
	}
	return statement
}

func quotedList(tx db.Tx, columns []string) string {
	quoted := make([]string, len(columns))
	for i, column := range columns {
		quoted[i] = tx.Dialect().QuoteIdent(column)
	}
	return strings.Join(quoted, ", ")
}

func fieldByName(model *ModelState, name string) (FieldDef, error) {
	for _, field := range model.Fields {
		if field.Name == name {
			return field, nil
		}
	}
	return FieldDef{}, fmt.Errorf("migrations: field %s.%s does not exist", model.Name, name)
}

func fieldIsRelation(field FieldDef) bool {
	return field.TargetTable != "" || len(field.TargetColumns) > 0 ||
		field.Type == "ForeignKey" || field.Type == "OneToOne"
}

func fieldSQLType(field FieldDef) string {
	if fieldIsRelation(field) {
		return query.NormalizeRelationType(field.SQLType)
	}
	return field.SQLType
}

func fieldColumnType(dialectName string, field FieldDef) string {
	return columnType(dialectName, fieldSQLType(field))
}

func columnType(dialectName, sqlType string) string {
	lower := strings.ToLower(sqlType)
	if strings.EqualFold(dialectName, "sqlite") {
		lower := strings.ToLower(sqlType)
		if strings.Contains(lower, "[]") || strings.Contains(lower, "hstore") ||
			strings.Contains(lower, "range") || strings.Contains(lower, "geometry") || strings.Contains(lower, "raster") {
			return "TEXT"
		}
	} else if strings.EqualFold(dialectName, "mysql") {
		switch {
		case strings.Contains(lower, "geometry(point"):
			return "POINT"
		case strings.Contains(lower, "geometry"):
			return "GEOMETRY"
		case strings.Contains(lower, "raster"):
			return "LONGTEXT"
		case strings.Contains(lower, "[]"), strings.Contains(lower, "hstore"):
			return "JSON"
		case strings.Contains(lower, "range"):
			return "VARCHAR(255)"
		case strings.Contains(lower, "bigserial"):
			return "BIGINT"
		case strings.Contains(lower, "serial"):
			return "INT"
		case strings.Contains(lower, "timestamptz"), strings.Contains(lower, "timestamp"):
			return "DATETIME(6)"
		case strings.Contains(lower, "bytea"), strings.Contains(lower, "blob"):
			return "BLOB"
		case strings.Contains(lower, "jsonb"), strings.Contains(lower, "json"):
			return "JSON"
		case strings.Contains(lower, "boolean"), lower == "bool":
			return "TINYINT(1)"
		case strings.Contains(lower, "double precision"):
			return "DOUBLE"
		case strings.Contains(lower, "uuid"):
			return "CHAR(36)"
		default:
			return sqlType
		}
	}
	if !strings.EqualFold(dialectName, "sqlite") {
		return sqlType
	}
	switch {
	case strings.Contains(lower, "serial"):
		return "INTEGER"
	case strings.Contains(lower, "int"):
		return "INTEGER"
	case strings.Contains(lower, "bool"):
		return "INTEGER"
	case strings.Contains(lower, "real"), strings.Contains(lower, "double"),
		strings.Contains(lower, "numeric"), strings.Contains(lower, "float"):
		return "REAL"
	case strings.Contains(lower, "bytea"), strings.Contains(lower, "blob"):
		return "BLOB"
	default:
		return "TEXT"
	}
}

func fieldDefault(field FieldDef) any {
	if field.HasDefault && !field.AutoNow && !field.AutoNowAdd {
		return field.Default
	}
	return nil
}

func defaultSQLForField(dialectName string, field FieldDef) string {
	value := fieldDefault(field)
	if value == nil {
		return ""
	}
	return sqlLiteralFor(dialectName, value)
}

func defaultExpr(dialectName string, field FieldDef) query.Expr {
	value := fieldDefault(field)
	if value == nil {
		return nil
	}
	return query.Raw{SQL: sqlLiteralFor(dialectName, value)}
}

func sqlLiteral(value any) string { return sqlLiteralFor("", value) }

func sqlLiteralFor(dialectName string, value any) string {
	if value == nil {
		return "NULL"
	}
	switch typed := value.(type) {
	case time.Time:
		return "'" + typed.UTC().Format(time.RFC3339Nano) + "'"
	case []byte:
		if typed == nil {
			return "NULL"
		}
		if strings.EqualFold(dialectName, "postgres") {
			return "'\\x" + hex.EncodeToString(typed) + "'::bytea"
		}
		return "X'" + hex.EncodeToString(typed) + "'"
	}
	rv := reflect.ValueOf(value)
	switch rv.Kind() {
	case reflect.String:
		return "'" + strings.ReplaceAll(rv.String(), "'", "''") + "'"
	case reflect.Bool:
		if rv.Bool() {
			return "TRUE"
		}
		return "FALSE"
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return strconv.FormatInt(rv.Int(), 10)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return strconv.FormatUint(rv.Uint(), 10)
	case reflect.Float32:
		return strconv.FormatFloat(rv.Float(), 'g', -1, 32)
	case reflect.Float64:
		return strconv.FormatFloat(rv.Float(), 'g', -1, 64)
	}
	return "NULL"
}

// Preview returns the SQL that a migration would execute. For SQLite, where
// structure changes are executed through the engine API, it returns
// descriptions instead of a full script.
func previewAlterField(dialect db.Dialect, table string, old, current FieldDef) []string {
	quote := dialect.QuoteIdent
	dialectName := dialect.Name()
	var statements []string
	add := func(format string, args ...any) {
		statements = append(statements, fmt.Sprintf(format, args...))
	}
	if strings.EqualFold(dialectName, "mysql") {
		if referenceChanged(old, current) && old.TargetTable != "" && old.TargetColumn != "" && len(old.TargetColumns) == 0 {
			add("ALTER TABLE %s DROP FOREIGN KEY %s", quote(table), quote(foreignKeyConstraintName(table, old.Column)))
		}
		if old.Unique && (!current.Unique || old.Column != current.Column) {
			add("ALTER TABLE %s DROP INDEX %s", quote(table), quote(old.Column))
		}
		if old.Column != current.Column {
			add("ALTER TABLE %s RENAME COLUMN %s TO %s", quote(table), quote(old.Column), quote(current.Column))
		}
		definition := fmt.Sprintf("%s %s", quote(current.Column), fieldColumnType(dialectName, current))
		if current.Null {
			definition += " NULL"
		} else {
			definition += " NOT NULL"
		}
		if value := fieldDefault(current); value != nil {
			definition += " DEFAULT " + sqlLiteralFor(dialectName, value)
		}
		add("ALTER TABLE %s MODIFY COLUMN %s", quote(table), definition)
		if referenceChanged(old, current) && current.TargetTable != "" && current.TargetColumn != "" && len(current.TargetColumns) == 0 {
			statement := fmt.Sprintf("ALTER TABLE %s ADD CONSTRAINT %s FOREIGN KEY (%s) REFERENCES %s (%s)",
				quote(table), quote(foreignKeyConstraintName(table, current.Column)), quote(current.Column),
				quote(current.TargetTable), quote(current.TargetColumn))
			if action := query.NormalizeOnDelete(current.OnDelete); action != "" && !strings.EqualFold(action, "NO ACTION") {
				statement += " ON DELETE " + action
			}
			statements = append(statements, statement)
		}
		if current.Unique && (!old.Unique || old.Column != current.Column) {
			add("ALTER TABLE %s ADD UNIQUE KEY %s (%s)", quote(table), quote(uniqueIndexName(table, []string{current.Column})), quote(current.Column))
		}
		return statements
	}
	oldFK := foreignKeyConstraintName(table, old.Column)
	oldUnique := uniqueConstraintName(table, []string{old.Column})
	if referenceChanged(old, current) && old.TargetTable != "" && old.TargetColumn != "" && len(old.TargetColumns) == 0 {
		add("ALTER TABLE %s DROP CONSTRAINT IF EXISTS %s", quote(table), quote(oldFK))
	}
	if old.Column != current.Column {
		add("ALTER TABLE %s RENAME COLUMN %s TO %s", quote(table), quote(old.Column), quote(current.Column))
	}
	if oldType, currentType := fieldSQLType(old), fieldSQLType(current); oldType != currentType && currentType != "" {
		add("ALTER TABLE %s ALTER COLUMN %s TYPE %s", quote(table), quote(current.Column), columnType(dialectName, currentType))
	}
	if old.Null != current.Null {
		action := "SET NOT NULL"
		if current.Null {
			action = "DROP NOT NULL"
		}
		add("ALTER TABLE %s ALTER COLUMN %s %s", quote(table), quote(current.Column), action)
	}
	if old.Unique && (!current.Unique || old.Column != current.Column) {
		add("ALTER TABLE %s DROP CONSTRAINT IF EXISTS %s", quote(table), quote(oldUnique))
	}
	if current.HasDefault || old.HasDefault {
		action := "DROP DEFAULT"
		if current.HasDefault {
			action = "SET DEFAULT " + sqlLiteralFor(dialectName, current.Default)
		}
		add("ALTER TABLE %s ALTER COLUMN %s %s", quote(table), quote(current.Column), action)
	}
	if referenceChanged(old, current) && current.TargetTable != "" && current.TargetColumn != "" && len(current.TargetColumns) == 0 {
		statement := fmt.Sprintf("ALTER TABLE %s ADD CONSTRAINT %s FOREIGN KEY (%s) REFERENCES %s (%s)",
			quote(table), quote(foreignKeyConstraintName(table, current.Column)), quote(current.Column),
			quote(current.TargetTable), quote(current.TargetColumn))
		if action := query.NormalizeOnDelete(current.OnDelete); action != "" && !strings.EqualFold(action, "NO ACTION") {
			statement += " ON DELETE " + action
		}
		statements = append(statements, statement)
	}
	if current.Unique && (!old.Unique || old.Column != current.Column) {
		add("ALTER TABLE %s ADD CONSTRAINT %s UNIQUE (%s)", quote(table), quote(uniqueConstraintName(table, []string{current.Column})), quote(current.Column))
	}
	return statements
}

func previewInitialState(migration *Migration) *State {
	state := NewState()
	all := All()
	if len(all) == 0 {
		return state
	}
	target := migrationKey(migration.App, migration.Name)
	ordered, err := orderMigrations(all, map[string]bool{})
	if err != nil {
		ordered = all
	}
	found := false
	for _, candidate := range ordered {
		if migrationKey(candidate.App, candidate.Name) == target {
			found = true
			break
		}
		if err := state.Apply(candidate.Operations); err != nil {
			state = NewState()
			break
		}
	}
	if found {
		return state
	}
	state = NewState()
	for _, candidate := range ForApp(migration.App) {
		if candidate.Name < migration.Name {
			if err := state.Apply(candidate.Operations); err != nil {
				return NewState()
			}
		}
	}
	return state
}

func Preview(connection db.DB, migration *Migration) ([]string, error) {
	dialectName := connection.Dialect().Name()
	isSQLite := strings.EqualFold(dialectName, "sqlite")
	state := previewInitialState(migration)
	var out []string
	for _, operation := range migration.Operations {
		switch op := operation.(type) {
		case RunSQL:
			out = append(out, op.SQL)
		case CreateModel:
			if isPrerequisiteTable(op.Table) {
				if err := state.Apply([]Operation{operation}); err != nil {
					return nil, err
				}
				continue
			}
			columns := make([]query.ColumnDef, 0, len(op.Fields))
			for _, field := range op.Fields {
				def := query.ColumnDef{
					Name:          field.Column,
					Type:          fieldColumnType(dialectName, field),
					NotNull:       !field.Null && !field.PrimaryKey,
					PrimaryKey:    field.PrimaryKey,
					AutoIncrement: field.Auto,
					Unique:        field.Unique,
					Default:       defaultExpr(dialectName, field),
					Generated:     field.Generated,
				}
				if field.TargetTable != "" && field.TargetColumn != "" && len(field.TargetColumns) == 0 {
					def.References = &query.Reference{
						Table:    field.TargetTable,
						Column:   field.TargetColumn,
						OnDelete: query.NormalizeOnDelete(field.OnDelete),
					}
				}
				columns = append(columns, def)
			}
			sql, _, err := query.Compile(connection.Dialect(), &query.CreateTable{
				Name:       op.Table,
				Columns:    columns,
				PrimaryKey: append([]string(nil), op.PrimaryKey...),
				Uniques:    uniqueColumns(op.Fields, op.UniqueTogether),
			})
			if err != nil {
				return nil, err
			}
			out = append(out, sql)
			for _, index := range op.Indexes {
				if isSQLite {
					out = append(out, "-- CreateIndex "+index.Name)
					continue
				}
				indexSQL, _, err := query.Compile(connection.Dialect(), createIndexStatement(op.Table, index))
				if err != nil {
					return nil, err
				}
				out = append(out, indexSQL)
			}
		case CreateJoinTable:
			if isPrerequisiteTable(op.JoinTable.Table) {
				if err := state.Apply([]Operation{operation}); err != nil {
					return nil, err
				}
				continue
			}
			sql, _, err := query.Compile(connection.Dialect(), joinTableCreate(op.JoinTable, dialectName))
			if err != nil {
				return nil, err
			}
			out = append(out, sql)
		case DeleteJoinTable:
			out = append(out, fmt.Sprintf("DROP TABLE %s;", connection.Dialect().QuoteIdent(op.Table)))
		case CreateIndex:
			if isSQLite {
				out = append(out, "-- CreateIndex "+op.Name)
			} else {
				indexSQL, _, err := query.Compile(connection.Dialect(), createIndexStatement(op.Table, IndexDef{
					Name: op.Name, Fields: op.Fields, Unique: op.Unique, Using: op.Using, OpClasses: op.OpClasses,
					Concurrently: op.Concurrently, Condition: op.Condition, Descending: op.Descending, Expressions: op.Expressions,
				}))
				if err != nil {
					return nil, err
				}
				out = append(out, indexSQL)
			}
		case DeleteIndex:
			if isSQLite {
				out = append(out, "-- DeleteIndex "+op.Name)
			} else {
				sql, _, err := query.Compile(connection.Dialect(), &query.DropIndex{Name: op.Name, Table: op.Table})
				if err != nil {
					return nil, err
				}
				out = append(out, sql)
			}
		case AddField:
			if isSQLite {
				out = append(out, "-- "+op.Describe())
				break
			}
			model, err := modelByName(state, op.Model)
			if err != nil {
				return nil, err
			}
			def := query.ColumnDef{
				Name:      op.Field.Column,
				Type:      fieldColumnType(dialectName, op.Field),
				NotNull:   !op.Field.Null && !op.Field.PrimaryKey,
				Unique:    op.Field.Unique,
				Default:   defaultExpr(dialectName, op.Field),
				Generated: op.Field.Generated,
			}
			if op.Field.TargetTable != "" && op.Field.TargetColumn != "" && len(op.Field.TargetColumns) == 0 {
				def.References = &query.Reference{
					Table: op.Field.TargetTable, Column: op.Field.TargetColumn,
					OnDelete: query.NormalizeOnDelete(op.Field.OnDelete),
				}
			}
			sql, _, err := query.Compile(connection.Dialect(), &query.AddColumn{Table: model.Table, Column: def})
			if err != nil {
				return nil, err
			}
			out = append(out, sql)
		case RemoveField:
			if isSQLite {
				out = append(out, "-- "+op.Describe())
				break
			}
			model, err := modelByName(state, op.Model)
			if err != nil {
				return nil, err
			}
			field, err := fieldByName(model, op.Field)
			if err != nil {
				return nil, err
			}
			if connection.Dialect().Name() == "mysql" && field.TargetTable != "" {
				out = append(out, fmt.Sprintf("ALTER TABLE %s DROP FOREIGN KEY %s",
					connection.Dialect().QuoteIdent(model.Table),
					connection.Dialect().QuoteIdent(foreignKeyConstraintName(model.Table, field.Column))))
			}
			sql, _, err := query.Compile(connection.Dialect(), &query.DropColumn{Table: model.Table, Name: field.Column})
			if err != nil {
				return nil, err
			}
			out = append(out, sql)
		case AlterJoinTable:
			if isSQLite {
				out = append(out, "-- "+op.Describe())
				break
			}
			renames, err := joinTableRenames(state, op)
			if err != nil {
				return nil, err
			}
			if op.From != op.JoinTable.Table {
				out = append(out, fmt.Sprintf("ALTER TABLE %s RENAME TO %s",
					connection.Dialect().QuoteIdent(op.From), connection.Dialect().QuoteIdent(op.JoinTable.Table)))
			}
			for _, rename := range renames {
				sql, _, err := query.Compile(connection.Dialect(), &rename)
				if err != nil {
					return nil, err
				}
				out = append(out, sql)
			}
		case RenameField:
			if isSQLite {
				out = append(out, "-- "+op.Describe())
				break
			}
			model, err := modelByName(state, op.Model)
			if err != nil {
				return nil, err
			}
			field, err := fieldByName(model, op.From)
			if err != nil {
				return nil, err
			}
			newColumn := op.NewColumn
			if newColumn == "" {
				newColumn = op.To
			}
			sql, _, err := query.Compile(connection.Dialect(), &query.RenameColumn{Table: model.Table, From: field.Column, To: newColumn})
			if err != nil {
				return nil, err
			}
			out = append(out, sql)
		case AddIndex:
			if isSQLite {
				out = append(out, "-- "+op.Describe())
				break
			}
			model, err := modelByName(state, op.Model)
			if err != nil {
				return nil, err
			}
			sql, _, err := query.Compile(connection.Dialect(), createIndexStatement(model.Table, op.Index))
			if err != nil {
				return nil, err
			}
			out = append(out, sql)
		case RemoveIndex:
			if isSQLite {
				out = append(out, "-- "+op.Describe())
				break
			}
			model, err := modelByName(state, op.Model)
			if err != nil {
				return nil, err
			}
			sql, _, err := query.Compile(connection.Dialect(), &query.DropIndex{Name: op.Name, Table: model.Table})
			if err != nil {
				return nil, err
			}
			out = append(out, sql)
		case RenameIndex:
			if isSQLite {
				out = append(out, "-- "+op.Describe())
				break
			}
			model, err := modelByName(state, op.Model)
			if err != nil {
				return nil, err
			}
			if strings.EqualFold(dialectName, "mysql") {
				out = append(out, fmt.Sprintf("ALTER TABLE %s RENAME INDEX %s TO %s",
					connection.Dialect().QuoteIdent(model.Table), connection.Dialect().QuoteIdent(op.OldName),
					connection.Dialect().QuoteIdent(op.NewName)))
			} else {
				out = append(out, fmt.Sprintf("ALTER INDEX %s RENAME TO %s",
					connection.Dialect().QuoteIdent(op.OldName), connection.Dialect().QuoteIdent(op.NewName)))
			}
		case AlterField:
			if isSQLite {
				out = append(out, "-- "+op.Describe())
				break
			}
			model, err := modelByName(state, op.Model)
			if err != nil {
				return nil, err
			}
			previous, err := fieldByName(model, op.Field.Name)
			if err != nil {
				return nil, err
			}
			out = append(out, previewAlterField(connection.Dialect(), model.Table, previous, op.Field)...)
		case AlterModelTable:
			model, err := modelByName(state, op.Model)
			if err != nil {
				return nil, err
			}
			if strings.EqualFold(dialectName, "mysql") {
				out = append(out, fmt.Sprintf("RENAME TABLE %s TO %s",
					connection.Dialect().QuoteIdent(model.Table), connection.Dialect().QuoteIdent(op.Table)))
			} else {
				out = append(out, fmt.Sprintf("ALTER TABLE %s RENAME TO %s",
					connection.Dialect().QuoteIdent(model.Table), connection.Dialect().QuoteIdent(op.Table)))
			}
		case DeleteModel:
			model, err := modelByName(state, op.Name)
			if err != nil {
				return nil, err
			}
			out = append(out, fmt.Sprintf("DROP TABLE %s;", connection.Dialect().QuoteIdent(model.Table)))
		default:
			out = append(out, "-- "+op.Describe())
		}
		if err := state.Apply([]Operation{operation}); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func uniqueColumns(fields []FieldDef, groups [][]string) [][]string {
	columns := make(map[string]string, len(fields))
	for _, field := range fields {
		columns[field.Name] = field.Column
	}
	out := make([][]string, 0, len(groups))
	for _, group := range groups {
		columnGroup := make([]string, 0, len(group))
		valid := true
		for _, name := range group {
			column, ok := columns[name]
			if !ok {
				valid = false
				break
			}
			columnGroup = append(columnGroup, column)
		}
		if valid && len(columnGroup) > 0 {
			out = append(out, columnGroup)
		}
	}
	return out
}

type sqliteIndexer interface {
	CreateIndex(ctx context.Context, table, name string, columns []string, unique bool) error
	DropIndex(ctx context.Context, name string) error
}

func applyCreateIndex(ctx context.Context, tx db.Tx, isSQLite bool, table string, index IndexDef) error {
	if index.Concurrently && !strings.EqualFold(tx.Dialect().Name(), "postgres") {
		return fmt.Errorf("migrations: CONCURRENTLY indexes are only supported on PostgreSQL")
	}
	if err := checkExpressionSupport(ctx, tx, index); err != nil {
		return err
	}
	if isSQLite {
		columns := index.Fields
		if len(index.Expressions) > 0 {
			columns = index.Expressions
		}
		if index.Using != "" || len(index.OpClasses) > 0 {
			return fmt.Errorf("migrations: SQLite does not support index method %q or operator classes", index.Using)
		}
		if index.Condition != "" {
			if indexer, ok := tx.(sqlitePartialIndexer); ok {
				return indexer.CreatePartialIndex(ctx, table, index.Name, columns, index.Unique, index.Condition)
			}
			return fmt.Errorf("migrations: SQLite partial index support is unavailable")
		}
		if indexer, ok := tx.(sqliteIndexer); ok {
			return indexer.CreateIndex(ctx, table, index.Name, columns, index.Unique)
		}
		return fmt.Errorf("migrations: SQLite index support is unavailable")
	}
	return execStatement(ctx, tx, createIndexStatement(table, index))
}

// renameMySQLColumn renames a column, recreating the expression indexes that
// use it, as MySQL refuses to rename it under them.
func renameMySQLColumn(ctx context.Context, tx db.Tx, model *ModelState, from, to string) error {
	var affected []IndexDef
	uses := func(expressions []string) bool {
		return !slices.Equal(expressions, renameInExpressions(expressions, from, to))
	}
	for _, index := range model.Indexes {
		if uses(index.Expressions) {
			affected = append(affected, index)
		}
	}
	for _, constraint := range model.Constraints {
		if uses(constraint.Expressions) {
			affected = append(affected, IndexDef{Name: constraint.Name, Unique: true, Expressions: constraint.Expressions})
		}
	}
	for _, index := range affected {
		if err := applyDropIndex(ctx, tx, false, model.Table, index.Name); err != nil {
			return err
		}
	}
	quote := tx.Dialect().QuoteIdent
	if err := execSQL(ctx, tx, fmt.Sprintf("ALTER TABLE %s RENAME COLUMN %s TO %s",
		quote(model.Table), quote(from), quote(to))); err != nil {
		return err
	}
	for _, index := range affected {
		index.Expressions = renameInExpressions(index.Expressions, from, to)
		if err := applyCreateIndex(ctx, tx, false, model.Table, index); err != nil {
			return err
		}
	}
	return nil
}

// checkExpressionSupport rejects expression indexes on MariaDB, which only
// indexes columns. MySQL has had them since 8.0.13.
func checkExpressionSupport(ctx context.Context, tx db.Tx, index IndexDef) error {
	if len(index.Expressions) == 0 || !strings.EqualFold(tx.Dialect().Name(), "mysql") {
		return nil
	}
	rows, err := tx.Query(ctx, "SELECT VERSION()")
	if err != nil {
		return err
	}
	defer rows.Close()
	var version string
	if rows.Next() {
		if err := rows.Scan(&version); err != nil {
			return err
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if strings.Contains(strings.ToLower(version), "mariadb") {
		return fmt.Errorf("migrations: MariaDB does not support expression index %s; index a generated column instead", index.Name)
	}
	return nil
}

type sqlitePartialIndexer interface {
	CreatePartialIndex(ctx context.Context, table, name string, columns []string, unique bool, where string) error
}

func createIndexStatement(table string, index IndexDef) *query.CreateIndex {
	return &query.CreateIndex{
		Name:         index.Name,
		Table:        table,
		Columns:      index.Fields,
		Unique:       index.Unique,
		Using:        index.Using,
		OpClasses:    index.OpClasses,
		Concurrently: index.Concurrently,
		Where:        index.Condition,
		Descending:   index.Descending,
		Expressions:  index.Expressions,
	}
}

func orderWithRespectToIndex(table, parentColumn string) string {
	name := table + "_" + parentColumn + "__order_uniq"
	if len(name) <= 63 {
		return name
	}
	return name[:63]
}

func applyDropIndex(ctx context.Context, tx db.Tx, isSQLite bool, table, name string) error {
	if isSQLite {
		if dropper, ok := tx.(sqliteIndexDropper); ok {
			return dropper.DropIndexIfExists(ctx, name)
		}
		if indexer, ok := tx.(sqliteIndexer); ok {
			return indexer.DropIndex(ctx, name)
		}
		return fmt.Errorf("migrations: SQLite index support is unavailable")
	}
	return execStatement(ctx, tx, &query.DropIndex{Name: name, Table: table, IfExists: true})
}

func initialTablesExist(ctx context.Context, connection db.DB, migration *Migration) (bool, error) {
	tables := make([]string, 0)
	for _, operation := range migration.Operations {
		switch typed := operation.(type) {
		case CreateModel:
			if typed.Table != "" && !typed.Unmanaged && !isPrerequisiteTable(typed.Table) {
				tables = append(tables, typed.Table)
			}
		case AlterJoinTable:
			if !isPrerequisiteTable(typed.JoinTable.Table) {
				tables = append(tables, typed.JoinTable.Table)
			}
		case CreateJoinTable:
			if typed.JoinTable.Table != "" && !isPrerequisiteTable(typed.JoinTable.Table) {
				tables = append(tables, typed.JoinTable.Table)
			}
		}
	}
	if len(tables) == 0 {
		return false, nil
	}
	for _, table := range tables {
		exists, err := tableExistsForMigration(ctx, connection, table)
		if err != nil {
			return false, err
		}
		if !exists {
			return false, nil
		}
	}
	return true, nil
}

func tableExistsForMigration(ctx context.Context, connection db.DB, table string) (bool, error) {
	if file, ok := connection.(*sqlite.DB); ok {
		_, exists := file.Table(table)
		return exists, nil
	}
	dialect := connection.Dialect()
	var statement string
	switch strings.ToLower(dialect.Name()) {
	case "sqlite":
		statement = "SELECT name FROM sqlite_master WHERE type = 'table' AND name = " + dialect.Placeholder(1)
	case "postgres":
		statement = "SELECT EXISTS (SELECT 1 FROM information_schema.tables WHERE table_schema = current_schema() AND table_name = " + dialect.Placeholder(1) + ")"
	case "mysql":
		statement = "SELECT EXISTS (SELECT 1 FROM information_schema.tables WHERE table_schema = DATABASE() AND table_name = " + dialect.Placeholder(1) + ")"
	default:
		return false, fmt.Errorf("%w: table existence on %s", errs.ErrNotSupported, dialect.Name())
	}
	rows, err := connection.Query(ctx, statement, table)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	if !rows.Next() {
		return false, rows.Err()
	}
	var value any
	if err := rows.Scan(&value); err != nil {
		return false, err
	}
	switch typed := value.(type) {
	case bool:
		return typed, nil
	case int64:
		return typed != 0, nil
	case int:
		return typed != 0, nil
	case string:
		return typed == "1" || strings.EqualFold(typed, "true") || strings.EqualFold(typed, "t"), nil
	case []byte:
		return string(typed) == "1" || strings.EqualFold(string(typed), "true") || strings.EqualFold(string(typed), "t"), nil
	default:
		return false, nil
	}
}
