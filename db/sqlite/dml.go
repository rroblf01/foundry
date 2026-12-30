package sqlite

import (
	"encoding/hex"
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"time"
)

type assignment struct {
	column int
	value  any
	expr   sqlExpr
}

// insertRows appends tuples to a table and returns the last inserted rowid.
func (db *DB) insertRows(table string, columnNames []string, tuples [][]any) (int64, error) {
	columns, err := db.Columns(table)
	if err != nil {
		return 0, err
	}
	if err := db.ensureUniqueIndexes(table); err != nil {
		return 0, err
	}
	ipk := findIntPrimaryKey(columns)
	if lastID, handled, err := db.tryIncrementalInsert(table, columns, ipk, columnNames, tuples); handled || err != nil {
		return lastID, err
	}
	rows, err := db.loadRawRows(table)
	if err != nil {
		return 0, err
	}
	indexByName := make(map[string]int, len(columns))
	for i, column := range columns {
		indexByName[strings.ToLower(column.Name)] = i
	}
	var maxRowid int64
	used := make(map[int64]bool, len(rows)+len(tuples))
	for _, row := range rows {
		used[row.rowid] = true
		if row.rowid > maxRowid {
			maxRowid = row.rowid
		}
	}
	firstNew := len(rows)
	var lastRowid int64
	for _, tuple := range tuples {
		values := make([]any, len(columns))
		provided := make([]bool, len(columns))
		if len(columnNames) == 0 {
			// Without a column list, generated columns take no value.
			if hasGenerated(columns) {
				expanded := make([]any, 0, len(columns))
				next := 0
				for _, column := range columns {
					if column.GeneratedSQL == "" && next < len(tuple) {
						expanded = append(expanded, tuple[next])
						next++
					} else {
						expanded = append(expanded, nil)
					}
				}
				if next != len(tuple) {
					return 0, fmt.Errorf("sqlite: table %s got too many values", table)
				}
				tuple = expanded
			}
			for i := range provided {
				provided[i] = true
			}
			if len(tuple) != len(columns) {
				return 0, fmt.Errorf("sqlite: table %s has %d columns, got %d values", table, len(columns), len(tuple))
			}
			copy(values, tuple)
		} else {
			if len(tuple) != len(columnNames) {
				return 0, fmt.Errorf("sqlite: INSERT lists %d columns but %d values", len(columnNames), len(tuple))
			}
			for i, name := range columnNames {
				index, ok := indexByName[strings.ToLower(name)]
				if !ok {
					return 0, fmt.Errorf("%w: column %s", ErrNoSuchTable, name)
				}
				if columns[index].GeneratedSQL != "" {
					return 0, errGeneratedWrite(table, columns[index].Name)
				}
				values[index] = tuple[i]
				provided[index] = true
			}
		}
		for index, column := range columns {
			if provided[index] || column.DefaultSQL == "" {
				continue
			}
			if value, ok := defaultValueFromSQL(column.DefaultSQL); ok {
				values[index] = value
			}
		}
		var rowid int64
		if ipk >= 0 {
			if explicit, ok := indexID(values[ipk]); ok {
				rowid = explicit
			} else {
				rowid = maxRowid + 1
			}
			values[ipk] = nil
		} else {
			rowid = maxRowid + 1
		}
		if used[rowid] {
			return 0, fmt.Errorf("%w: duplicate rowid %d in %s", ErrConstraint, rowid, table)
		}
		used[rowid] = true
		if rowid > maxRowid {
			maxRowid = rowid
		}
		lastRowid = rowid
		if err := computeGenerated(table, columns, rowid, values); err != nil {
			return 0, err
		}
		effective := effectiveValues(values, ipk, rowid)
		if err := db.validateRowConstraints(table, columns, effective); err != nil {
			return 0, err
		}
		rows = append(rows, tableRow{rowid: rowid, values: values})
	}
	pending := map[string][]tableRow{table: rows}
	for _, row := range rows[firstNew:] {
		if err := db.validateReferencesWithRows(table, columns, row.values, nil, pending); err != nil {
			return 0, err
		}
	}
	if err := db.writeRows(table, rows); err != nil {
		return 0, err
	}
	if err := db.ftsRebuild(table); err != nil {
		return 0, err
	}
	return lastRowid, nil
}

