package sqlite

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	foundrydb "github.com/rroblf01/foundry/v3/db"
)

// insertOnConflict runs INSERT ... ON CONFLICT row by row.
func (db *DB) insertOnConflict(statement *insertStmt, tuples [][]any) (foundrydb.Result, error) {
	var result foundrydb.Result
	columns, err := db.Columns(statement.table)
	if err != nil {
		return result, err
	}
	position := func(names []string, name string) (int, error) {
		index := slices.IndexFunc(names, func(candidate string) bool { return strings.EqualFold(candidate, name) })
		if index < 0 {
			return 0, fmt.Errorf("sqlite: no such column %s in ON CONFLICT of %s", name, statement.table)
		}
		return index, nil
	}
	names := make([]string, len(columns))
	for i, column := range columns {
		names[i] = column.Name
	}
	inserted := statement.columns
	if len(inserted) == 0 {
		inserted = names
	}
	for _, tuple := range tuples {
		if len(tuple) != len(inserted) {
			return result, fmt.Errorf("sqlite: table %s needs %d values, got %d", statement.table, len(inserted), len(tuple))
		}
		if len(statement.conflict.sets) > 0 {
			affected, err := db.updateConflicting(statement, names, inserted, tuple, position)
			if err != nil {
				return result, err
			}
			if affected > 0 {
				result.RowsAffected += affected
				continue
			}
		}
		// A failed insert may have written indexes already: undo it.
		const point = "foundry_on_conflict"
		if err := db.openSavepoint(point); err != nil {
			return result, err
		}
		savepoint := len(db.savepoints) - 1
		last, err := db.insertRows(statement.table, statement.columns, [][]any{tuple})
		if err != nil {
			if len(statement.conflict.sets) > 0 || !isDuplicate(err) {
				return result, err
			}
			if err := db.rollbackSavepoint(savepoint); err != nil {
				return result, err
			}
		} else {
			result.RowsAffected++
			result.LastInsertID = last
		}
		db.releaseSavepoint(savepoint)
	}
	return result, nil
}

// updateConflicting applies DO UPDATE to the rows matching the conflict target.
func (db *DB) updateConflicting(statement *insertStmt, names, inserted []string, tuple []any,
	position func([]string, string) (int, error)) (int64, error) {
	type match struct {
		column int
		value  any
	}
	matches := make([]match, 0, len(statement.conflict.target))
	for _, target := range statement.conflict.target {
		column, err := position(names, target)
		if err != nil {
			return 0, err
		}
		source, err := position(inserted, target)
		if err != nil || tuple[source] == nil {
			// An omitted or NULL key cannot conflict.
			return 0, nil
		}
		matches = append(matches, match{column: column, value: tuple[source]})
	}
	sets := make([]assignment, 0, len(statement.conflict.sets))
	for _, set := range statement.conflict.sets {
		column, err := position(names, set.column)
		if err != nil {
			return 0, err
		}
		source, err := position(inserted, set.source)
		if err != nil {
			return 0, err
		}
		sets = append(sets, assignment{column: column, value: tuple[source]})
	}
	return db.updateRows(statement.table, sets, func(_ int64, values []any) (bool, error) {
		for _, m := range matches {
			if m.column >= len(values) || values[m.column] == nil || !sameKey(values[m.column], m.value) {
				return false, nil
			}
		}
		return true, nil
	}, nil)
}

func sameKey(stored, given any) bool {
	number := func(value any) (float64, bool) {
		if flag, ok := value.(bool); ok {
			if flag {
				return 1, true
			}
			return 0, true
		}
		if _, ok := value.(string); ok {
			return 0, false
		}
		return numericValue(value)
	}
	if left, ok := number(stored); ok {
		if right, ok := number(given); ok {
			return left == right
		}
	}
	return compareOrder(stored, given) == 0
}

// isDuplicate reports a primary key or unique violation.
func isDuplicate(err error) bool {
	return errors.Is(err, ErrConstraint) &&
		(strings.Contains(err.Error(), "duplicate") || strings.Contains(err.Error(), "UNIQUE"))
}
