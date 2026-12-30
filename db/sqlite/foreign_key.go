package sqlite

import (
	"context"
	"fmt"
	"strings"
)

// tableForeignKey is a table-level, possibly multi-column, FOREIGN KEY.
type tableForeignKey struct {
	Name       string
	Columns    []string
	Table      string
	RefColumns []string
	OnDelete   string
	OnUpdate   string
}

// parseTableForeignKey reads "[CONSTRAINT n] FOREIGN KEY (a, b) REFERENCES t (x, y) [actions]".
func parseTableForeignKey(definition string) (tableForeignKey, bool) {
	rest := strings.TrimSpace(definition)
	key := tableForeignKey{Name: checkConstraintName(rest)}
	if strings.HasPrefix(asciiUpper(rest), "CONSTRAINT") {
		_, rest = parseIdentifier(strings.TrimSpace(rest[len("CONSTRAINT"):]))
		rest = strings.TrimSpace(rest)
	}
	if !strings.HasPrefix(asciiUpper(rest), "FOREIGN") {
		return key, false
	}
	columns, rest, ok := identifierList(rest)
	if !ok {
		return key, false
	}
	at := strings.Index(asciiUpper(rest), "REFERENCES")
	if at < 0 {
		return key, false
	}
	rest = strings.TrimSpace(rest[at:])
	reference := parseReferenceSQL(rest)
	if reference == nil {
		return key, false
	}
	refColumns, _, ok := identifierList(rest)
	if !ok || len(refColumns) != len(columns) {
		return key, false
	}
	key.Columns, key.RefColumns = columns, refColumns
	key.Table, key.OnDelete, key.OnUpdate = reference.Table, reference.OnDelete, reference.OnUpdate
	return key, true
}

// identifierList parses the first parenthesised list of identifiers.
func identifierList(text string) ([]string, string, bool) {
	open := strings.IndexByte(text, '(')
	if open < 0 {
		return nil, text, false
	}
	end := strings.IndexByte(text[open:], ')')
	if end < 0 {
		return nil, text, false
	}
	var names []string
	for _, part := range strings.Split(text[open+1:open+end], ",") {
		name, _ := parseIdentifier(strings.TrimSpace(part))
		if name == "" {
			return nil, text, false
		}
		names = append(names, name)
	}
	return names, text[open+end+1:], true
}

func (key tableForeignKey) definition() string {
	quoted := func(names []string) string {
		out := make([]string, len(names))
		for i, name := range names {
			out[i] = quoteIdent(name)
		}
		return strings.Join(out, ", ")
	}
	var out string
	if key.Name != "" {
		out = "CONSTRAINT " + quoteIdent(key.Name) + " "
	}
	out += "FOREIGN KEY (" + quoted(key.Columns) + ") REFERENCES " + quoteIdent(key.Table) + " (" + quoted(key.RefColumns) + ")"
	if key.OnDelete != "" && key.OnDelete != "NO ACTION" {
		out += " ON DELETE " + key.OnDelete
	}
	if key.OnUpdate != "" && key.OnUpdate != "NO ACTION" {
		out += " ON UPDATE " + key.OnUpdate
	}
	return out
}

func (db *DB) tableForeignKeys(table string) []tableForeignKey {
	var out []tableForeignKey
	for _, definition := range db.tableChecks(table) {
		if key, ok := parseTableForeignKey(definition); ok {
			out = append(out, key)
		}
	}
	return out
}

// columnPositions returns the index of each name, or false if one is missing.
func columnPositions(columns []Column, names []string) ([]int, bool) {
	out := make([]int, len(names))
	for i, name := range names {
		if out[i] = findColumn(columns, name); out[i] < 0 {
			return nil, false
		}
	}
	return out, true
}

// keyTuple extracts the values at positions; ok is false if any is NULL.
func keyTuple(values []any, positions []int) ([]any, bool) {
	out := make([]any, len(positions))
	for i, position := range positions {
		if position >= len(values) || values[position] == nil {
			return nil, false
		}
		out[i] = values[position]
	}
	return out, true
}

func sameTuple(a, b []any) bool {
	for i := range a {
		if !sameKeyValue(a[i], b[i]) {
			return false
		}
	}
	return true
}

