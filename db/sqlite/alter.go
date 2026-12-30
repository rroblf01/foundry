package sqlite

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// Alter operations used by the migration engine. Plain SQLite cannot express
// most schema changes, so the engine rewrites the affected table instead.

func (db *DB) writeTransaction(fn func() error) error {
	db.writeMu.Lock()
	defer db.writeMu.Unlock()
	if err := db.checkOpen(); err != nil {
		return err
	}
	if db.journal == nil {
		if err := db.beginWrite(); err != nil {
			return err
		}
		if err := fn(); err != nil {
			_ = db.rollbackWrite()
			return err
		}
		return db.commitWrite()
	}
	return fn()
}

// AddColumn appends a column to a table, filling existing rows with the
// default value.
func (db *DB) AddColumn(ctx context.Context, table, name, declType string, defaultValue any) error {
	return db.writeTransaction(func() error {
		return db.addColumn(table, name, declType, defaultValue)
	})
}

// DropColumn removes a column and its values.
func (db *DB) DropColumn(ctx context.Context, table, name string) error {
	return db.writeTransaction(func() error { return db.dropColumn(table, name) })
}

// RenameColumn renames a column.
func (db *DB) RenameColumn(ctx context.Context, table, from, to string) error {
	return db.writeTransaction(func() error { return db.renameColumn(table, from, to) })
}

// RenameTable renames a table without moving its pages.
func (db *DB) RenameTable(ctx context.Context, table, to string) error {
	return db.writeTransaction(func() error { return db.renameTable(table, to) })
}

// AlterColumnType rewrites the declared type of a column. SQLite stores types
// per value, so existing data does not need to change.
func (db *DB) AlterColumnType(ctx context.Context, table, column, declType string) error {
	return db.writeTransaction(func() error { return db.alterColumnType(table, column, declType) })
}

// Transaction-bound variants.

func (tx *Tx) AddColumn(ctx context.Context, table, name, declType string, defaultValue any) error {
	if tx.done {
		return fmt.Errorf("sqlite: transaction already finished")
	}
	return tx.db.addColumn(table, name, declType, defaultValue)
}

func (tx *Tx) DropColumn(ctx context.Context, table, name string) error {
	if tx.done {
		return fmt.Errorf("sqlite: transaction already finished")
	}
	return tx.db.dropColumn(table, name)
}

func (tx *Tx) RenameColumn(ctx context.Context, table, from, to string) error {
	if tx.done {
		return fmt.Errorf("sqlite: transaction already finished")
	}
	return tx.db.renameColumn(table, from, to)
}

func (tx *Tx) RenameTable(ctx context.Context, table, to string) error {
	if tx.done {
		return fmt.Errorf("sqlite: transaction already finished")
	}
	return tx.db.renameTable(table, to)
}

func (tx *Tx) AlterColumnType(ctx context.Context, table, column, declType string) error {
	if tx.done {
		return fmt.Errorf("sqlite: transaction already finished")
	}
	return tx.db.alterColumnType(table, column, declType)
}

// AlterColumnOptions updates the type, nullability and default of a column
// while preserving its other constraints.
func (tx *Tx) AlterColumnOptions(ctx context.Context, table, column, declType string, notNull bool, defaultSQL string) error {
	if tx.done {
		return fmt.Errorf("sqlite: transaction already finished")
	}
	return tx.db.alterColumnOptions(table, column, declType, notNull, defaultSQL)
}

// AlterPrimaryKey replaces the primary key of a table.
func (tx *Tx) AlterPrimaryKey(ctx context.Context, table string, columns []string) error {
	if tx.done {
		return fmt.Errorf("sqlite: transaction already finished")
	}
	return tx.db.alterPrimaryKey(table, columns)
}

// AddCheckConstraint appends a table-level CHECK constraint.
func (tx *Tx) AddCheckConstraint(ctx context.Context, table, name, check string) error {
	if tx.done {
		return fmt.Errorf("sqlite: transaction already finished")
	}
	return tx.db.addCheckConstraint(table, name, check)
}

