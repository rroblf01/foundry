package sqlite

import (
	"slices"
	"strings"

	"github.com/rroblf01/foundry/v3/internal/query"
)

// canStreamSimpleTable reports whether a SELECT can be evaluated row-by-row
// directly from a single table B-tree without materializing every decoded row.
func (e *selectEngine) canStreamSimpleTable(stmt *query.Select) bool {
	if stmt.From.Name == "" || stmt.From.Query != nil || len(stmt.Joins) > 0 || len(e.ctes) > 0 {
		return false
	}
	if e.db.withoutRowID(stmt.From.Name) || e.db.isFTS5Table(stmt.From.Name) {
		return false
	}
	if _, ok := e.db.Table(stmt.From.Name); !ok {
		return false
	}
	// Small tables are served from the decoded rows cache; keep that fast path.
	generation := e.db.p.generation.Load()
	e.db.rowsMu.Lock()
	entry, cached := e.db.rowsCache[stmt.From.Name+"\x00"+stmt.From.Alias]
	e.db.rowsMu.Unlock()
	if cached && entry.generation == generation {
		return false
	}
	for _, column := range stmt.Columns {
		if _, ok := column.Expr.(query.Window); ok {
			return false
		}
	}
	return true
}

func (e *selectEngine) streamTableRows(table query.Table, fn func(evalRow) error) ([]Column, error) {
	columns, err := e.db.Columns(table.Name)
	if err != nil {
		return nil, err
	}
	entry, ok := e.db.Table(table.Name)
	if !ok {
		return nil, errIncrementalFallback
	}
	names := make([]string, len(columns))
	qualified := make([]string, len(columns))
	qualifiedAlias := make([]string, len(columns))
	tableName := lowerKey(table.Name)
	aliasName := lowerKey(table.Alias)
	for i, column := range columns {
		name := lowerKey(column.Name)
		names[i] = name
		qualified[i] = tableName + "." + name
		if table.Alias != "" {
			qualifiedAlias[i] = aliasName + "." + name
		}
	}
	mapCapacity := len(columns) * 2
	if table.Alias != "" {
		mapCapacity += len(columns)
	}
	ipk := findIntPrimaryKey(columns)
	row := newEvalRowWithCapacity(mapCapacity, 3)
	row.tableName = table.Name
	walkErr := e.db.walkPage(entry.RootPage, func(rowid int64, values []any) error {
		if ipk >= 0 && ipk < len(values) && values[ipk] == nil {
			values[ipk] = rowid
		}
		for i := range columns {
			var value any
			if i < len(values) {
				value = values[i]
			}
			row.values[names[i]] = value
			if table.Name != "" {
				row.values[qualified[i]] = value
			}
			if table.Alias != "" {
				row.values[qualifiedAlias[i]] = value
			}
		}
		if table.Name != "" {
			row.rowids[tableName] = rowid
		}
		if table.Alias != "" {
			row.rowids[aliasName] = rowid
		}
		row.rowids["rowid"] = rowid
		return fn(row)
	})
	if walkErr != nil {
		return nil, walkErr
	}
	return columns, nil
}