// updateRows applies assignments to every row accepted by where.
func (db *DB) updateRows(table string, sets []assignment, where func(rowid int64, values []any) (bool, error), args []any) (int64, error) {
	columns, err := db.Columns(table)
	if err != nil {
		return 0, err
	}
	if err := db.ensureUniqueIndexes(table); err != nil {
		return 0, err
	}
	if affected, handled, err := db.tryIncrementalUpdate(table, columns, sets, where, args); handled || err != nil {
		return affected, err
	}
	ipk := findIntPrimaryKey(columns)
	for _, set := range sets {
		if set.column >= 0 && set.column < len(columns) && columns[set.column].GeneratedSQL != "" {
			return 0, errGeneratedWrite(table, columns[set.column].Name)
		}
		if set.column == ipk {
			return 0, fmt.Errorf("%w: cannot update INTEGER PRIMARY KEY", ErrConstraint)
		}
	}
	rows, err := db.loadRawRows(table)
	if err != nil {
		return 0, err
	}
	var affected int64
	var updates []parentUpdate
	for i := range rows {
		effective := effectiveValues(rows[i].values, ipk, rows[i].rowid)
		ok, err := where(rows[i].rowid, effective)
		if err != nil {
			return 0, err
		}
		if !ok {
			continue
		}
		oldValues := append([]any(nil), effective...)
		rowMap := make(map[string]any, len(columns))
		for index, column := range columns {
			if index < len(effective) {
				rowMap[strings.ToLower(column.Name)] = effective[index]
			}
		}
		changed := make(map[int]bool, len(sets))
		for _, set := range sets {
			if set.column < 0 || set.column >= len(rows[i].values) {
				continue
			}
			value := set.value
			if set.expr != nil {
				evaluated, err := evalSQLExpr(set.expr, rowMap, args)
				if err != nil {
					return 0, err
				}
				value = evaluated
			}
			rows[i].values[set.column] = value
			changed[set.column] = true
		}
		if err := computeGenerated(table, columns, rows[i].rowid, rows[i].values); err != nil {
			return 0, err
		}
		for index, column := range columns {
			if column.GeneratedSQL != "" {
				changed[index] = true
			}
		}
		if err := db.validateRowConstraints(table, columns, effectiveValues(rows[i].values, ipk, rows[i].rowid)); err != nil {
			return 0, err
		}
		if err := db.validateReferences(table, columns, rows[i].values, changed); err != nil {
			return 0, err
		}
		updates = append(updates, parentUpdate{
			oldValues: oldValues,
			newValues: append([]any(nil), effectiveValues(rows[i].values, ipk, rows[i].rowid)...),
			changed:   changed,
		})
		affected++
	}
	if affected == 0 {
		return 0, nil
	}
	if err := db.cascadeUpdates(table, columns, updates, rows); err != nil {
		return 0, err
	}
	if err := db.writeRows(table, rows); err != nil {
		return 0, err
	}
	if err := db.ftsRebuild(table); err != nil {
		return 0, err
	}
	return affected, nil
}

// deleteRows removes every row accepted by where.
func (db *DB) deleteRows(table string, where func(rowid int64, values []any) (bool, error)) (int64, error) {
	columns, err := db.Columns(table)
	if err != nil {
		return 0, err
	}
	if affected, handled, err := db.tryIncrementalDelete(table, columns, where); handled || err != nil {
		return affected, err
	}
	ipk := findIntPrimaryKey(columns)
	rows, err := db.loadRawRows(table)
	if err != nil {
		return 0, err
	}
	kept := make([]tableRow, 0, len(rows))
	var deleted []tableRow
	var affected int64
	for _, row := range rows {
		effective := effectiveValues(row.values, ipk, row.rowid)
		ok, err := where(row.rowid, effective)
		if err != nil {
			return 0, err
		}
		if ok {
			affected++
			deleted = append(deleted, row)
			continue
		}
		kept = append(kept, row)
	}
	if affected == 0 {
		return 0, nil
	}
	if err := db.applyDeleteReferences(table, columns, deleted, 0); err != nil {
		return 0, err
	}
	// Cascades may have changed this same table (self references); recompute
	// the surviving rows before writing.
	rows, err = db.loadRawRows(table)
	if err != nil {
		return 0, err
	}
	removed := make(map[int64]struct{}, len(deleted))
	for _, row := range deleted {
		removed[row.rowid] = struct{}{}
	}
	kept = kept[:0]
	for _, row := range rows {
		if _, gone := removed[row.rowid]; !gone {
			kept = append(kept, row)
		}
	}
	if err := db.writeRows(table, kept); err != nil {
		return 0, err
	}
	if err := db.ftsRebuild(table); err != nil {
		return 0, err
	}
	return affected, nil
}

