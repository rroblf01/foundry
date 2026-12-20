package sqlite

import (
	"errors"
	"fmt"
	"strings"
)

// ErrNoSuchTable reports an operation on a table that does not exist.
var ErrNoSuchTable = errors.New("sqlite: no such table")

// ErrTableExists reports CREATE TABLE for an existing table without IF NOT
// EXISTS.
var ErrTableExists = errors.New("sqlite: table already exists")

// ErrNotSupported reports a statement the engine does not implement yet.
var ErrNotSupported = errors.New("sqlite: statement not supported yet")

func quoteIdent(name string) string {
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}

// createTable adds a table to the schema and allocates its empty root page.
func (db *DB) createTable(name string, columns []Column, primaryKey []string, uniques [][]string, ifNotExists, withoutRowID bool) error {
	if _, exists := db.Table(name); exists {
		if ifNotExists {
			return nil
		}
		return fmt.Errorf("%w: %s", ErrTableExists, name)
	}
	if len(columns) == 0 {
		return fmt.Errorf("%w: table %s has no columns", ErrInvalidFormat, name)
	}
	if withoutRowID {
		hasPrimary := len(primaryKey) > 0
		for _, column := range columns {
			if column.PrimaryKey {
				hasPrimary = true
				break
			}
		}
		if !hasPrimary {
			return fmt.Errorf("%w: WITHOUT ROWID table %s has no primary key", ErrInvalidFormat, name)
		}
	}
	root, err := db.allocatePage()
	if err != nil {
		return err
	}
	pageType := byte(pageLeafTable)
	if withoutRowID {
		pageType = pageLeafIndex
	}
	builder := newPageBuilder(db.p.h.PageSize, db.p.h.Reserved, 0, pageType)
	if err := db.writePage(root, builder.finish(0)); err != nil {
		return err
	}

	schema, err := db.schemaRows()
	if err != nil {
		return err
	}
	var maxRowid int64
	for _, row := range schema {
		if row.rowid > maxRowid {
			maxRowid = row.rowid
		}
	}
	sql := sanitizedCreateTable(name, columns, primaryKey)
	if withoutRowID {
		sql += " WITHOUT ROWID"
	}
	schema = append(schema, tableRow{
		rowid: maxRowid + 1,
		values: []any{
			"table",
			name,
			name,
			int64(root),
			sql,
		},
	})
	if err := db.rebuildTable(1, schema); err != nil {
		return err
	}
	db.hdr.schemaCookie++
	if err := db.reloadSchema(); err != nil {
		return err
	}
	return db.createUniqueIndexes(name, columns, uniques)
}

func (db *DB) ensureUniqueIndexes(table string) error {
	entry, ok := db.Table(table)
	if !ok {
		return nil
	}
	parsed, err := parseSQL(entry.SQL)
	if err == nil {
		statement, ok := parsed.(*createTableStmt)
		if ok && hasUniqueConstraints(statement) {
			if len(statement.primaryKey) > 0 || hasNonIntegerColumnPrimaryKey(statement.columns) {
				// SQLite also uses autoindexes for non-rowid primary keys;
				// repairing UNIQUE would require maintaining those too.
				return nil
			}
			autoindexes, err := db.autoindexes(table)
			if err != nil {
				return err
			}
			if len(autoindexes) > 0 {
				for _, name := range autoindexes {
					if err := db.dropIndex(name); err != nil {
						return err
					}
				}
				columns := append([]Column(nil), statement.columns...)
				for i := range columns {
					columns[i].Unique = false
				}
				constraints := make([]string, 0)
				for _, constraint := range db.tableConstraints(table) {
					upper := strings.ToUpper(strings.TrimSpace(constraint))
					if strings.HasPrefix(upper, "UNIQUE") || strings.HasPrefix(upper, "CONSTRAINT") && strings.Contains(upper, " UNIQUE") {
						continue
					}
					constraints = append(constraints, constraint)
				}
				if err := db.setTableSQL(table, db.buildTableSQLWithSuffix(table, columns, statement.primaryKey, constraints)); err != nil {
					return err
				}
			}
			return db.createUniqueIndexes(table, statement.columns, statement.uniques)
		}
	}
	columns, err := db.Columns(table)
	if err != nil {
		return err
	}
	return db.createUniqueIndexes(table, columns, nil)
}

func hasNonIntegerColumnPrimaryKey(columns []Column) bool {
	for _, column := range columns {
		if column.PrimaryKey && !isIntegerDecl(column.DeclType) {
			return true
		}
	}
	return false
}

func hasUniqueConstraints(statement *createTableStmt) bool {
	if len(statement.uniques) > 0 {
		return true
	}
	for _, column := range statement.columns {
		if column.Unique {
			return true
		}
	}
	return false
}

func (db *DB) autoindexes(table string) ([]string, error) {
	rows, err := db.schemaRows()
	if err != nil {
		return nil, err
	}
	var names []string
	for _, row := range rows {
		if len(row.values) < 5 {
			continue
		}
		entryType, _ := row.values[0].(string)
		tblName, _ := row.values[2].(string)
		sql, _ := row.values[4].(string)
		if entryType == "index" && tblName == table && sql == "" {
			if name, ok := row.values[1].(string); ok {
				names = append(names, name)
			}
		}
	}
	return names, nil
}

