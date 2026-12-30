package sqlite

import (
	"errors"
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

type streamedTable struct {
	columns        []Column
	table          query.Table
	tableName      string
	aliasName      string
	names          []string
	qualified      []string
	qualifiedAlias []string
	ipk            int
	row            evalRow
	root           uint32
}

func (e *selectEngine) newStreamedTable(table query.Table) (*streamedTable, error) {
	columns, err := e.db.Columns(table.Name)
	if err != nil {
		return nil, err
	}
	entry, ok := e.db.Table(table.Name)
	if !ok {
		return nil, errIncrementalFallback
	}
	stream := &streamedTable{
		columns:        columns,
		table:          table,
		tableName:      lowerKey(table.Name),
		aliasName:      lowerKey(table.Alias),
		names:          make([]string, len(columns)),
		qualified:      make([]string, len(columns)),
		qualifiedAlias: make([]string, len(columns)),
		ipk:            findIntPrimaryKey(columns),
		root:           entry.RootPage,
	}
	for i, column := range columns {
		name := lowerKey(column.Name)
		stream.names[i] = name
		stream.qualified[i] = stream.tableName + "." + name
		if table.Alias != "" {
			stream.qualifiedAlias[i] = stream.aliasName + "." + name
		}
	}
	mapCapacity := len(columns) * 2
	if table.Alias != "" {
		mapCapacity += len(columns)
	}
	stream.row = newEvalRowWithCapacity(mapCapacity, 3)
	// As in SQL, an alias hides the table name.
	stream.row.tableName = table.Name
	if table.Alias != "" {
		stream.row.tableName = table.Alias
	}
	return stream, nil
}

func (s *streamedTable) fill(rowid int64, values []any) evalRow {
	if s.ipk >= 0 && s.ipk < len(values) && values[s.ipk] == nil {
		values[s.ipk] = rowid
	}
	for i := range s.columns {
		var value any
		if i < len(values) {
			value = values[i]
		}
		s.row.values[s.names[i]] = value
		if s.table.Name != "" && s.table.Alias == "" {
			s.row.values[s.qualified[i]] = value
		}
		if s.table.Alias != "" {
			s.row.values[s.qualifiedAlias[i]] = value
		}
	}
	if s.table.Name != "" && s.table.Alias == "" {
		s.row.rowids[s.tableName] = rowid
	}
	if s.table.Alias != "" {
		s.row.rowids[s.aliasName] = rowid
	}
	s.row.rowids["rowid"] = rowid
	return s.row
}

func (e *selectEngine) streamTableRows(table query.Table, fn func(evalRow) error) ([]Column, error) {
	stream, err := e.newStreamedTable(table)
	if err != nil {
		return nil, err
	}
	walkErr := e.db.walkPage(stream.root, func(rowid int64, values []any) error {
		return fn(stream.fill(rowid, values))
	})
	if walkErr != nil {
		return nil, walkErr
	}
	return stream.columns, nil
}

func (e *selectEngine) streamTableRowsPoint(table query.Table, rowid int64, fn func(evalRow) error) ([]Column, error) {
	stream, err := e.newStreamedTable(table)
	if err != nil {
		return nil, err
	}
	_, effective, found, err := e.db.loadRowValuesByID(table.Name, stream.columns, stream.ipk, rowid)
	if err != nil {
		return nil, err
	}
	if !found {
		return stream.columns, nil
	}
	if err := fn(stream.fill(rowid, effective)); err != nil {
		return nil, err
	}
	return stream.columns, nil
}

func (e *selectEngine) simplePointQueryRowid(table query.Table, where query.Expr) (int64, bool) {
	if where == nil {
		return 0, false
	}
	var cmp query.Cmp
	switch typed := where.(type) {
	case query.Cmp:
		cmp = typed
	case *query.Cmp:
		if typed == nil {
			return 0, false
		}
		cmp = *typed
	default:
		return 0, false
	}
	if cmp.Op != "=" {
		return 0, false
	}
	var column query.Column
	var value query.Value
	if left, ok := cmp.Left.(query.Column); ok {
		column = left
		value, ok = cmp.Right.(query.Value)
		if !ok {
			return 0, false
		}
	} else if left, ok := cmp.Left.(query.Value); ok {
		value = left
		column, ok = cmp.Right.(query.Column)
		if !ok {
			return 0, false
		}
	} else {
		return 0, false
	}
	columns, err := e.db.Columns(table.Name)
	if err != nil {
		return 0, false
	}
	ipk := findIntPrimaryKey(columns)
	if ipk < 0 || !strings.EqualFold(column.Name, columns[ipk].Name) {
		return 0, false
	}
	if column.Table != "" && !strings.EqualFold(column.Table, table.Name) {
		return 0, false
	}
	rowid, ok := indexID(value.V)
	if !ok {
		return 0, false
	}
	return rowid, true
}

var errStopStream = errors.New("sqlite: stop streaming scan")

type streamAggregate struct {
	fn      query.Func
	star    bool
	name    string
	count   int64
	sumI    int64
	sumF    float64
	allInts bool
	best    any
	hasBest bool
	seen    map[string]struct{}
}

func newStreamAggregate(fn query.Func) (*streamAggregate, bool) {
	name := strings.ToUpper(fn.Name)
	switch name {
	case "COUNT", "SUM", "AVG", "MIN", "MAX":
	default:
		return nil, false
	}
	if len(fn.Args) != 1 {
		return nil, false
	}
	star := false
	if _, ok := fn.Args[0].(query.Star); ok {
		star = true
	}
	state := &streamAggregate{fn: fn, star: star, name: name, allInts: true}
	if fn.Distinct {
		state.seen = make(map[string]struct{})
	}
	return state, true
}

func (a *streamAggregate) add(e *selectEngine, row evalRow) error {
	if a.fn.Filter != nil {
		ok, err := e.evalBool(a.fn.Filter, row)
		if err != nil || !ok {
			return err
		}
	}
	if a.star {
		a.count++
		return nil
	}
	value, err := e.eval(a.fn.Args[0], row)
	if err != nil {
		return err
	}
	if value == nil {
		return nil
	}
	if a.fn.Distinct {
		key := valueKey(value)
		if _, ok := a.seen[key]; ok {
			return nil
		}
		a.seen[key] = struct{}{}
	}
	a.count++
	switch a.name {
	case "SUM", "AVG":
		number, ok := numericValue(value)
		if !ok {
			return nil
		}
		if _, isFloat := value.(float64); isFloat {
			a.allInts = false
		}
		a.sumF += number
		a.sumI += int64(number)
	case "MIN", "MAX":
		if !a.hasBest {
			a.best, a.hasBest = value, true
			return nil
		}
		cmp := compareOrder(value, a.best)
		if (a.name == "MIN" && cmp < 0) || (a.name == "MAX" && cmp > 0) {
			a.best = value
		}
	}
	return nil
}

func (a *streamAggregate) result() any {
	switch a.name {
	case "COUNT":
		return a.count
	case "SUM":
		if a.count == 0 {
			return nil
		}
		if a.allInts {
			return a.sumI
		}
		return a.sumF
	case "AVG":
		if a.count == 0 {
			return nil
		}
		return a.sumF / float64(a.count)
	case "MIN", "MAX":
		if !a.hasBest {
			return nil
		}
		return a.best
	}
	return nil
}

// tryStreamSelect runs the streaming fast path for simple single-table SELECTs.
// It returns handled=false when the query needs the general evaluator.
func (e *selectEngine) tryStreamSelect(stmt *query.Select) ([][]any, bool, error) {
	// Ordered result sets need every row in memory for sorting anyway; the
	// general evaluator is faster for that shape. Unordered filters,
	// projections, limits and aggregates still stream without retaining rows.
	if len(stmt.OrderBy) > 0 || !e.canStreamSimpleTable(stmt) {
		return nil, false, nil
	}
	streamRows := func(fn func(evalRow) error) error {
		if rowid, ok := e.simplePointQueryRowid(stmt.From, stmt.Where); ok {
			_, err := e.streamTableRowsPoint(stmt.From, rowid, fn)
			return err
		}
		_, err := e.streamTableRows(stmt.From, fn)
		return err
	}
	if len(stmt.GroupBy) > 0 || (len(stmt.GroupingSets) > 0 && len(stmt.GroupBy) == 0) || stmt.Having != nil || hasAggregate(stmt.Columns) {
		if len(stmt.GroupBy) != 0 || len(stmt.GroupingSets) != 0 || stmt.Having != nil || stmt.Distinct || len(stmt.OrderBy) != 0 || len(stmt.Columns) == 0 {
			return nil, false, nil
		}
		aggregates := make([]*streamAggregate, len(stmt.Columns))
		for i, column := range stmt.Columns {
			fn, ok := aggregateFunc(column.Expr)
			if !ok {
				return nil, false, nil
			}
			state, supported := newStreamAggregate(fn)
			if !supported {
				return nil, false, nil
			}
			aggregates[i] = state
		}
		if stmt.Limit != nil && *stmt.Limit <= 0 {
			return nil, true, nil
		}
		err := streamRows(func(row evalRow) error {
			if stmt.Where != nil {
				ok, err := e.evalBool(stmt.Where, row)
				if err != nil || !ok {
					return err
				}
			}
			for _, state := range aggregates {
				if err := state.add(e, row); err != nil {
					return err
				}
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
		row := make([]any, len(aggregates))
		for i, state := range aggregates {
			row[i] = state.result()
		}
		return [][]any{row}, true, nil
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
	err := streamRows(func(row evalRow) error {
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
		if len(stmt.OrderBy) == 0 && stmt.Limit != nil && int64(len(entries)) >= *stmt.Limit {
			return errStopStream
		}
		return nil
	})
	if err != nil && !errors.Is(err, errStopStream) {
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