// validateTableForeignKeys checks the multi-column keys of one child row.
func (db *DB) validateTableForeignKeys(table string, columns []Column, values []any, only map[int]bool, pending map[string][]tableRow) error {
	for _, key := range db.tableForeignKeys(table) {
		positions, ok := columnPositions(columns, key.Columns)
		if !ok {
			continue
		}
		if only != nil {
			changed := false
			for _, position := range positions {
				changed = changed || only[position]
			}
			if !changed {
				continue
			}
		}
		// MATCH SIMPLE: a key with any NULL part is not checked.
		wanted, ok := keyTuple(values, positions)
		if !ok {
			continue
		}
		parent, ok := db.Table(key.Table)
		if !ok {
			return fmt.Errorf("%w: foreign key target %s does not exist", ErrConstraint, key.Table)
		}
		parentColumns, err := db.Columns(parent.Name)
		if err != nil {
			return err
		}
		targets, ok := columnPositions(parentColumns, key.RefColumns)
		if !ok {
			return fmt.Errorf("%w: foreign key target columns of %s do not exist", ErrConstraint, parent.Name)
		}
		rows, ok := pending[parent.Name]
		if !ok {
			if rows, err = db.loadRawRows(parent.Name); err != nil {
				return err
			}
		}
		ipk := findIntPrimaryKey(parentColumns)
		found := false
		for _, row := range rows {
			have, complete := keyTuple(effectiveValues(row.values, ipk, row.rowid), targets)
			if complete && sameTuple(have, wanted) {
				found = true
				break
			}
		}
		if !found {
			return fmt.Errorf("%w: %s (%s) references missing %s row %v",
				ErrConstraint, table, strings.Join(key.Columns, ", "), parent.Name, wanted)
		}
	}
	return nil
}

// applyDeleteForeignKeys enforces ON DELETE for multi-column keys.
func (db *DB) applyDeleteForeignKeys(parent string, parentColumns []Column, deleted []tableRow, depth int) error {
	parentIPK := findIntPrimaryKey(parentColumns)
	gone := make(map[int64]bool, len(deleted))
	for _, row := range deleted {
		gone[row.rowid] = true
	}
	for _, table := range db.Tables() {
		for _, key := range db.tableForeignKeys(table.Name) {
			if !strings.EqualFold(key.Table, parent) {
				continue
			}
			columns, err := db.Columns(table.Name)
			if err != nil {
				return err
			}
			positions, ok := columnPositions(columns, key.Columns)
			targets, found := columnPositions(parentColumns, key.RefColumns)
			if !ok || !found {
				continue
			}
			var keys [][]any
			for _, row := range deleted {
				if tuple, complete := keyTuple(effectiveValues(row.values, parentIPK, row.rowid), targets); complete {
					keys = append(keys, tuple)
				}
			}
			rows, err := db.loadRawRows(table.Name)
			if err != nil {
				return err
			}
			ipk := findIntPrimaryKey(columns)
			var matched []int
			for i, row := range rows {
				if gone[row.rowid] && strings.EqualFold(table.Name, parent) {
					continue
				}
				have, complete := keyTuple(effectiveValues(row.values, ipk, row.rowid), positions)
				if !complete {
					continue
				}
				for _, candidate := range keys {
					if sameTuple(have, candidate) {
						matched = append(matched, i)
						break
					}
				}
			}
			if len(matched) == 0 {
				continue
			}
			switch strings.ToUpper(key.OnDelete) {
			case "CASCADE":
				ids := make([]int64, len(matched))
				for i, index := range matched {
					ids[i] = rows[index].rowid
				}
				if err := db.deleteRowIDs(table.Name, ids, depth+1); err != nil {
					return err
				}
			case "SET NULL":
				for _, index := range matched {
					for _, position := range positions {
						rows[index].values[position] = nil
					}
				}
				if err := db.writeRows(table.Name, rows); err != nil {
					return err
				}
			default:
				return fmt.Errorf("%w: cannot delete %s row referenced by %s (%s)",
					ErrConstraint, parent, table.Name, strings.Join(key.Columns, ", "))
			}
		}
	}
	return nil
}