// tableSQL regenerates a table definition, preserving CHECK constraints.
func (db *DB) tableSQL(table string, columns []Column, primaryKey []string) string {
	constraints := db.tableConstraints(table)
	return db.buildTableSQLWithSuffix(table, columns, primaryKey, constraints)
}

func (db *DB) buildTableSQLWithSuffix(table string, columns []Column, primaryKey, constraints []string) string {
	sql := buildTableSQL(table, columns, primaryKey, constraints)
	if db.withoutRowID(table) {
		sql += " WITHOUT ROWID"
	}
	return sql
}

func (db *DB) tableConstraints(table string) []string {
	entry, ok := db.Table(table)
	if !ok {
		return nil
	}
	var out []string
	for _, definition := range tableDefinitions(entry.SQL) {
		upper := strings.ToUpper(strings.TrimSpace(definition))
		switch {
		case strings.HasPrefix(upper, "CHECK"), strings.HasPrefix(upper, "UNIQUE"),
			strings.HasPrefix(upper, "FOREIGN"):
			out = append(out, strings.TrimSpace(definition))
		case strings.HasPrefix(upper, "CONSTRAINT") &&
			(strings.Contains(upper, " CHECK") || strings.Contains(upper, " UNIQUE") || strings.Contains(upper, " FOREIGN")):
			out = append(out, strings.TrimSpace(definition))
		}
	}
	return out
}

func (db *DB) tableChecks(table string) []string {
	entry, ok := db.Table(table)
	if !ok {
		return nil
	}
	checks := append([]string(nil), entry.Checks...)
	if len(checks) == 0 {
		checks = tableChecks(entry.SQL)
	}
	return checks
}

func buildTableSQL(table string, columns []Column, primaryKey, checks []string) string {
	sql := sanitizedCreateTable(table, columns, primaryKey)
	if len(checks) == 0 {
		return sql
	}
	return strings.TrimSuffix(sql, ")") + ", " + strings.Join(checks, ", ") + ")"
}

func tableDefinitions(sql string) []string {
	open := strings.IndexByte(sql, '(')
	if open < 0 {
		return nil
	}
	depth := 0
	closeIndex := -1
	single, double := false, false
	for i := open; i < len(sql); i++ {
		c := sql[i]
		switch {
		case single:
			if c == '\'' {
				single = false
			}
		case double:
			if c == '"' {
				double = false
			}
		case c == '\'':
			single = true
		case c == '"':
			double = true
		case c == '(':
			depth++
		case c == ')':
			depth--
			if depth == 0 {
				closeIndex = i
			}
		}
		if closeIndex >= 0 {
			break
		}
	}
	if closeIndex < 0 {
		return nil
	}
	return splitTopLevel(sql[open+1 : closeIndex])
}

func tableChecks(sql string) []string {
	var checks []string
	for _, definition := range tableDefinitions(sql) {
		upper := strings.ToUpper(strings.TrimSpace(definition))
		if strings.HasPrefix(upper, "CHECK") || strings.HasPrefix(upper, "CONSTRAINT") && strings.Contains(upper, " CHECK") {
			checks = append(checks, strings.TrimSpace(definition))
		}
	}
	return checks
}

func checkConstraintName(definition string) string {
	trimmed := strings.TrimSpace(definition)
	upper := strings.ToUpper(trimmed)
	if !strings.HasPrefix(upper, "CONSTRAINT") {
		return ""
	}
	rest := strings.TrimSpace(trimmed[len("CONSTRAINT"):])
	name, _ := parseIdentifier(rest)
	return name
}

func (db *DB) createUniqueIndexes(table string, columns []Column, uniques [][]string) error {
	seen := make(map[string]bool)
	create := func(name string, group []string) error {
		if len(group) == 0 || seen[name] {
			return nil
		}
		seen[name] = true
		return db.createIndex(table, name, group, true)
	}
	for _, column := range columns {
		if !column.Unique || column.PrimaryKey {
			continue
		}
		group := []string{column.Name}
		if err := create(uniqueIndexName(table, group), group); err != nil {
			return err
		}
	}
	for _, group := range uniques {
		if err := create(uniqueIndexName(table, group), group); err != nil {
			return err
		}
	}
	return nil
}

func uniqueIndexName(table string, columns []string) string {
	return table + "_" + strings.Join(columns, "_") + "_uniq"
}