// RemoveConstraint removes a named unique index or CHECK constraint.
func (tx *Tx) RemoveConstraint(ctx context.Context, table, name string) error {
	if tx.done {
		return fmt.Errorf("sqlite: transaction already finished")
	}
	return tx.db.removeConstraint(table, name)
}

func (db *DB) addCheckConstraint(table, name, check string) error {
	columns, err := db.Columns(table)
	if err != nil {
		return err
	}
	checks := append(db.tableChecks(table), "CONSTRAINT "+quoteIdent(name)+" CHECK ("+check+")")
	return db.setTableSQL(table, db.buildTableSQLWithSuffix(table, columns, db.primaryKeyColumns(table), checks))
}

func (db *DB) removeConstraint(table, name string) error {
	if err := db.dropIndex(name); err == nil {
		return nil
	} else if !errors.Is(err, ErrNoSuchTable) {
		return err
	}
	columns, err := db.Columns(table)
	if err != nil {
		return err
	}
	checks := db.tableChecks(table)
	kept := checks[:0]
	removed := false
	for _, constraint := range checks {
		if strings.EqualFold(checkConstraintName(constraint), name) {
			removed = true
			continue
		}
		kept = append(kept, constraint)
	}
	if !removed {
		return nil
	}
	return db.setTableSQL(table, db.buildTableSQLWithSuffix(table, columns, db.primaryKeyColumns(table), kept))
}

// RenameIndex changes an index name without rebuilding its pages.
func (tx *Tx) RenameIndex(ctx context.Context, from, to string) error {
	if tx.done {
		return fmt.Errorf("sqlite: transaction already finished")
	}
	return tx.db.renameIndex(from, to)
}

func (db *DB) renameIndex(from, to string) error {
	rows, err := db.schemaRows()
	if err != nil {
		return err
	}
	found := false
	for i := range rows {
		values := rows[i].values
		if len(values) < 5 {
			continue
		}
		entryType, _ := values[0].(string)
		name, _ := values[1].(string)
		if entryType != "index" || name != from {
			continue
		}
		table, _ := values[2].(string)
		sql, _ := values[4].(string)
		values[1] = to
		values[4] = rewriteIndexSQL(to, table, sql)
		rows[i].values = values
		found = true
		break
	}
	if !found {
		return fmt.Errorf("%w: index %s", ErrNoSuchTable, from)
	}
	if err := db.rebuildTable(1, rows); err != nil {
		return err
	}
	db.hdr.schemaCookie++
	return db.reloadSchema()
}

// AlterColumnReference changes or removes the foreign key of a column.
func (tx *Tx) AlterColumnReference(ctx context.Context, table, column, targetTable, targetColumn, onDelete string) error {
	if tx.done {
		return fmt.Errorf("sqlite: transaction already finished")
	}
	return tx.db.alterColumnReference(table, column, targetTable, targetColumn, onDelete)
}

func (db *DB) addColumn(table, name, declType string, defaultValue any) error {
	columns, err := db.Columns(table)
	if err != nil {
		return err
	}
	if findColumn(columns, name) >= 0 {
		return fmt.Errorf("%w: column %s.%s already exists", ErrConstraint, table, name)
	}
	column := Column{Name: name, DeclType: declType}
	if defaultValue != nil {
		column.DefaultSQL = formatDefaultSQL(defaultValue)
	}
	if clause := columnGenerated(declType); clause != "" {
		column.DeclType = columnDeclType(withoutGenerated(declType))
		column.GeneratedSQL = clause
	}
	columns = append(columns, column)
	rows, err := db.loadRawRows(table)
	if err != nil {
		return err
	}
	for i := range rows {
		rows[i].values = append(rows[i].values, defaultValue)
		if err := computeGenerated(table, columns, rows[i].rowid, rows[i].values); err != nil {
			return err
		}
	}
	root, err := db.tableRoot(table)
	if err != nil {
		return err
	}
	if err := db.rebuildTable(root, rows); err != nil {
		return err
	}
	return db.setTableSQL(table, db.tableSQL(table, columns, db.primaryKeyColumns(table)))
}