// cascadeForeignKeyUpdates enforces ON UPDATE for multi-column keys. selfRows
// holds the pending rows of the table being updated.
func (db *DB) cascadeForeignKeyUpdates(table string, parentColumns []Column, updates []parentUpdate, selfRows []tableRow) error {
	for _, entry := range db.Tables() {
		for _, key := range db.tableForeignKeys(entry.Name) {
			if !strings.EqualFold(key.Table, table) {
				continue
			}
			columns, err := db.Columns(entry.Name)
			if err != nil {
				return err
			}
			positions, ok := columnPositions(columns, key.Columns)
			targets, found := columnPositions(parentColumns, key.RefColumns)
			if !ok || !found {
				continue
			}
			rows := selfRows
			if entry.Name != table {
				if rows, err = db.loadRawRows(entry.Name); err != nil {
					return err
				}
			}
			changed := false
			for _, update := range updates {
				before, complete := keyTuple(update.oldValues, targets)
				if !complete {
					continue
				}
				after := make([]any, len(targets))
				for i, target := range targets {
					after[i] = update.newValues[target]
				}
				if sameTuple(before, after) {
					continue
				}
				for i := range rows {
					have, complete := keyTuple(rows[i].values, positions)
					if !complete || !sameTuple(have, before) {
						continue
					}
					switch strings.ToUpper(key.OnUpdate) {
					case "CASCADE":
						for j, position := range positions {
							rows[i].values[position] = after[j]
						}
					case "SET NULL":
						for _, position := range positions {
							rows[i].values[position] = nil
						}
					default:
						return fmt.Errorf("%w: cannot update %s key referenced by %s (%s)",
							ErrConstraint, table, entry.Name, strings.Join(key.Columns, ", "))
					}
					changed = true
				}
			}
			if changed && entry.Name != table {
				if err := db.writeRows(entry.Name, rows); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// AddForeignKey adds a multi-column FOREIGN KEY, checking the existing rows.
func (tx *Tx) AddForeignKey(ctx context.Context, table, name string, columns []string, refTable string, refColumns []string, onDelete string) error {
	if tx.done {
		return fmt.Errorf("sqlite: transaction already finished")
	}
	return tx.db.addForeignKey(table, tableForeignKey{
		Name: name, Columns: columns, Table: refTable, RefColumns: refColumns, OnDelete: strings.ToUpper(onDelete),
	})
}

func (db *DB) addForeignKey(table string, key tableForeignKey) error {
	columns, err := db.Columns(table)
	if err != nil {
		return err
	}
	if _, ok := columnPositions(columns, key.Columns); !ok || len(key.Columns) != len(key.RefColumns) {
		return fmt.Errorf("%w: invalid foreign key %s on %s", ErrConstraint, key.Name, table)
	}
	previous := db.tableChecks(table)
	checks := append(append([]string(nil), previous...), key.definition())
	if err := db.setTableSQL(table, db.buildTableSQLWithSuffix(table, columns, db.primaryKeyColumns(table), checks)); err != nil {
		return err
	}
	rows, err := db.loadRawRows(table)
	if err != nil {
		return err
	}
	ipk := findIntPrimaryKey(columns)
	for _, row := range rows {
		if err := db.validateTableForeignKeys(table, columns, effectiveValues(row.values, ipk, row.rowid), nil, nil); err != nil {
			if restore := db.setTableSQL(table, db.buildTableSQLWithSuffix(table, columns, db.primaryKeyColumns(table), previous)); restore != nil {
				return restore
			}
			return err
		}
	}
	return nil
}

// renameForeignKeyColumn rewrites table-level keys after a column is renamed.
func renameForeignKeyColumn(definitions []string, table, from, to string, local bool) ([]string, bool) {
	out := append([]string(nil), definitions...)
	changed := false
	for i, definition := range out {
		key, ok := parseTableForeignKey(definition)
		if !ok {
			continue
		}
		rewritten := false
		rename := func(names []string) {
			for j, name := range names {
				if strings.EqualFold(name, from) {
					names[j], rewritten = to, true
				}
			}
		}
		if local {
			rename(key.Columns)
		}
		if strings.EqualFold(key.Table, table) {
			rename(key.RefColumns)
		}
		if rewritten {
			out[i], changed = key.definition(), true
		}
	}
	return out, changed
}

// rewriteReferencingKeys updates other tables' keys after a column or table of
// the referenced table was renamed.
func (db *DB) rewriteReferencingKeys(skip string, rewrite func(*tableForeignKey) bool) error {
	for _, entry := range db.Tables() {
		if strings.EqualFold(entry.Name, skip) {
			continue
		}
		definitions := append([]string(nil), db.tableChecks(entry.Name)...)
		changed := false
		for i, definition := range definitions {
			if key, ok := parseTableForeignKey(definition); ok && rewrite(&key) {
				definitions[i], changed = key.definition(), true
			}
		}
		if !changed {
			continue
		}
		columns, err := db.Columns(entry.Name)
		if err != nil {
			return err
		}
		if err := db.setTableSQL(entry.Name, db.buildTableSQLWithSuffix(entry.Name, columns, db.primaryKeyColumns(entry.Name), definitions)); err != nil {
			return err
		}
	}
	return nil
}