// applyDeleteReferences enforces ON DELETE actions for tables referencing
// parent. Cross-table cycles are bounded by a recursion limit.
func (db *DB) applyDeleteReferences(parent string, parentColumns []Column, deleted []tableRow, depth int) error {
	if len(deleted) == 0 {
		return nil
	}
	if depth > 32 {
		return fmt.Errorf("%w: foreign key cascade is too deep", ErrConstraint)
	}
	if err := db.applyDeleteForeignKeys(parent, parentColumns, deleted, depth); err != nil {
		return err
	}
	parentIPK := findIntPrimaryKey(parentColumns)
	deletedRowIDs := make(map[int64]struct{}, len(deleted))
	for _, row := range deleted {
		deletedRowIDs[row.rowid] = struct{}{}
	}
	for _, table := range db.tables {
		columns, err := db.Columns(table.Name)
		if err != nil {
			return err
		}
		for _, column := range columns {
			if column.References == nil || !strings.EqualFold(column.References.Table, parent) {
				continue
			}
			position := findColumn(columns, column.Name)
			if position < 0 {
				continue
			}
			target := column.References.Column
			if target == "" && len(parentColumns) > 0 {
				target = parentColumns[0].Name
			}
			targetPosition := findColumn(parentColumns, target)
			if targetPosition < 0 {
				continue
			}
			keys := make([]any, 0, len(deleted))
			for _, row := range deleted {
				values := effectiveValues(row.values, parentIPK, row.rowid)
				if targetPosition < len(values) {
					keys = append(keys, values[targetPosition])
				}
			}
			rows, err := db.loadRawRows(table.Name)
			if err != nil {
				return err
			}
			var matched []tableRow
			for _, row := range rows {
				if position >= len(row.values) {
					continue
				}
				if _, already := deletedRowIDs[row.rowid]; already && table.Name == parent {
					continue
				}
				value := row.values[position]
				if value == nil {
					continue
				}
				for _, key := range keys {
					if sameKeyValue(value, key) {
						matched = append(matched, row)
						break
					}
				}
			}
			if len(matched) == 0 {
				continue
			}
			action := strings.ToUpper(column.References.OnDelete)
			switch action {
			case "CASCADE":
				cascadeIDs := make([]int64, 0, len(matched))
				for _, row := range matched {
					cascadeIDs = append(cascadeIDs, row.rowid)
				}
				if err := db.deleteRowIDs(table.Name, cascadeIDs, depth+1); err != nil {
					return err
				}
			case "SET NULL", "SET DEFAULT":
				var replacement any
				if action == "SET DEFAULT" {
					value, ok := defaultValueFromSQL(column.DefaultSQL)
					if !ok {
						return fmt.Errorf("%w: ON DELETE SET DEFAULT without a default for %s.%s",
							ErrConstraint, table.Name, column.Name)
					}
					replacement = value
				}
				for i := range rows {
					for _, row := range matched {
						if rows[i].rowid == row.rowid {
							rows[i].values[position] = replacement
						}
					}
				}
				if err := db.writeRows(table.Name, rows); err != nil {
					return err
				}
			case "", "NO ACTION", "RESTRICT":
				return fmt.Errorf("%w: cannot delete %s row referenced by %s.%s",
					ErrConstraint, parent, table.Name, column.Name)
			default:
				return fmt.Errorf("%w: ON DELETE %s", ErrNotSupported, action)
			}
		}
	}
	return nil
}