func (db *DB) dropColumn(table, name string) error {
	columns, err := db.Columns(table)
	if err != nil {
		return err
	}
	index := findColumn(columns, name)
	if index < 0 {
		return fmt.Errorf("%w: column %s.%s does not exist", ErrNoSuchTable, table, name)
	}
	columns = append(columns[:index], columns[index+1:]...)
	if err := db.dropIndexesUsingColumn(table, name); err != nil {
		return err
	}
	rows, err := db.loadRawRows(table)
	if err != nil {
		return err
	}
	for i := range rows {
		if index < len(rows[i].values) {
			rows[i].values = append(rows[i].values[:index], rows[i].values[index+1:]...)
		}
	}
	primaryKey := db.primaryKeyColumns(table)
	kept := primaryKey[:0]
	for _, candidate := range primaryKey {
		if !strings.EqualFold(candidate, name) {
			kept = append(kept, candidate)
		}
	}
	// Publish the new column layout before rebuilding indexes so index column
	// positions match the shortened records.
	var constraints []string
	for _, definition := range db.tableConstraints(table) {
		if key, ok := parseTableForeignKey(definition); ok && containsColumn(key.Columns, name) {
			continue
		}
		constraints = append(constraints, definition)
	}
	if err := db.setTableSQL(table, db.buildTableSQLWithSuffix(table, columns, kept, constraints)); err != nil {
		return err
	}
	root, err := db.tableRoot(table)
	if err != nil {
		return err
	}
	return db.rebuildTable(root, rows)
}

func (db *DB) renameColumn(table, from, to string) error {
	columns, err := db.Columns(table)
	if err != nil {
		return err
	}
	index := findColumn(columns, from)
	if index < 0 {
		return fmt.Errorf("%w: column %s.%s does not exist", ErrNoSuchTable, table, from)
	}
	if findColumn(columns, to) >= 0 {
		return fmt.Errorf("%w: column %s.%s already exists", ErrConstraint, table, to)
	}
	indexes, err := db.indexesFor(table)
	if err != nil {
		return err
	}
	var recreate []indexInfo
	for _, index := range indexes {
		if !containsColumn(index.Columns, from) && index.Where == replaceIdentifier(index.Where, from, to) {
			continue
		}
		if err := db.dropIndex(index.Name); err != nil {
			return err
		}
		updated := make([]string, len(index.Columns))
		for i, column := range index.Columns {
			if strings.EqualFold(column, from) {
				updated[i] = to
			} else {
				updated[i] = column
			}
		}
		index.Columns = updated
		index.Where = replaceIdentifier(index.Where, from, to)
		recreate = append(recreate, index)
	}
	columns[index].Name = to
	for i := range columns {
		if columns[i].GeneratedSQL != "" {
			columns[i].GeneratedSQL = renameInExpression(columns[i].GeneratedSQL, from, to)
		}
	}
	primaryKey := db.primaryKeyColumns(table)
	for i, candidate := range primaryKey {
		if strings.EqualFold(candidate, from) {
			primaryKey[i] = to
		}
	}
	constraints, _ := renameForeignKeyColumn(db.tableConstraints(table), table, from, to, true)
	if err := db.setTableSQL(table, db.buildTableSQLWithSuffix(table, columns, primaryKey, constraints)); err != nil {
		return err
	}
	if err := db.rewriteReferencingKeys(table, func(key *tableForeignKey) bool {
		changed := false
		for i, name := range key.RefColumns {
			if strings.EqualFold(key.Table, table) && strings.EqualFold(name, from) {
				key.RefColumns[i], changed = to, true
			}
		}
		return changed
	}); err != nil {
		return err
	}
	for _, index := range recreate {
		if err := db.createPartialIndex(table, index.Name, index.Columns, index.Unique, index.Where); err != nil {
			return err
		}
	}
	return nil
}