// tryStreamSelect runs the streaming fast path for simple single-table SELECTs.
// It returns handled=false when the query needs the general evaluator.
func (e *selectEngine) tryStreamSelect(stmt *query.Select) ([][]any, bool, error) {
	if !e.canStreamSimpleTable(stmt) {
		return nil, false, nil
	}
	if len(stmt.GroupBy) > 0 || (len(stmt.GroupingSets) > 0 && len(stmt.GroupBy) == 0) || stmt.Having != nil || hasAggregate(stmt.Columns) {
		if len(stmt.GroupBy) != 0 || len(stmt.GroupingSets) != 0 || stmt.Having != nil || stmt.Distinct || len(stmt.OrderBy) != 0 || len(stmt.Columns) != 1 {
			return nil, false, nil
		}
		fn, ok := aggregateFunc(stmt.Columns[0].Expr)
		if !ok || !strings.EqualFold(fn.Name, "COUNT") || len(fn.Args) != 1 || fn.Distinct {
			return nil, false, nil
		}
		if stmt.Limit != nil && *stmt.Limit <= 0 {
			return nil, true, nil
		}
		_, star := fn.Args[0].(query.Star)
		var count int64
		_, err := e.streamTableRows(stmt.From, func(row evalRow) error {
			if stmt.Where != nil {
				ok, err := e.evalBool(stmt.Where, row)
				if err != nil || !ok {
					return err
				}
			}
			if fn.Filter != nil {
				ok, err := e.evalBool(fn.Filter, row)
				if err != nil || !ok {
					return err
				}
			}
			if star {
				count++
				return nil
			}
			value, err := e.eval(fn.Args[0], row)
			if err != nil {
				return err
			}
			if value != nil {
				count++
			}
			return nil
		})
		if err != nil {
			return nil, true, err
		}
		start := int(stmt.Offset)
		if start < 0 {
			start = 0
		}
		if start > 0 {
			return nil, true, nil
		}
		return [][]any{{count}}, true, nil
	}

	offset := int(stmt.Offset)
	if offset < 0 {
		offset = 0
	}
	if stmt.Limit != nil && *stmt.Limit <= 0 {
		return nil, true, nil
	}
	var entries []selectEntry
	seenDistinct := map[string]struct{}{}
	matched := 0
	_, err := e.streamTableRows(stmt.From, func(row evalRow) error {
		if stmt.Where != nil {
			ok, err := e.evalBool(stmt.Where, row)
			if err != nil || !ok {
				return err
			}
		}
		values := make([]any, len(stmt.Columns))
		for i, column := range stmt.Columns {
			value, err := e.eval(column.Expr, row)
			if err != nil {
				return err
			}
			values[i] = value
		}
		if stmt.Distinct {
			key := valuesKey(values)
			if _, ok := seenDistinct[key]; ok {
				return nil
			}
			seenDistinct[key] = struct{}{}
		}
		order, err := e.orderValues(stmt.OrderBy, row)
		if err != nil {
			return err
		}
		// Without ordering, apply offset/limit while streaming so large result
		// sets with a small page do not need to retain every matching row.
		if len(stmt.OrderBy) == 0 {
			if matched < offset {
				matched++
				return nil
			}
			matched++
			if stmt.Limit != nil && int64(len(entries)) >= *stmt.Limit {
				return nil
			}
		}
		entries = append(entries, selectEntry{values: values, order: order})
		return nil
	})
	if err != nil {
		return nil, true, err
	}
	if stmt.Limit != nil && len(stmt.OrderBy) == 0 && int64(len(entries)) > *stmt.Limit {
		entries = entries[:*stmt.Limit]
	}
	if len(stmt.OrderBy) > 0 {
		if len(stmt.OrderBy) == 1 {
			order := stmt.OrderBy[0]
			slices.SortStableFunc(entries, func(a, b selectEntry) int {
				return compareOrderTerm(order, a.order[0], b.order[0])
			})
		} else {
			slices.SortStableFunc(entries, func(a, b selectEntry) int {
				for k, order := range stmt.OrderBy {
					cmp := compareOrderTerm(order, a.order[k], b.order[k])
					if cmp != 0 {
						return cmp
					}
				}
				return 0
			})
		}
		start := offset
		if start > len(entries) {
			start = len(entries)
		}
		end := len(entries)
		if stmt.Limit != nil {
			limit := int(*stmt.Limit)
			if limit < 0 {
				limit = 0
			}
			if start+limit < end {
				end = start + limit
			}
		}
		entries = entries[start:end]
	}
	out := make([][]any, 0, len(entries))
	for _, entry := range entries {
		out = append(out, entry.values)
	}
	return out, true, nil
}
