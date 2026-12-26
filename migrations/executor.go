package migrations

import (
	"context"
	"fmt"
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
	SkipLock    bool
	LockTTL     time.Duration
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
		lock := &MigrationLock{DB: connection, TTL: options.LockTTL}
		release, err := lock.Acquire(ctx)
		if err != nil {
			return nil, err
		}
		defer release()
	}
	if err := runPrerequisites(ctx, connection); err != nil {
		return nil, err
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

	for _, migration := range ordered {
		key := migrationKey(migration.App, migration.Name)
		if applied[key] {
			if err := state.Apply(migration.Operations); err != nil {
				return nil, fmt.Errorf("%s: %w", key, err)
			}
			continue
		}
		if options.App != "" && migration.App != options.App {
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
		if err := applyMigration(ctx, connection, migration, state); err != nil {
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

func applyMigration(ctx context.Context, connection db.DB, migration *Migration, state *State) error {
	atomic := migration.Atomic == nil || *migration.Atomic
	var tx db.Tx
	if atomic {
		opened, err := connection.Begin(ctx)
		if err != nil {
			return err
		}
		tx = opened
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

func applyOperation(ctx context.Context, tx db.Tx, operation Operation, state *State) error {
	dialectName := tx.Dialect().Name()
	isSQLite := strings.EqualFold(dialectName, "sqlite")
	alterer, _ := tx.(sqliteAlterer)

	switch op := operation.(type) {
	case CreateModel:
		if op.Unmanaged || isPrerequisiteTable(op.Table) {
			return nil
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
				Default:       defaultExpr(field),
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

	case CreateJoinTable:
		if isPrerequisiteTable(op.JoinTable.Table) {
			return nil
		}
		sql, err := execJoinTable(ctx, tx, isSQLite, op.JoinTable)
		_ = sql
		return err

	case DeleteJoinTable:
		return execStatement(ctx, tx, &query.DropTable{Name: op.Table})

	case AlterUniqueTogether:
		model, err := modelByName(state, op.Model)
		if err != nil {
			return err
		}
		if isSQLite {
			return alterSQLiteUniqueTogether(ctx, tx, model, op.UniqueTogether)
		}
		return alterPostgresUniqueTogether(ctx, tx, model, op.UniqueTogether)

	case AddIndex:
		model, err := modelByName(state, op.Model)
		if err != nil {
			return err
		}
		return applyCreateIndex(ctx, tx, isSQLite, model.Table, op.Index)

	case RemoveIndex:
		return applyDropIndex(ctx, tx, isSQLite, op.Name)

	case RenameIndex:
		if alterer != nil {
			return alterer.RenameIndex(ctx, op.OldName, op.NewName)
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
		default:
			return fmt.Errorf("migrations: unsupported constraint %T", op.Constraint)
		}

	case RemoveConstraint:
		model, err := modelByName(state, op.Model)
		if err != nil {
			return err
		}
		if alterer != nil {
			return alterer.RemoveConstraint(ctx, model.Table, op.Name)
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
		if err := execSQL(ctx, tx, fmt.Sprintf("ALTER TABLE %s DROP CONSTRAINT IF EXISTS %s",
			quote(model.Table), quote(model.Table+"_pkey"))); err != nil {
			return err
		}
		return execSQL(ctx, tx, fmt.Sprintf("ALTER TABLE %s ADD PRIMARY KEY (%s)",
			quote(model.Table), quotedList(tx, op.PrimaryKey)))

	case CreateIndex:
		return applyCreateIndex(ctx, tx, isSQLite, op.Table, IndexDef{
			Name: op.Name, Fields: op.Fields, Unique: op.Unique,
		})

	case DeleteIndex:
		return applyDropIndex(ctx, tx, isSQLite, op.Name)

	case DeleteModel:
		model, err := modelByName(state, op.Name)
		if err != nil {
			return err
		}
		return execStatement(ctx, tx, &query.DropTable{Name: model.Table})

	case AddField:
		model, err := modelByName(state, op.Model)
		if err != nil {
			return err
		}
		if alterer != nil {
			if err := alterer.AddColumn(ctx, model.Table, op.Field.Column,
				fieldColumnType(dialectName, op.Field), fieldDefault(op.Field)); err != nil {
				return err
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
			Name:    op.Field.Column,
			Type:    fieldColumnType(dialectName, op.Field),
			NotNull: !op.Field.Null && !op.Field.HasDefault,
			Unique:  op.Field.Unique,
			Default: defaultExpr(op.Field),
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
		if alterer != nil {
			if old.Column != op.Field.Column {
				if err := alterer.RenameColumn(ctx, model.Table, old.Column, op.Field.Column); err != nil {
					return err
				}
			}
			if err := alterer.AlterColumnOptions(ctx, model.Table, op.Field.Column,
				fieldColumnType(dialectName, op.Field), !op.Field.Null && !op.Field.PrimaryKey,
				defaultSQLForField(op.Field)); err != nil {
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
			action = "SET DEFAULT " + sqlLiteral(current.Default)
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

func defaultSQLForField(field FieldDef) string {
	value := fieldDefault(field)
	if value == nil {
		return ""
	}
	return sqlLiteral(value)
}

func defaultExpr(field FieldDef) query.Expr {
	value := fieldDefault(field)
	if value == nil {
		return nil
	}
	return query.Raw{SQL: sqlLiteral(value)}
}

func sqlLiteral(value any) string {
	switch typed := value.(type) {
	case nil:
		return "NULL"
	case string:
		return "'" + strings.ReplaceAll(typed, "'", "''") + "'"
	case bool:
		if typed {
			return "TRUE"
		}
		return "FALSE"
	case int:
		return strconv.Itoa(typed)
	case int64:
		return strconv.FormatInt(typed, 10)
	case float64:
		return strconv.FormatFloat(typed, 'g', -1, 64)
	case time.Time:
		return "'" + typed.UTC().Format(time.RFC3339Nano) + "'"
	}
	return "NULL"
}

// Preview returns the SQL that a migration would execute. For SQLite, where
// structure changes are executed through the engine API, it returns
// descriptions instead of a full script.
func Preview(connection db.DB, migration *Migration) ([]string, error) {
	dialectName := connection.Dialect().Name()
	isSQLite := strings.EqualFold(dialectName, "sqlite")
	state := NewState()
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
					Default:       defaultExpr(field),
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
				indexSQL, _, err := query.Compile(connection.Dialect(), &query.CreateIndex{
					Name: index.Name, Table: op.Table, Columns: index.Fields, Unique: index.Unique,
				})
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
				indexSQL, _, err := query.Compile(connection.Dialect(), &query.CreateIndex{
					Name: op.Name, Table: op.Table, Columns: op.Fields, Unique: op.Unique,
				})
				if err != nil {
					return nil, err
				}
				out = append(out, indexSQL)
			}
		case DeleteIndex:
			if isSQLite {
				out = append(out, "-- DeleteIndex "+op.Name)
			} else {
				out = append(out, "DROP INDEX "+connection.Dialect().QuoteIdent(op.Name)+";")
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
	if isSQLite {
		if index.Using != "" || len(index.OpClasses) > 0 {
			return fmt.Errorf("migrations: SQLite does not support index method %q or operator classes", index.Using)
		}
		if indexer, ok := tx.(sqliteIndexer); ok {
			return indexer.CreateIndex(ctx, table, index.Name, index.Fields, index.Unique)
		}
		return fmt.Errorf("migrations: SQLite index support is unavailable")
	}
	return execStatement(ctx, tx, &query.CreateIndex{
		Name:      index.Name,
		Table:     table,
		Columns:   index.Fields,
		Unique:    index.Unique,
		Using:     index.Using,
		OpClasses: index.OpClasses,
	})
}

func orderWithRespectToIndex(table, parentColumn string) string {
	name := table + "_" + parentColumn + "__order_uniq"
	if len(name) <= 63 {
		return name
	}
	return name[:63]
}

func applyDropIndex(ctx context.Context, tx db.Tx, isSQLite bool, name string) error {
	if isSQLite {
		if dropper, ok := tx.(sqliteIndexDropper); ok {
			return dropper.DropIndexIfExists(ctx, name)
		}
		if indexer, ok := tx.(sqliteIndexer); ok {
			return indexer.DropIndex(ctx, name)
		}
		return fmt.Errorf("migrations: SQLite index support is unavailable")
	}
	return execStatement(ctx, tx, &query.DropIndex{Name: name})
}

func initialTablesExist(ctx context.Context, connection db.DB, migration *Migration) (bool, error) {
	tables := make([]string, 0)
	for _, operation := range migration.Operations {
		switch typed := operation.(type) {
		case CreateModel:
			if typed.Table != "" && !typed.Unmanaged && !isPrerequisiteTable(typed.Table) {
				tables = append(tables, typed.Table)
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