func (db *DB) renameTable(table, to string) error {
	if _, exists := db.Table(to); exists {
		return fmt.Errorf("%w: %s", ErrTableExists, to)
	}
	columns, err := db.Columns(table)
	if err != nil {
		return err
	}
	rows, err := db.schemaRows()
	if err != nil {
		return err
	}
	constraints := append([]string(nil), db.tableConstraints(table)...)
	for i, definition := range constraints {
		if key, ok := parseTableForeignKey(definition); ok && strings.EqualFold(key.Table, table) {
			key.Table = to
			constraints[i] = key.definition()
		}
	}
	renamedSQL := buildTableSQLMode(to, columns, db.primaryKeyColumns(table), constraints, db.withoutRowID(table))
	if db.withoutRowID(table) {
		renamedSQL += " WITHOUT ROWID"
	}
	found := false
	for i := range rows {
		values := rows[i].values
		if len(values) < 5 {
			continue
		}
		name, _ := values[1].(string)
		tblName, _ := values[2].(string)
		if tblName == table {
			values[2] = to
			if sql, ok := values[4].(string); ok && values[0] == "index" && sql != "" {
				values[4] = rewriteIndexSQL(name, to, sql)
			}
		}
		if name == table {
			values[1] = to
			values[4] = renamedSQL
			found = true
		}
		rows[i].values = values
	}
	if !found {
		return fmt.Errorf("%w: %s", ErrNoSuchTable, table)
	}
	if err := db.rebuildTable(1, rows); err != nil {
		return err
	}
	db.hdr.schemaCookie++
	if err := db.reloadSchema(); err != nil {
		return err
	}
	return db.rewriteReferencingKeys(to, func(key *tableForeignKey) bool {
		if !strings.EqualFold(key.Table, table) {
			return false
		}
		key.Table = to
		return true
	})
}

func (db *DB) alterColumnOptions(table, column, declType string, notNull bool, defaultSQL string) error {
	columns, err := db.Columns(table)
	if err != nil {
		return err
	}
	index := findColumn(columns, column)
	if index < 0 {
		return fmt.Errorf("%w: column %s.%s does not exist", ErrNoSuchTable, table, column)
	}
	columns[index].DeclType = declType
	columns[index].NotNull = notNull
	columns[index].DefaultSQL = defaultSQL
	return db.setTableSQL(table, db.tableSQL(table, columns, db.primaryKeyColumns(table)))
}

func (db *DB) alterColumnType(table, column, declType string) error {
	columns, err := db.Columns(table)
	if err != nil {
		return err
	}
	index := findColumn(columns, column)
	if index < 0 {
		return fmt.Errorf("%w: column %s.%s does not exist", ErrNoSuchTable, table, column)
	}
	columns[index].DeclType = declType
	return db.setTableSQL(table, db.tableSQL(table, columns, db.primaryKeyColumns(table)))
}

