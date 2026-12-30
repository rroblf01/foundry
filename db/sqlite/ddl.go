package sqlite

import (
	"encoding/json"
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
func (db *DB) createTable(name string, columns []Column, primaryKey []string, uniques [][]string, checks []string, ifNotExists, withoutRowID bool) error {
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
	schemaColumns := append([]Column(nil), columns...)
	for i := range schemaColumns {
		// Unique constraints are stored as explicit CREATE UNIQUE INDEX
		// entries below. Leaving inline UNIQUE in the table SQL would make
		// SQLite expect a sqlite_autoindex that this engine does not create.
		schemaColumns[i].Unique = false
	}
	sql := buildTableSQLMode(name, schemaColumns, primaryKey, checks, withoutRowID)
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
	if err := db.createUniqueIndexes(name, columns, uniques); err != nil {
		return err
	}
	if !withoutRowID {
		if pkColumns, rowidAlias := primaryKeyPlan(columns, primaryKey); len(pkColumns) > 0 && !rowidAlias {
			if err := db.createIndex(name, uniqueIndexName(name, pkColumns), pkColumns, true); err != nil {
				return err
			}
		}
	}
	return nil
}

func (db *DB) ensureUniqueIndexes(table string) error {
	entry, ok := db.Table(table)
	if !ok {
		return nil
	}
	parsed, err := parseSQL(entry.SQL)
	if err != nil {
		columns, columnsErr := db.Columns(table)
		if columnsErr != nil {
			return columnsErr
		}
		return db.createUniqueIndexes(table, columns, nil)
	}
	statement, ok := parsed.(*createTableStmt)
	if !ok || statement.virtual || statement.withoutRowID {
		columns, columnsErr := db.Columns(table)
		if columnsErr != nil {
			return columnsErr
		}
		return db.createUniqueIndexes(table, columns, nil)
	}
	columns, err := db.Columns(table)
	if err != nil {
		return err
	}
	pkColumns, rowidAlias := primaryKeyPlan(columns, statement.primaryKey)
	pkNeedsRepair := len(pkColumns) > 0 && !rowidAlias && len(decodePrimaryKeyMarker(entry.SQL)) == 0
	uniqueNeedsRepair := hasUniqueConstraints(statement)
	if !pkNeedsRepair && !uniqueNeedsRepair {
		return db.createUniqueIndexes(table, statement.columns, statement.uniques)
	}
	autoindexes, err := db.autoindexes(table)
	if err != nil {
		return err
	}
	for _, name := range autoindexes {
		if err := db.dropIndex(name); err != nil {
			return err
		}
	}
	if uniqueNeedsRepair || pkNeedsRepair {
		repairColumns := append([]Column(nil), statement.columns...)
		for i := range repairColumns {
			repairColumns[i].Unique = false
		}
		if len(pkColumns) > 0 && !rowidAlias {
			for i := range repairColumns {
				repairColumns[i].PrimaryKey = false
			}
		}
		constraints := db.tableConstraints(table)
		kept := make([]string, 0, len(constraints))
		for _, constraint := range constraints {
			upper := strings.ToUpper(strings.TrimSpace(constraint))
			if strings.HasPrefix(upper, "UNIQUE") ||
				strings.HasPrefix(upper, "CONSTRAINT") && strings.Contains(upper, " UNIQUE") {
				continue
			}
			kept = append(kept, constraint)
		}
		pkArg := statement.primaryKey
		if len(pkColumns) > 0 && !rowidAlias {
			pkArg = pkColumns
		}
		if err := db.setTableSQL(table, db.buildTableSQLWithSuffix(table, repairColumns, pkArg, kept)); err != nil {
			return err
		}
	}
	if err := db.createUniqueIndexes(table, statement.columns, statement.uniques); err != nil {
		return err
	}
	if len(pkColumns) > 0 && !rowidAlias {
		if err := db.createIndex(table, uniqueIndexName(table, pkColumns), pkColumns, true); err != nil {
			return err
		}
	}
	return nil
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
	withoutRowID := db.withoutRowID(table)
	sql := buildTableSQLMode(table, columns, primaryKey, constraints, withoutRowID)
	if withoutRowID {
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
	return buildTableSQLMode(table, columns, primaryKey, checks, false)
}

func buildTableSQLMode(table string, columns []Column, primaryKey, checks []string, withoutRowID bool) string {
	sql, marker := createTableSQLParts(table, columns, primaryKey, withoutRowID)
	if len(checks) > 0 {
		sql = strings.TrimSuffix(sql, ")") + ", " + strings.Join(checks, ", ") + ")"
	}
	if marker != "" {
		sql += " " + marker
	}
	return sql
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

// isKeptTableConstraint reports whether an upper-cased table constraint is one
// the engine enforces from the stored SQL: CHECK and FOREIGN KEY.
func isKeptTableConstraint(upper string) bool {
	if strings.HasPrefix(upper, "CHECK") || strings.HasPrefix(upper, "FOREIGN") {
		return true
	}
	return strings.HasPrefix(upper, "CONSTRAINT") &&
		(strings.Contains(upper, " CHECK") || strings.Contains(upper, " FOREIGN"))
}

func tableChecks(sql string) []string {
	var checks []string
	for _, definition := range tableDefinitions(sql) {
		upper := asciiUpper(strings.TrimSpace(definition))
		if isKeptTableConstraint(upper) {
			checks = append(checks, strings.TrimSpace(definition))
		}
	}
	return checks
}

func checkConstraintName(definition string) string {
	trimmed := strings.TrimSpace(definition)
	upper := asciiUpper(trimmed)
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

const primaryKeyMarkerPrefix = "foundry:PRIMARY KEY="

func sanitizedCreateTableMode(name string, columns []Column, primaryKey []string, withoutRowID bool) string {
	sql, marker := createTableSQLParts(name, columns, primaryKey, withoutRowID)
	if marker != "" {
		sql += " " + marker
	}
	return sql
}

// primaryKeyPlan reports the primary-key columns and whether the key is the
// SQLite rowid alias (a single INTEGER PRIMARY KEY column).
func primaryKeyPlan(columns []Column, primaryKey []string) ([]string, bool) {
	var pkColumns []string
	if len(primaryKey) > 0 {
		pkColumns = append([]string(nil), primaryKey...)
	} else {
		for _, column := range columns {
			if column.PrimaryKey {
				pkColumns = append(pkColumns, column.Name)
			}
		}
	}
	if len(pkColumns) == 0 {
		return nil, false
	}
	if len(pkColumns) == 1 {
		for _, column := range columns {
			if strings.EqualFold(column.Name, pkColumns[0]) {
				return pkColumns, isIntegerDecl(column.DeclType)
			}
		}
	}
	return pkColumns, false
}

func encodePrimaryKeyMarker(columns []string) string {
	data, _ := json.Marshal(columns)
	return "/* " + primaryKeyMarkerPrefix + string(data) + " */"
}

func decodePrimaryKeyMarker(sql string) []string {
	start := strings.Index(sql, "/* "+primaryKeyMarkerPrefix)
	if start < 0 {
		return nil
	}
	start += len("/* " + primaryKeyMarkerPrefix)
	end := strings.Index(sql[start:], "*/")
	if end < 0 {
		return nil
	}
	var columns []string
	if err := json.Unmarshal([]byte(strings.TrimSpace(sql[start:start+end])), &columns); err != nil {
		return nil
	}
	return columns
}

func createTableSQLParts(name string, columns []Column, primaryKey []string, withoutRowID bool) (string, string) {
	schemaColumns := append([]Column(nil), columns...)
	pkArg := append([]string(nil), primaryKey...)
	marker := ""
	if !withoutRowID {
		pkColumns, rowidAlias := primaryKeyPlan(schemaColumns, pkArg)
		if len(pkColumns) > 0 {
			if rowidAlias {
				for i := range schemaColumns {
					schemaColumns[i].PrimaryKey = strings.EqualFold(schemaColumns[i].Name, pkColumns[0])
				}
				pkArg = nil
			} else {
				for i := range schemaColumns {
					schemaColumns[i].PrimaryKey = false
				}
				pkArg = nil
				marker = encodePrimaryKeyMarker(pkColumns)
			}
		}
	}
	parts := make([]string, 0, len(schemaColumns)+1)
	for _, column := range schemaColumns {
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
	if len(pkArg) > 0 {
		quoted := make([]string, len(pkArg))
		for i, column := range pkArg {
			quoted[i] = quoteIdent(column)
		}
		parts = append(parts, "PRIMARY KEY ("+strings.Join(quoted, ", ")+")")
	}
	return fmt.Sprintf("CREATE TABLE %s (%s)", quoteIdent(name), strings.Join(parts, ", ")), marker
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
	if columns := decodePrimaryKeyMarker(entry.SQL); len(columns) > 0 {
		return columns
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
	if strings.Contains(asciiUpper(entry.SQL), "WITHOUT ROWID") {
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
		if column.PrimaryKey && strings.Contains(asciiUpper(column.DeclType), "INT") {
			return i
		}
	}
	return -1
}