func sanitizedCreateTable(name string, columns []Column, primaryKey []string) string {
	parts := make([]string, 0, len(columns)+1)
	for _, column := range columns {
		part := quoteIdent(column.Name)
		if declType := strings.TrimSpace(column.DeclType); declType != "" {
			part += " " + declType
		}
		if column.PrimaryKey {
			part += " PRIMARY KEY"
		}
		if column.Unique {
			part += " UNIQUE"
		}
		if column.NotNull {
			part += " NOT NULL"
		}
		if column.DefaultSQL != "" {
			part += " DEFAULT " + column.DefaultSQL
		}
		for _, check := range column.Checks {
			part += " " + check
		}
		if column.Collate != "" {
			part += " COLLATE " + column.Collate
		}
		if column.GeneratedSQL != "" {
			part += " " + column.GeneratedSQL
		}
		if column.References != nil {
			part += " REFERENCES " + quoteIdent(column.References.Table)
			if column.References.Column != "" {
				part += " (" + quoteIdent(column.References.Column) + ")"
			}
			action := column.References.OnDelete
			if action == "" {
				action = "NO ACTION"
			}
			part += " ON DELETE " + action
			if column.References.OnUpdate != "" {
				part += " ON UPDATE " + column.References.OnUpdate
			}
		}
		parts = append(parts, part)
	}
	if len(primaryKey) > 0 {
		quoted := make([]string, len(primaryKey))
		for i, column := range primaryKey {
			quoted[i] = quoteIdent(column)
		}
		parts = append(parts, "PRIMARY KEY ("+strings.Join(quoted, ", ")+")")
	}
	return fmt.Sprintf("CREATE TABLE %s (%s)", quoteIdent(name), strings.Join(parts, ", "))
}

func (db *DB) dropTable(name string, ifExists bool) error {
	table, exists := db.Table(name)
	if !exists {
		if ifExists {
			return nil
		}
		return fmt.Errorf("%w: %s", ErrNoSuchTable, name)
	}
	if db.isFTS5Table(name) {
		if err := db.dropTable(ftsShadowName(name), true); err != nil {
			return err
		}
	}
	schema, err := db.schemaRows()
	if err != nil {
		return err
	}
	kept := make([]tableRow, 0, len(schema))
	for _, row := range schema {
		if len(row.values) >= 3 {
			tblName, _ := row.values[2].(string)
			if tblName == name {
				continue
			}
		}
		kept = append(kept, row)
	}
	pages, err := db.collectTablePages(table.RootPage)
	if err != nil {
		return err
	}
	indexes, err := db.indexesFor(name)
	if err != nil {
		return err
	}
	for _, index := range indexes {
		indexPages, err := db.collectIndexPages(index.Root)
		if err != nil {
			return err
		}
		for page := range indexPages {
			pages[page] = true
		}
	}
	if err := db.rebuildTable(1, kept); err != nil {
		return err
	}
	for page := range pages {
		if err := db.freePage(page); err != nil {
			return err
		}
	}
	db.hdr.schemaCookie++
	return db.reloadSchema()
}

// primaryKeyColumns returns the table-level PRIMARY KEY clause of a table, if
// it declares one outside the column definitions.
func (db *DB) primaryKeyColumns(table string) []string {
	entry, ok := db.Table(table)
	if !ok {
		return nil
	}
	parsed, err := parseSQL(entry.SQL)
	if err != nil {
		return nil
	}
	statement, ok := parsed.(*createTableStmt)
	if !ok {
		return nil
	}
	return append([]string(nil), statement.primaryKey...)
}

func (db *DB) schemaRows() ([]tableRow, error) {
	var rows []tableRow
	err := db.ScanRoot(1, func(rowid int64, values []any) error {
		rows = append(rows, tableRow{rowid: rowid, values: append([]any(nil), values...)})
		return nil
	})
	return rows, err
}

func (db *DB) reloadSchema() error {
	db.mu.Lock()
	db.tables = nil
	db.columns = make(map[string][]Column)
	db.mu.Unlock()
	return db.loadSchema()
}

// tableRoot finds the root page of a table.
func (db *DB) tableRoot(name string) (uint32, error) {
	table, ok := db.Table(name)
	if !ok {
		return 0, fmt.Errorf("%w: %s", ErrNoSuchTable, name)
	}
	return table.RootPage, nil
}

// loadRawRows reads a table without substituting INTEGER PRIMARY KEY values.
func (db *DB) loadRawRows(name string) ([]tableRow, error) {
	table, err := db.tableRoot(name)
	if err != nil {
		return nil, err
	}
	entry, ok := db.Table(name)
	if !ok {
		return nil, fmt.Errorf("%w: no table named %q", ErrInvalidFormat, name)
	}
	var rows []tableRow
	if strings.Contains(strings.ToUpper(entry.SQL), "WITHOUT ROWID") {
		err = db.walkIndexPage(table, func(payload []byte) error {
			values, err := db.decodeRecord(payload)
			if err != nil {
				return err
			}
			rows = append(rows, tableRow{rowid: int64(len(rows) + 1), values: values})
			return nil
		})
		return rows, err
	}
	err = db.ScanRoot(table, func(rowid int64, values []any) error {
		rows = append(rows, tableRow{rowid: rowid, values: values})
		return nil
	})
	return rows, err
}

func findIntPrimaryKey(columns []Column) int {
	for i, column := range columns {
		if column.PrimaryKey && strings.Contains(strings.ToUpper(column.DeclType), "INT") {
			return i
		}
	}
	return -1
}