func (db *DB) alterPrimaryKey(table string, names []string) error {
	if err := db.ensureUniqueIndexes(table); err != nil {
		return err
	}
	columns, err := db.Columns(table)
	if err != nil {
		return err
	}
	oldPKColumns, oldRowidAlias := primaryKeyPlan(columns, db.primaryKeyColumns(table))
	if len(names) == 0 {
		return fmt.Errorf("%w: primary key needs columns", ErrInvalidFormat)
	}
	seen := make(map[string]bool)
	for _, name := range names {
		index := findColumn(columns, name)
		if index < 0 {
			return fmt.Errorf("%w: column %s.%s does not exist", ErrNoSuchTable, table, name)
		}
		key := strings.ToLower(columns[index].Name)
		if seen[key] {
			return fmt.Errorf("%w: duplicate primary key column %s", ErrConstraint, name)
		}
		seen[key] = true
	}
	oldIPK := findIntPrimaryKey(columns)
	newIPK := -1
	if len(names) == 1 {
		index := findColumn(columns, names[0])
		if index >= 0 && isIntegerDecl(columns[index].DeclType) {
			newIPK = index
		}
	}
	rows, err := db.loadRawRows(table)
	if err != nil {
		return err
	}
	// Materialize an old rowid alias before it becomes an ordinary column.
	if oldIPK >= 0 {
		for i := range rows {
			if oldIPK < len(rows[i].values) && rows[i].values[oldIPK] == nil {
				rows[i].values[oldIPK] = rows[i].rowid
			}
		}
	}
	// Rekey rows when the new key aliases rowid, preserving the values of the
	// selected column as the new row identities.
	if newIPK >= 0 {
		used := make(map[int64]bool, len(rows))
		for i := range rows {
			var raw any
			if newIPK < len(rows[i].values) {
				raw = rows[i].values[newIPK]
			}
			if raw == nil {
				raw = rows[i].rowid
			}
			id, ok := indexID(raw)
			if !ok || id <= 0 {
				return fmt.Errorf("%w: cannot use %s.%s as an integer primary key",
					ErrConstraint, table, columns[newIPK].Name)
			}
			if used[id] {
				return fmt.Errorf("%w: duplicate primary key value %d", ErrConstraint, id)
			}
			used[id] = true
			rows[i].rowid = id
			rows[i].values[newIPK] = nil
		}
	}
	if len(oldPKColumns) > 0 && !oldRowidAlias {
		if err := db.dropIndex(uniqueIndexName(table, oldPKColumns)); err != nil && !errors.Is(err, ErrNoSuchTable) {
			return err
		}
	}
	for i := range columns {
		columns[i].PrimaryKey = len(names) == 1 && strings.EqualFold(columns[i].Name, names[0])
	}
	tableKey := []string(nil)
	if len(names) > 1 {
		tableKey = append([]string(nil), names...)
	}
	if err := db.setTableSQL(table, db.tableSQL(table, columns, tableKey)); err != nil {
		return err
	}
	if oldIPK >= 0 || newIPK >= 0 {
		root, err := db.tableRoot(table)
		if err != nil {
			return err
		}
		if err := db.rebuildTable(root, rows); err != nil {
			return err
		}
	}
	newPKColumns, newRowidAlias := primaryKeyPlan(columns, tableKey)
	if len(newPKColumns) > 0 && !newRowidAlias {
		if err := db.createIndex(table, uniqueIndexName(table, newPKColumns), newPKColumns, true); err != nil {
			return err
		}
	}
	return nil
}

func isIntegerDecl(declType string) bool {
	return strings.Contains(strings.ToUpper(declType), "INT")
}

func (db *DB) alterColumnReference(table, column, targetTable, targetColumn, onDelete string) error {
	columns, err := db.Columns(table)
	if err != nil {
		return err
	}
	index := findColumn(columns, column)
	if index < 0 {
		return fmt.Errorf("%w: column %s.%s does not exist", ErrNoSuchTable, table, column)
	}
	if targetTable == "" {
		columns[index].References = nil
	} else {
		action := onDelete
		if action == "" {
			action = "NO ACTION"
		}
		columns[index].References = &Reference{
			Table: targetTable, Column: targetColumn, OnDelete: action,
		}
	}
	return db.setTableSQL(table, db.tableSQL(table, columns, db.primaryKeyColumns(table)))
}

func (db *DB) setTableSQL(table, sql string) error {
	rows, err := db.schemaRows()
	if err != nil {
		return err
	}
	for i := range rows {
		values := rows[i].values
		if len(values) < 5 {
			continue
		}
		name, _ := values[1].(string)
		entryType, _ := values[0].(string)
		if name == table && entryType == "table" {
			values[4] = sql
			rows[i].values = values
			if err := db.rebuildTable(1, rows); err != nil {
				return err
			}
			db.hdr.schemaCookie++
			return db.reloadSchema()
		}
	}
	return fmt.Errorf("%w: %s", ErrNoSuchTable, table)
}

func (db *DB) dropIndexesUsingColumn(table, column string) error {
	indexes, err := db.indexesFor(table)
	if err != nil {
		return err
	}
	for _, index := range indexes {
		// A partial index also depends on the columns of its condition.
		if containsColumn(index.Columns, column) || index.Where != replaceIdentifier(index.Where, column, "?") {
			if err := db.dropIndex(index.Name); err != nil {
				return err
			}
		}
	}
	return nil
}

func containsColumn(columns []string, name string) bool {
	for _, column := range columns {
		if strings.EqualFold(column, name) {
			return true
		}
	}
	return false
}

func findColumn(columns []Column, name string) int {
	for i, column := range columns {
		if strings.EqualFold(column.Name, name) {
			return i
		}
	}
	return -1
}