func (db *DB) deleteRowIDs(table string, ids []int64, depth int) error {
	target := make(map[int64]struct{}, len(ids))
	for _, id := range ids {
		target[id] = struct{}{}
	}
	columns, err := db.Columns(table)
	if err != nil {
		return err
	}
	rows, err := db.loadRawRows(table)
	if err != nil {
		return err
	}
	var deleted []tableRow
	kept := make([]tableRow, 0, len(rows))
	for _, row := range rows {
		if _, hit := target[row.rowid]; hit {
			deleted = append(deleted, row)
			continue
		}
		kept = append(kept, row)
	}
	if len(deleted) == 0 {
		return nil
	}
	if err := db.applyDeleteReferences(table, columns, deleted, depth); err != nil {
		return err
	}
	rows, err = db.loadRawRows(table)
	if err != nil {
		return err
	}
	kept = kept[:0]
	for _, row := range rows {
		if _, gone := target[row.rowid]; !gone {
			kept = append(kept, row)
		}
	}
	root, err := db.tableRoot(table)
	if err != nil {
		return err
	}
	return db.rebuildTable(root, kept)
}

// sameKeyValue compares two stored values, normalizing numeric types.
func defaultValueFromSQL(expression string) (any, bool) {
	expression = strings.TrimSpace(expression)
	for len(expression) >= 2 && expression[0] == '(' && expression[len(expression)-1] == ')' {
		expression = strings.TrimSpace(expression[1 : len(expression)-1])
	}
	switch strings.ToUpper(expression) {
	case "NULL":
		return nil, true
	case "TRUE":
		return int64(1), true
	case "FALSE":
		return int64(0), true
	case "CURRENT_TIMESTAMP":
		return time.Now().UTC().Format("2006-01-02 15:04:05"), true
	case "CURRENT_DATE":
		return time.Now().UTC().Format("2006-01-02"), true
	case "CURRENT_TIME":
		return time.Now().UTC().Format("15:04:05"), true
	}
	if len(expression) >= 2 && expression[0] == '\'' && expression[len(expression)-1] == '\'' {
		return strings.ReplaceAll(expression[1:len(expression)-1], "''", "'"), true
	}
	if number, err := strconv.ParseInt(expression, 10, 64); err == nil {
		return number, true
	}
	if number, err := strconv.ParseFloat(expression, 64); err == nil {
		return number, true
	}
	return nil, false
}

func formatDefaultSQL(value any) string {
	if value == nil {
		return ""
	}
	switch typed := value.(type) {
	case time.Time:
		return "'" + typed.UTC().Format("2006-01-02 15:04:05") + "'"
	case []byte:
		if typed == nil {
			return ""
		}
		return "X'" + hex.EncodeToString(typed) + "'"
	}
	rv := reflect.ValueOf(value)
	switch rv.Kind() {
	case reflect.String:
		return "'" + strings.ReplaceAll(rv.String(), "'", "''") + "'"
	case reflect.Bool:
		if rv.Bool() {
			return "1"
		}
		return "0"
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return strconv.FormatInt(rv.Int(), 10)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return strconv.FormatUint(rv.Uint(), 10)
	case reflect.Float32, reflect.Float64:
		return strconv.FormatFloat(rv.Float(), 'g', -1, 64)
	}
	return fmt.Sprint(value)
}

func sameKeyValue(a, b any) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	if left, ok := normalizeNumber(a); ok {
		if right, ok := normalizeNumber(b); ok {
			return left == right
		}
	}
	switch left := a.(type) {
	case []byte:
		right, ok := b.([]byte)
		return ok && string(left) == string(right)
	}
	return a == b
}

func indexID(value any) (int64, bool) {
	switch typed := value.(type) {
	case int64:
		return typed, true
	case int:
		return int64(typed), true
	case float64:
		return int64(typed), true
	case string:
		parsed, err := strconv.ParseInt(typed, 10, 64)
		return parsed, err == nil
	}
	return 0, false
}

