package sqlite

import (
	"fmt"
	"strings"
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
	rows, err := db.loadRawRows(table)
	if err != nil {
		return 0, err
	}
	ipk := findIntPrimaryKey(columns)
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
	var lastRowid int64
	for _, tuple := range tuples {
		values := make([]any, len(columns))
		if len(columnNames) == 0 {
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
				values[index] = tuple[i]
			}
		}
		var rowid int64
		if ipk >= 0 {
			if explicit, ok := values[ipk].(int64); ok {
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
		rows = append(rows, tableRow{rowid: rowid, values: values})
	}
	root, err := db.tableRoot(table)
	if err != nil {
		return 0, err
	}
	if err := db.rebuildTable(root, rows); err != nil {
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
	ipk := findIntPrimaryKey(columns)
	for _, set := range sets {
		if set.column == ipk {
			return 0, fmt.Errorf("%w: cannot update INTEGER PRIMARY KEY", ErrConstraint)
		}
	}
	rows, err := db.loadRawRows(table)
	if err != nil {
		return 0, err
	}
	var affected int64
	for i := range rows {
		effective := effectiveValues(rows[i].values, ipk, rows[i].rowid)
		ok, err := where(rows[i].rowid, effective)
		if err != nil {
			return 0, err
		}
		if !ok {
			continue
		}
		rowMap := make(map[string]any, len(columns))
		for index, column := range columns {
			if index < len(effective) {
				rowMap[strings.ToLower(column.Name)] = effective[index]
			}
		}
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
		}
		affected++
	}
	if affected == 0 {
		return 0, nil
	}
	root, err := db.tableRoot(table)
	if err != nil {
		return 0, err
	}
	if err := db.rebuildTable(root, rows); err != nil {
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
	ipk := findIntPrimaryKey(columns)
	rows, err := db.loadRawRows(table)
	if err != nil {
		return 0, err
	}
	kept := make([]tableRow, 0, len(rows))
	var affected int64
	for _, row := range rows {
		effective := effectiveValues(row.values, ipk, row.rowid)
		ok, err := where(row.rowid, effective)
		if err != nil {
			return 0, err
		}
		if ok {
			affected++
			continue
		}
		kept = append(kept, row)
	}
	if affected == 0 {
		return 0, nil
	}
	root, err := db.tableRoot(table)
	if err != nil {
		return 0, err
	}
	if err := db.rebuildTable(root, kept); err != nil {
		return 0, err
	}
	return affected, nil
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