func normalizeNumber(value any) (int64, bool) {
	switch typed := value.(type) {
	case int:
		return int64(typed), true
	case int8:
		return int64(typed), true
	case int16:
		return int64(typed), true
	case int32:
		return int64(typed), true
	case int64:
		return typed, true
	case uint:
		return int64(typed), true
	case uint8:
		return int64(typed), true
	case uint16:
		return int64(typed), true
	case uint32:
		return int64(typed), true
	case uint64:
		return int64(typed), true
	case float64:
		if typed == float64(int64(typed)) {
			return int64(typed), true
		}
	}
	return 0, false
}

// effectiveValues substitutes the rowid for an INTEGER PRIMARY KEY stored as
// NULL, which is how SQLite represents such columns.
func effectiveValues(values []any, ipk int, rowid int64) []any {
	out := append([]any(nil), values...)
	if ipk >= 0 && ipk < len(out) && out[ipk] == nil {
		out[ipk] = rowid
	}
	return out
}

// validateReferences checks that every non-NULL foreign key points at an
// existing parent row. Only the columns in "only" are checked when it is not
// nil.
func (db *DB) validateReferences(table string, columns []Column, values []any, only map[int]bool) error {
	return db.validateReferencesWithRows(table, columns, values, only, nil)
}

func (db *DB) validateReferencesWithRows(table string, columns []Column, values []any, only map[int]bool, pending map[string][]tableRow) error {
	for index, column := range columns {
		if only != nil && !only[index] {
			continue
		}
		if column.References == nil || column.References.Table == "" {
			continue
		}
		if index >= len(values) || values[index] == nil {
			continue
		}
		key := values[index]
		parent, ok := db.Table(column.References.Table)
		if !ok {
			return fmt.Errorf("%w: foreign key target %s does not exist", ErrConstraint, column.References.Table)
		}
		parentColumns, err := db.Columns(parent.Name)
		if err != nil {
			return err
		}
		target := column.References.Column
		if target == "" && len(parentColumns) > 0 {
			target = parentColumns[0].Name
		}
		position := findColumn(parentColumns, target)
		if position < 0 {
			return fmt.Errorf("%w: foreign key target %s.%s does not exist", ErrConstraint, parent.Name, target)
		}
		parentRows, err := db.loadRawRows(parent.Name)
		if pending != nil {
			if rows, ok := pending[parent.Name]; ok {
				parentRows, err = rows, nil
			}
		}
		if err != nil {
			return err
		}
		parentIPK := findIntPrimaryKey(parentColumns)
		found := false
		for _, row := range parentRows {
			var raw any
			if position < len(row.values) {
				raw = row.values[position]
			}
			if raw == nil && position == parentIPK {
				raw = row.rowid
			}
			if sameKeyValue(raw, key) {
				found = true
				break
			}
		}
		if !found {
			return fmt.Errorf("%w: %s.%s references missing %s row %v",
				ErrConstraint, table, column.Name, parent.Name, key)
		}
	}
	return db.validateTableForeignKeys(table, columns, values, only, pending)
}

func (db *DB) validateRowConstraints(table string, columns []Column, values []any) error {
	row := make(map[string]any, len(columns))
	for i, column := range columns {
		var value any
		if i < len(values) {
			value = values[i]
		}
		row[strings.ToLower(column.Name)] = value
		if column.NotNull && value == nil {
			return fmt.Errorf("%w: NOT NULL constraint failed: %s.%s", ErrConstraint, table, column.Name)
		}
	}
	checkDefinitions := make([]string, 0, 2)
	for _, column := range columns {
		if len(column.Checks) > 0 {
			checkDefinitions = append(checkDefinitions, column.Checks...)
		}
	}
	checkDefinitions = append(checkDefinitions, db.tableChecks(table)...)
	for _, definition := range checkDefinitions {
		expression := checkExpression(definition)
		if expression == "" {
			continue
		}
		parsed, err := parseExpressionSQL(expression)
		if err != nil {
			return fmt.Errorf("%w: invalid CHECK constraint on %s: %v", ErrConstraint, table, err)
		}
		result, err := evalSQLExpr(parsed, row, nil)
		if err != nil {
			return fmt.Errorf("%w: CHECK constraint failed on %s: %v", ErrConstraint, table, err)
		}
		if result != nil && !truthy(result) {
			return fmt.Errorf("%w: CHECK constraint failed: %s", ErrConstraint, table)
		}
	}
	return nil
}

func checkExpression(definition string) string {
	upper := asciiUpper(definition)
	index := 0
	for {
		found := strings.Index(upper[index:], "CHECK")
		if found < 0 {
			return ""
		}
		found += index
		if found > 0 {
			prev := upper[found-1]
			if (prev >= 'A' && prev <= 'Z') || (prev >= '0' && prev <= '9') || prev == '_' {
				index = found + len("CHECK")
				continue
			}
		}
		rest := strings.TrimSpace(definition[found+len("CHECK"):])
		if !strings.HasPrefix(rest, "(") {
			index = found + len("CHECK")
			continue
		}
		depth := 0
		single, double := false, false
		for i := 0; i < len(rest); i++ {
			c := rest[i]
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
					return strings.TrimSpace(rest[1:i])
				}
			}
		}
		return ""
	}
}

type parentUpdate struct {
	oldValues []any
	newValues []any
	changed   map[int]bool
}

func (db *DB) cascadeUpdates(table string, parentColumns []Column, updates []parentUpdate, selfRows []tableRow) error {
	if len(updates) == 0 {
		return nil
	}
	if err := db.cascadeForeignKeyUpdates(table, parentColumns, updates, selfRows); err != nil {
		return err
	}
	for _, entry := range db.Tables() {
		childTable := entry.Name
		childColumns, err := db.Columns(childTable)
		if err != nil {
			return err
		}
		var rows []tableRow
		if childTable == table {
			rows = selfRows
		} else {
			rows, err = db.loadRawRows(childTable)
			if err != nil {
				return err
			}
		}
		changedRows := false
		for _, update := range updates {
			for childIndex, column := range childColumns {
				reference := column.References
				if reference == nil || !strings.EqualFold(reference.Table, table) {
					continue
				}
				parentIndex := -1
				if reference.Column != "" {
					parentIndex = findColumn(parentColumns, reference.Column)
				} else {
					for i, parentColumn := range parentColumns {
						if parentColumn.PrimaryKey {
							parentIndex = i
							break
						}
					}
				}
				if parentIndex < 0 || !update.changed[parentIndex] {
					continue
				}
				oldValue := update.oldValues[parentIndex]
				newValue := update.newValues[parentIndex]
				if sameKeyValue(oldValue, newValue) {
					continue
				}
				matched := make(map[int64]bool)
				for _, row := range rows {
					if childIndex < len(row.values) && sameKeyValue(row.values[childIndex], oldValue) {
						matched[row.rowid] = true
					}
				}
				if len(matched) == 0 {
					continue
				}
				action := strings.ToUpper(strings.TrimSpace(reference.OnUpdate))
				var replacement any
				switch action {
				case "CASCADE":
					replacement = newValue
				case "SET NULL":
					replacement = nil
				case "SET DEFAULT":
					value, ok := defaultValueFromSQL(column.DefaultSQL)
					if !ok {
						return fmt.Errorf("%w: ON UPDATE SET DEFAULT without a default for %s.%s",
							ErrConstraint, childTable, column.Name)
					}
					replacement = value
				case "", "NO ACTION", "RESTRICT":
					return fmt.Errorf("%w: cannot update %s row referenced by %s.%s",
						ErrConstraint, table, childTable, column.Name)
				default:
					return fmt.Errorf("%w: ON UPDATE %s", ErrNotSupported, action)
				}
				for i := range rows {
					if matched[rows[i].rowid] {
						rows[i].values[childIndex] = replacement
						changedRows = true
					}
				}
			}
		}
		if changedRows && childTable != table {
			if err := db.writeRows(childTable, rows); err != nil {
				return err
			}
		}
	}
	return nil
}
