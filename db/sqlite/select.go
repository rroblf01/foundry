package sqlite

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"math/rand/v2"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	foundrydb "github.com/rroblf01/foundry/v3/db"
	"github.com/rroblf01/foundry/v3/internal/query"
)

// irRows is a buffered result set produced by the IR executor.
type irRows struct {
	columns []string
	data    [][]any
	pos     int
}

func (r *irRows) Columns() []string { return r.columns }

func (r *irRows) Next() bool {
	if r.pos >= len(r.data) {
		return false
	}
	r.pos++
	return true
}

func (r *irRows) Scan(dest ...any) error {
	if r.pos == 0 || r.pos-1 >= len(r.data) {
		return fmt.Errorf("sqlite: Scan called without Next")
	}
	return foundrydb.Assign(dest, r.data[r.pos-1])
}

func (r *irRows) Err() error   { return nil }
func (r *irRows) Close() error { return nil }

// ScanValues exposes the current row as raw database values. The ORM uses it
// to bypass reflection-heavy generic scanning for common scalar fields.
func (r *irRows) ScanValues() ([]any, bool) {
	if r.pos == 0 || r.pos-1 >= len(r.data) {
		return nil, false
	}
	return r.data[r.pos-1], true
}

// RemainingRows reports how many rows have not been consumed yet.
func (r *irRows) RemainingRows() int {
	if r.pos >= len(r.data) {
		return 0
	}
	return len(r.data) - r.pos
}

// ExecSelect implements query.Executor.
func (db *DB) ExecSelect(ctx context.Context, stmt *query.Select) (foundrydb.Rows, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	db.writeMu.Lock()
	defer db.writeMu.Unlock()
	if err := db.checkOpen(); err != nil {
		return nil, err
	}
	unlock, err := db.lockRead()
	if err != nil {
		return nil, err
	}
	defer unlock()
	data, columns, err := db.execSelect(ctx, stmt)
	if err != nil {
		return nil, err
	}
	return &irRows{columns: columns, data: data}, nil
}

// ExecSelect implements query.Executor for transactions.
func (tx *Tx) ExecSelect(ctx context.Context, stmt *query.Select) (foundrydb.Rows, error) {
	if tx.done {
		return nil, fmt.Errorf("sqlite: transaction already finished")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	data, columns, err := tx.db.execSelect(ctx, stmt)
	if err != nil {
		return nil, err
	}
	return &irRows{columns: columns, data: data}, nil
}

func (db *DB) execSelect(ctx context.Context, stmt *query.Select) ([][]any, []string, error) {
	engine := &selectEngine{db: db, ctx: ctx}
	return engine.run(stmt)
}

// evalRow is a joined row keyed by unqualified and qualified column names.
type evalRow struct {
	values    map[string]any
	rowids    map[string]int64
	tableName string
}

func newEvalRow() evalRow {
	return evalRow{values: make(map[string]any, 4), rowids: make(map[string]int64, 2)}
}

func newEvalRowWithCapacity(values, rowids int) evalRow {
	return evalRow{values: make(map[string]any, values), rowids: make(map[string]int64, rowids)}
}

// lowerKey lowercases ASCII identifiers only when needed; hot lookup paths
// already use lowercase SQL identifiers and avoid allocating a copy.
func lowerKey(key string) string {
	for i := 0; i < len(key); i++ {
		if key[i] >= 'A' && key[i] <= 'Z' {
			return strings.ToLower(key)
		}
	}
	return key
}

func (r evalRow) clone() evalRow {
	out := evalRow{
		values: make(map[string]any, len(r.values)),
		rowids: make(map[string]int64, len(r.rowids)),
	}
	for key, value := range r.values {
		out.values[key] = value
	}
	for key, value := range r.rowids {
		out.rowids[key] = value
	}
	return out
}

func (r evalRow) set(key string, value any) {
	r.values[lowerKey(key)] = value
}

func (r evalRow) get(key string) any {
	return r.values[lowerKey(key)]
}

func (r evalRow) has(key string) bool {
	_, ok := r.values[lowerKey(key)]
	return ok
}

type selectEngine struct {
	db         *DB
	ctx        context.Context
	depth      int
	outer      []evalRow
	ctes       map[string]cteSource
	ftsIndexes map[string]*ftsIndex
	ftsQueries map[string]ftsQuery
	ftsLast    map[string]ftsQuery
}

type cteSource struct {
	columns []string
	rows    [][]any
}

type selectEntry struct {
	values []any
	order  []any
}

func (e *selectEngine) run(stmt *query.Select) ([][]any, []string, error) {
	if e.depth > 20 {
		return nil, nil, fmt.Errorf("%w: subqueries nested too deeply", ErrNotSupported)
	}
	e.depth++
	defer func() { e.depth-- }()

	if len(stmt.SetOps) > 0 {
		base := *stmt
		base.SetOps = nil
		base.OrderBy = nil
		base.Limit = nil
		base.Offset = 0
		left, columns, err := e.run(&base)
		if err != nil {
			return nil, nil, err
		}
		for _, op := range stmt.SetOps {
			if op.Query == nil {
				continue
			}
			right, rightColumns, err := e.run(op.Query)
			if err != nil {
				return nil, nil, err
			}
			if len(rightColumns) != len(columns) {
				return nil, nil, fmt.Errorf("%w: set operation column count %d != %d", ErrInvalidFormat, len(rightColumns), len(columns))
			}
			switch op.Kind {
			case query.SetUnion:
				left = append(left, right...)
				if !op.All {
					left = dedupeRows(left)
				}
			case query.SetIntersection:
				left = intersectRows(left, right)
			case query.SetDifference:
				left = differenceRows(left, right)
			}
		}
		left, err = e.orderLimitResult(columns, left, stmt.OrderBy, stmt.Offset, stmt.Limit)
		if err != nil {
			return nil, nil, err
		}
		return left, columns, nil
	}

	if stmt.Union != nil {
		base := *stmt
		base.Union = nil
		base.OrderBy = nil
		base.Limit = nil
		base.Offset = 0
		left, columns, err := e.run(&base)
		if err != nil {
			return nil, nil, err
		}
		right, rightColumns, err := e.run(stmt.Union)
		if err != nil {
			return nil, nil, err
		}
		if len(rightColumns) != len(columns) {
			return nil, nil, fmt.Errorf("%w: UNION column count %d != %d", ErrInvalidFormat, len(rightColumns), len(columns))
		}
		data := append(left, right...)
		if !stmt.UnionAll {
			seen := make(map[string]bool, len(data))
			unique := data[:0]
			for _, row := range data {
				key := valuesKey(row)
				if seen[key] {
					continue
				}
				seen[key] = true
				unique = append(unique, row)
			}
			data = unique
		}
		data, err = e.orderLimitResult(columns, data, stmt.OrderBy, stmt.Offset, stmt.Limit)
		if err != nil {
			return nil, nil, err
		}
		return data, columns, nil
	}

	if len(stmt.CTEs) > 0 {
		previous := e.ctes
		scope := make(map[string]cteSource, len(previous)+len(stmt.CTEs))
		for name, source := range previous {
			scope[name] = source
		}
		e.ctes = scope
		defer func() { e.ctes = previous }()
		for _, cte := range stmt.CTEs {
			name := strings.ToLower(cte.Name)
			if _, exists := scope[name]; exists {
				return nil, nil, fmt.Errorf("%w: duplicate CTE %s", ErrInvalidFormat, cte.Name)
			}
			data, columns, err := e.runCTE(cte, scope)
			if err != nil {
				return nil, nil, err
			}
			if len(cte.Columns) > 0 {
				if len(cte.Columns) != len(columns) {
					return nil, nil, fmt.Errorf("%w: CTE %s declares %d columns but returns %d",
						ErrInvalidFormat, cte.Name, len(cte.Columns), len(columns))
				}
				columns = append([]string(nil), cte.Columns...)
			}
			scope[name] = cteSource{columns: columns, rows: data}
		}
	}

	columns := make([]string, len(stmt.Columns))
	for i, column := range stmt.Columns {
		columns[i] = columnName(column, i)
	}
	if streamed, handled, err := e.tryStreamSelect(stmt); handled {
		return streamed, columns, err
	}

	sources, err := e.sources(stmt)
	if err != nil {
		return nil, nil, err
	}
	if stmt.Where != nil {
		filtered := make([]evalRow, 0, len(sources))
		for _, row := range sources {
			ok, err := e.evalBool(stmt.Where, row)
			if err != nil {
				return nil, nil, err
			}
			if ok {
				filtered = append(filtered, row)
			}
		}
		sources = filtered
	}

	grouped := len(stmt.GroupBy) > 0 || hasAggregate(stmt.Columns)
	var entries []selectEntry
	if grouped {
		var groups []rowGroup
		var err error
		if len(stmt.GroupingSets) > 0 {
			groups, err = e.groupingSets(sources, stmt.GroupingSets)
		} else {
			groups, err = e.groups(sources, stmt.GroupBy)
		}
		if err != nil {
			return nil, nil, err
		}
		entries = make([]selectEntry, 0, len(groups))
		for _, group := range groups {
			if stmt.Having != nil {
				ok, err := e.evalGroupBool(stmt.Having, group)
				if err != nil {
					return nil, nil, err
				}
				if !ok {
					continue
				}
			}
			values := make([]any, len(stmt.Columns))
			for i, column := range stmt.Columns {
				if _, ok := aggregateFunc(column.Expr); ok {
					values[i], err = e.evalGroup(column.Expr, group)
				} else {
					values[i], err = e.eval(column.Expr, group.rep)
				}
				if err != nil {
					return nil, nil, err
				}
			}
			// Terms may order by an aggregate of the group.
			var order []any
			if len(stmt.OrderBy) > 0 {
				order = make([]any, len(stmt.OrderBy))
				for i, term := range stmt.OrderBy {
					order[i], err = e.evalGroup(term.Expr, group)
					if err != nil {
						return nil, nil, err
					}
				}
			}
			entries = append(entries, selectEntry{values: values, order: order})
		}
	} else {
		windows := make(map[int][]any)
		for i, column := range stmt.Columns {
			if window, ok := column.Expr.(query.Window); ok {
				computed, err := e.windowValues(window, sources)
				if err != nil {
					return nil, nil, err
				}
				windows[i] = computed
			}
		}
		entries = make([]selectEntry, 0, len(sources))
		projected := make([]any, len(sources)*len(stmt.Columns))
		for rowIndex, row := range sources {
			start := rowIndex * len(stmt.Columns)
			values := projected[start : start+len(stmt.Columns) : start+len(stmt.Columns)]
			for i, column := range stmt.Columns {
				if computed, ok := windows[i]; ok {
					values[i] = computed[rowIndex]
					continue
				}
				values[i], err = e.eval(column.Expr, row)
				if err != nil {
					return nil, nil, err
				}
			}
			order, err := e.orderValues(stmt.OrderBy, row)
			if err != nil {
				return nil, nil, err
			}
			entries = append(entries, selectEntry{values: values, order: order})
		}
	}

	if stmt.Distinct {
		seen := make(map[string]struct{}, len(entries))
		unique := entries[:0]
		for _, entry := range entries {
			key := valuesKey(entry.values)
			if _, ok := seen[key]; ok {
				continue
			}
			seen[key] = struct{}{}
			unique = append(unique, entry)
		}
		entries = unique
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
	}

	start := int(stmt.Offset)
	if start < 0 {
		start = 0
	}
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
	out := make([][]any, 0, end-start)
	for _, entry := range entries[start:end] {
		out = append(out, entry.values)
	}
	return out, columns, nil
}

func (e *selectEngine) orderLimitResult(columns []string, rows [][]any, orderBy []query.Order, offset int64, limit *int64) ([][]any, error) {
	if len(orderBy) > 0 {
		entries := make([]selectEntry, 0, len(rows))
		orderTables := make(map[string]bool)
		var collectTables func(query.Expr)
		collectTables = func(expr query.Expr) {
			switch typed := expr.(type) {
			case query.Column:
				if typed.Table != "" {
					orderTables[lowerKey(typed.Table)] = true
				}
			case query.Func:
				for _, arg := range typed.Args {
					collectTables(arg)
				}
			case query.Bin:
				collectTables(typed.Left)
				collectTables(typed.Right)
			case query.Cmp:
				collectTables(typed.Left)
				collectTables(typed.Right)
			}
		}
		for _, order := range orderBy {
			collectTables(order.Expr)
		}
		for _, row := range rows {
			values := newEvalRow()
			for i, column := range columns {
				if i < len(row) {
					values.values[lowerKey(column)] = row[i]
					for table := range orderTables {
						values.values[table+"."+lowerKey(column)] = row[i]
					}
				}
			}
			order, err := e.orderValues(orderBy, values)
			if err != nil {
				return nil, err
			}
			entries = append(entries, selectEntry{values: row, order: order})
		}
		slices.SortStableFunc(entries, func(a, b selectEntry) int {
			for k, order := range orderBy {
				cmp := compareOrderTerm(order, a.order[k], b.order[k])
				if cmp != 0 {
					return cmp
				}
			}
			return 0
		})
		rows = make([][]any, len(entries))
		for i, entry := range entries {
			rows[i] = entry.values
		}
	}
	start := int(offset)
	if start < 0 {
		start = 0
	}
	if start > len(rows) {
		start = len(rows)
	}
	end := len(rows)
	if limit != nil {
		value := int(*limit)
		if value < 0 {
			value = 0
		}
		if start+value < end {
			end = start + value
		}
	}
	return rows[start:end], nil
}

func columnName(column query.SelectColumn, index int) string {
	if column.Alias != "" {
		return column.Alias
	}
	switch expr := column.Expr.(type) {
	case query.Column:
		if expr.Name == "*" {
			return "*"
		}
		return expr.Name
	case query.Func:
		return strings.ToLower(expr.Name)
	}
	return fmt.Sprintf("column%d", index+1)
}

func (e *selectEngine) sources(stmt *query.Select) ([]evalRow, error) {
	var rows []evalRow
	if stmt.From.Name == "" && stmt.From.Query == nil {
		rows = []evalRow{newEvalRow()}
	} else {
		var tableRows []evalRow
		var err error
		if stream, fetched, ok := e.lookupFetch(stmt.From, stmt.Where, len(stmt.Joins) > 0); ok {
			for _, row := range fetched {
				tableRows = append(tableRows, stream.fill(row.rowid, row.values).clone())
			}
		} else {
			tableRows, _, err = e.tableRows(stmt.From)
		}
		if err != nil {
			return nil, err
		}
		rows = tableRows
	}
	for _, join := range stmt.Joins {
		joined, err := e.joinRows(rows, join)
		if err != nil {
			return nil, err
		}
		rows = joined
	}
	return rows, nil
}

func (e *selectEngine) tableRows(table query.Table) ([]evalRow, []Column, error) {
	if table.Query != nil {
		data, names, err := e.run(table.Query)
		if err != nil {
			return nil, nil, err
		}
		return materializeTable(table, names, data), sqliteColumns(names), nil
	}
	if source, ok := e.ctes[strings.ToLower(table.Name)]; ok {
		return materializeTable(table, source.columns, source.rows), sqliteColumns(source.columns), nil
	}
	cacheKey := table.Name + "\x00" + table.Alias
	generation := e.db.p.generation.Load()
	e.db.rowsMu.Lock()
	if cached, ok := e.db.rowsCache[cacheKey]; ok && cached.generation == generation {
		rows := cached.rows
		columns := cached.columns
		e.db.rowsMu.Unlock()
		return rows, columns, nil
	}
	e.db.rowsMu.Unlock()
	columns, err := e.db.Columns(table.Name)
	if err != nil {
		return nil, nil, err
	}
	raw, err := e.db.loadRawRows(table.Name)
	if err != nil {
		return nil, nil, err
	}
	ipk := findIntPrimaryKey(columns)
	rows := make([]evalRow, 0, len(raw))
	// Precompute every key spelling once per query instead of lowercasing and
	// concatenating inside the row loop.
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
	for _, item := range raw {
		values := item.values
		if ipk >= 0 && ipk < len(values) && values[ipk] == nil {
			values[ipk] = item.rowid
		}
		row := newEvalRowWithCapacity(mapCapacity, 3)
		row.tableName = table.Name
		if table.Alias != "" {
			row.tableName = table.Alias
		}
		for i := range columns {
			if i >= len(values) {
				continue
			}
			value := values[i]
			row.values[names[i]] = value
			// As in SQL, an alias hides the table name, so that a correlated
			// reference reaches the outer query on self relations.
			if table.Name != "" && table.Alias == "" {
				row.values[qualified[i]] = value
			}
			if table.Alias != "" {
				row.values[qualifiedAlias[i]] = value
			}
		}
		if table.Name != "" && table.Alias == "" {
			row.rowids[tableName] = item.rowid
		}
		if table.Alias != "" {
			row.rowids[aliasName] = item.rowid
		}
		row.rowids["rowid"] = item.rowid
		rows = append(rows, row)
	}
	// Cache decoded table rows across read queries until any page changes.
	// This keeps memory bounded for large tables while avoiding repeated
	// decoding and map construction for the common small-table case.
	if len(raw) <= 2048 && e.db.p.generation.Load() == generation {
		e.db.rowsMu.Lock()
		if e.db.rowsCache == nil || len(e.db.rowsCache) >= 32 {
			e.db.rowsCache = make(map[string]cachedTableRows)
		}
		e.db.rowsCache[cacheKey] = cachedTableRows{generation: generation, columns: columns, rows: rows}
		e.db.rowsMu.Unlock()
	}
	return rows, columns, nil
}

const maxRecursiveCTEIterations = 1000

func (e *selectEngine) runCTE(cte query.CTE, scope map[string]cteSource) ([][]any, []string, error) {
	if cte.Query.Union == nil {
		return e.run(cte.Query)
	}
	name := strings.ToLower(cte.Name)
	anchor := *cte.Query
	anchor.Union = nil
	anchor.UnionAll = false
	data, columns, err := e.run(&anchor)
	if err != nil {
		return nil, nil, err
	}
	if len(cte.Columns) > 0 {
		if len(cte.Columns) != len(columns) {
			return nil, nil, fmt.Errorf("%w: CTE %s declares %d columns but returns %d",
				ErrInvalidFormat, cte.Name, len(cte.Columns), len(columns))
		}
		columns = append([]string(nil), cte.Columns...)
	}
	all := append([][]any(nil), data...)
	working := data
	seen := make(map[string]bool, len(data))
	for _, row := range data {
		seen[valuesKey(row)] = true
	}
	defer delete(scope, name)
	for iteration := 0; iteration < maxRecursiveCTEIterations && len(working) > 0; iteration++ {
		scope[name] = cteSource{columns: columns, rows: working}
		next, nextColumns, err := e.run(cte.Query.Union)
		if err != nil {
			return nil, nil, err
		}
		if len(nextColumns) != len(columns) {
			return nil, nil, fmt.Errorf("%w: recursive CTE %s column count changed", ErrInvalidFormat, cte.Name)
		}
		if !cte.Query.UnionAll {
			unique := next[:0]
			for _, row := range next {
				key := valuesKey(row)
				if seen[key] {
					continue
				}
				seen[key] = true
				unique = append(unique, row)
			}
			next = unique
		}
		if len(next) == 0 {
			working = nil
			break
		}
		all = append(all, next...)
		working = next
	}
	if len(working) > 0 {
		return nil, nil, fmt.Errorf("%w: recursive CTE %s exceeded %d iterations",
			ErrNotSupported, cte.Name, maxRecursiveCTEIterations)
	}
	return all, columns, nil
}

func sqliteColumns(names []string) []Column {
	columns := make([]Column, len(names))
	for i, name := range names {
		columns[i] = Column{Name: name}
	}
	return columns
}

func materializeTable(table query.Table, names []string, data [][]any) []evalRow {
	rows := make([]evalRow, 0, len(data))
	keys := make([]string, len(names))
	qualified := make([]string, len(names))
	qualifiedAlias := make([]string, len(names))
	tableName := lowerKey(table.Name)
	aliasName := lowerKey(table.Alias)
	mapCapacity := len(names) * 2
	if table.Alias != "" {
		mapCapacity += len(names)
	}
	for i, name := range names {
		key := lowerKey(name)
		keys[i] = key
		qualified[i] = tableName + "." + key
		if table.Alias != "" {
			qualifiedAlias[i] = aliasName + "." + key
		}
	}
	for index, values := range data {
		row := newEvalRowWithCapacity(mapCapacity, 3)
		for i := range names {
			if i >= len(values) {
				continue
			}
			row.values[keys[i]] = values[i]
			if table.Name != "" && table.Alias == "" {
				row.values[qualified[i]] = values[i]
			}
			if table.Alias != "" {
				row.values[qualifiedAlias[i]] = values[i]
			}
		}
		rowid := int64(index + 1)
		if table.Name != "" && table.Alias == "" {
			row.rowids[tableName] = rowid
		}
		if table.Alias != "" {
			row.rowids[aliasName] = rowid
		}
		row.rowids["rowid"] = rowid
		rows = append(rows, row)
	}
	return rows
}

func (e *selectEngine) evalGroupBool(expr query.Expr, group rowGroup) (bool, error) {
	value, err := e.evalGroup(expr, group)
	if err != nil {
		return false, err
	}
	return truthy(value), nil
}

func (e *selectEngine) evalGroup(expr query.Expr, group rowGroup) (any, error) {
	if _, ok := aggregateFunc(expr); ok {
		fn, _ := aggregateFunc(expr)
		return e.aggregate(fn, group.rows)
	}
	switch typed := expr.(type) {
	case query.And:
		var result any = true
		for _, item := range typed.Exprs {
			value, err := e.evalGroup(item, group)
			if err != nil {
				return nil, err
			}
			result = sqlAnd(result, value)
			if result != nil && !truthy(result) {
				return false, nil
			}
		}
		return result, nil
	case query.Or:
		var result any = false
		for _, item := range typed.Exprs {
			value, err := e.evalGroup(item, group)
			if err != nil {
				return nil, err
			}
			result = sqlOr(result, value)
			if result != nil && truthy(result) {
				return true, nil
			}
		}
		return result, nil
	case query.Not:
		value, err := e.evalGroup(typed.Expr, group)
		if err != nil {
			return nil, err
		}
		return sqlNot(value), nil
	case query.Cmp:
		left, err := e.evalGroup(typed.Left, group)
		if err != nil {
			return nil, err
		}
		right, err := e.evalGroup(typed.Right, group)
		if err != nil {
			return nil, err
		}
		return compareSQL(typed.Op, left, right)
	case query.In:
		value, err := e.evalGroup(typed.Expr, group)
		if err != nil {
			return nil, err
		}
		// Evaluated as the OR of its comparisons, so NULL stays unknown.
		var found any = false
		for _, candidate := range typed.Values {
			other, err := e.evalGroup(candidate, group)
			if err != nil {
				return nil, err
			}
			equal, err := compareSQL("=", value, other)
			if err != nil {
				return nil, err
			}
			found = sqlOr(found, equal)
		}
		if typed.Not {
			return sqlNot(found), nil
		}
		return found, nil
	case query.IsNull:
		value, err := e.evalGroup(typed.Expr, group)
		if err != nil {
			return nil, err
		}
		if typed.Not {
			return value != nil, nil
		}
		return value == nil, nil
	case query.Between:
		value, err := e.evalGroup(typed.Expr, group)
		if err != nil {
			return nil, err
		}
		low, err := e.evalGroup(typed.Low, group)
		if err != nil {
			return nil, err
		}
		high, err := e.evalGroup(typed.High, group)
		if err != nil {
			return nil, err
		}
		atLeast, _ := compareSQL(">=", value, low)
		atMost, _ := compareSQL("<=", value, high)
		inside := sqlAnd(atLeast, atMost)
		if typed.Not {
			return sqlNot(inside), nil
		}
		return inside, nil
	case query.Bin:
		left, err := e.evalGroup(typed.Left, group)
		if err != nil {
			return nil, err
		}
		right, err := e.evalGroup(typed.Right, group)
		if err != nil {
			return nil, err
		}
		return arithmetic(typed.Op, left, right)
	case query.Func:
		args := make([]any, len(typed.Args))
		for i, arg := range typed.Args {
			value, err := e.evalGroup(arg, group)
			if err != nil {
				return nil, err
			}
			args[i] = value
		}
		return scalarFuncValues(strings.ToUpper(typed.Name), args)
	default:
		return e.eval(expr, group.rep)
	}
}

func (e *selectEngine) joinRows(left []evalRow, join query.Join) ([]evalRow, error) {
	right, columns, err := e.joinedTableRows(left, join)
	if err != nil {
		return nil, err
	}
	joinType := join.Type
	if joinType == "" {
		joinType = query.InnerJoin
	}
	var out []evalRow
	var buckets map[any][]evalRow
	var leftColumn query.Column
	if probe, column, ok := hashJoinColumns(join.On, join.Table); ok && len(left) > 1 {
		if hashed, ok := e.hashJoinRows(right, column); ok {
			leftColumn, buckets = probe, hashed
		}
	}
	for _, leftRow := range left {
		matched := false
		candidates := right
		if buckets != nil {
			value, err := e.eval(leftColumn, leftRow)
			if err != nil {
				return nil, err
			}
			if key, ok := joinKey(value); ok {
				candidates = buckets[key]
			} else if value == nil {
				candidates = nil
			}
		}
		for _, rightRow := range candidates {
			combined := mergeRows(leftRow, rightRow)
			if join.On != nil {
				ok, err := e.evalBool(join.On, combined)
				if err != nil {
					return nil, err
				}
				if !ok {
					continue
				}
			}
			out = append(out, combined)
			matched = true
		}
		if !matched && joinType == query.LeftJoin {
			out = append(out, mergeRows(leftRow, emptyJoinRow(join.Table, columns)))
		}
	}
	return out, nil
}

func mergeRows(left, right evalRow) evalRow {
	out := left.clone()
	for key, value := range right.values {
		if _, exists := out.values[key]; !exists || strings.Contains(key, ".") {
			out.values[key] = value
		}
	}
	for key, value := range right.rowids {
		if _, exists := out.rowids[key]; !exists || strings.Contains(key, ".") {
			out.rowids[key] = value
		}
	}
	return out
}

func emptyJoinRow(table query.Table, columns []Column) evalRow {
	row := newEvalRow()
	for _, column := range columns {
		name := strings.ToLower(column.Name)
		if table.Alias != "" {
			row.set(table.Alias+"."+name, nil)
		} else {
			row.set(table.Name+"."+name, nil)
		}
	}
	return row
}

type rowGroup struct {
	rows []evalRow
	rep  evalRow
	key  string
}

func (e *selectEngine) groupingSets(rows []evalRow, sets [][]query.Expr) ([]rowGroup, error) {
	var out []rowGroup
	for _, set := range sets {
		index := make(map[string]int)
		for _, row := range rows {
			keys := make([]string, len(set))
			for i, expr := range set {
				value, err := e.eval(expr, row)
				if err != nil {
					return nil, err
				}
				keys[i] = valueKey(value)
			}
			key := strings.Join(keys, "|")
			position, ok := index[key]
			if !ok {
				position = len(out)
				index[key] = position
				out = append(out, rowGroup{rep: maskRowForSet(row, set), key: key})
			}
			out[position].rows = append(out[position].rows, row)
		}
		if len(set) == 0 && len(rows) == 0 {
			out = append(out, rowGroup{rep: newEvalRow(), key: ""})
		}
	}
	return out, nil
}

func maskRowForSet(row evalRow, by []query.Expr) evalRow {
	// A qualified column keeps only itself: joined tables may share names.
	qualified := make(map[string]bool, len(by))
	bare := make(map[string]bool, len(by))
	unqualified := make(map[string]bool)
	for _, expr := range by {
		column, ok := expr.(query.Column)
		if !ok {
			continue
		}
		name := strings.ToLower(column.Name)
		bare[name] = true
		if column.Table == "" {
			unqualified[name] = true
		} else {
			qualified[strings.ToLower(column.Table)+"."+name] = true
		}
	}
	out := row.clone()
	for key := range out.values {
		index := strings.LastIndexByte(key, '.')
		keep := bare[key]
		if index >= 0 {
			keep = qualified[key] || unqualified[key[index+1:]]
		}
		if !keep {
			out.values[key] = nil
		}
	}
	return out
}

func (e *selectEngine) groups(rows []evalRow, by []query.Expr) ([]rowGroup, error) {
	if len(by) == 0 {
		return []rowGroup{{rows: rows, rep: newEvalRow()}}, nil
	}
	index := make(map[string]int)
	var groups []rowGroup
	for _, row := range rows {
		keys := make([]string, len(by))
		for i, expr := range by {
			value, err := e.eval(expr, row)
			if err != nil {
				return nil, err
			}
			keys[i] = valueKey(value)
		}
		key := strings.Join(keys, "|")
		position, ok := index[key]
		if !ok {
			position = len(groups)
			index[key] = position
			groups = append(groups, rowGroup{rep: row, key: key})
		}
		groups[position].rows = append(groups[position].rows, row)
	}
	return groups, nil
}

func hasAggregate(columns []query.SelectColumn) bool {
	for _, column := range columns {
		if _, ok := aggregateFunc(column.Expr); ok {
			return true
		}
	}
	return false
}

func aggregateFunc(expr query.Expr) (query.Func, bool) {
	fn, ok := expr.(query.Func)
	if !ok {
		return query.Func{}, false
	}
	switch strings.ToUpper(fn.Name) {
	case "COUNT", "SUM", "AVG", "MIN", "MAX",
		"STDDEV", "STDDEV_POP", "STDDEV_SAMP",
		"VARIANCE", "VAR_POP", "VAR_SAMP",
		"BOOL_AND", "BOOL_OR", "EVERY", "BIT_AND", "BIT_OR",
		"PERCENTILE_CONT", "PERCENTILE_DISC", "MODE":
		return fn, true
	}
	return query.Func{}, false
}

func (e *selectEngine) filterRow(fn query.Func, row evalRow) (bool, error) {
	if fn.Filter == nil {
		return true, nil
	}
	return e.evalBool(fn.Filter, row)
}

func (e *selectEngine) aggregate(fn query.Func, rows []evalRow) (any, error) {
	name := strings.ToUpper(fn.Name)
	if name == "MODE" {
		if len(fn.Args) != 1 {
			return nil, fmt.Errorf("%w: aggregate MODE needs a value", ErrNotSupported)
		}
		counts := make(map[float64]int)
		var values []float64
		for _, row := range rows {
			ok, err := e.filterRow(fn, row)
			if err != nil {
				return nil, err
			}
			if !ok {
				continue
			}
			value, err := e.eval(fn.Args[0], row)
			if err != nil {
				return nil, err
			}
			number, ok := numericValue(value)
			if !ok {
				continue
			}
			if counts[number] == 0 {
				values = append(values, number)
			}
			counts[number]++
		}
		if len(values) == 0 {
			return nil, nil
		}
		sort.Float64s(values)
		best := values[0]
		for _, value := range values[1:] {
			if counts[value] > counts[best] {
				best = value
			}
		}
		return best, nil
	}
	if name == "PERCENTILE_CONT" || name == "PERCENTILE_DISC" {
		if len(fn.Args) != 2 {
			return nil, fmt.Errorf("%w: aggregate %s needs a fraction and a value", ErrNotSupported, name)
		}
		fraction := 0.5
		if len(rows) > 0 {
			if value, err := e.eval(fn.Args[0], rows[0]); err == nil {
				if number, ok := numericValue(value); ok {
					fraction = number
				}
			}
		}
		values := make([]float64, 0, len(rows))
		for _, row := range rows {
			ok, err := e.filterRow(fn, row)
			if err != nil {
				return nil, err
			}
			if !ok {
				continue
			}
			value, err := e.eval(fn.Args[1], row)
			if err != nil {
				return nil, err
			}
			if number, ok := numericValue(value); ok {
				values = append(values, number)
			}
		}
		return percentileValue(name, fraction, values), nil
	}
	if name == "COUNT" && len(fn.Args) == 1 {
		if _, ok := fn.Args[0].(query.Star); ok {
			if fn.Filter == nil {
				return int64(len(rows)), nil
			}
			var count int64
			for _, row := range rows {
				ok, err := e.filterRow(fn, row)
				if err != nil {
					return nil, err
				}
				if ok {
					count++
				}
			}
			return count, nil
		}
	}
	if len(fn.Args) != 1 {
		return nil, fmt.Errorf("%w: aggregate %s needs one column", ErrNotSupported, name)
	}
	var (
		seen    = make(map[string]struct{})
		count   int64
		sumI    int64
		sumF    float64
		allInts = true
		best    any
		hasBest bool
		numbers []float64
		bools   []bool
		bitInt  int64
		hasBit  bool
	)
	for _, row := range rows {
		ok, err := e.filterRow(fn, row)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		value, err := e.eval(fn.Args[0], row)
		if err != nil {
			return nil, err
		}
		if value == nil {
			continue
		}
		if fn.Distinct {
			key := valueKey(value)
			if _, ok := seen[key]; ok {
				continue
			}
			seen[key] = struct{}{}
		}
		count++
		switch name {
		case "SUM", "AVG":
			number, ok := numericValue(value)
			if !ok {
				continue
			}
			if _, isFloat := value.(float64); isFloat {
				allInts = false
			}
			sumF += number
			sumI += int64(number)
		case "STDDEV", "STDDEV_POP", "STDDEV_SAMP", "VARIANCE", "VAR_POP", "VAR_SAMP":
			number, ok := numericValue(value)
			if !ok {
				continue
			}
			numbers = append(numbers, number)
		case "BOOL_AND", "BOOL_OR", "EVERY":
			bools = append(bools, truthy(value))
		case "BIT_AND", "BIT_OR":
			number, ok := numericValue(value)
			if !ok {
				continue
			}
			current := int64(number)
			if !hasBit {
				bitInt = current
				hasBit = true
			} else if name == "BIT_AND" {
				bitInt &= current
			} else {
				bitInt |= current
			}
		case "MIN", "MAX":
			if !hasBest {
				best, hasBest = value, true
				continue
			}
			cmp := compareOrder(value, best)
			if (name == "MIN" && cmp < 0) || (name == "MAX" && cmp > 0) {
				best = value
			}
		}
	}
	switch name {
	case "COUNT":
		return count, nil
	case "SUM":
		if count == 0 {
			return nil, nil
		}
		if allInts {
			return sumI, nil
		}
		return sumF, nil
	case "AVG":
		if count == 0 {
			return nil, nil
		}
		return sumF / float64(count), nil
	case "MIN", "MAX":
		if !hasBest {
			return nil, nil
		}
		return best, nil
	case "STDDEV", "STDDEV_POP", "STDDEV_SAMP", "VARIANCE", "VAR_POP", "VAR_SAMP":
		return statistic(name, numbers), nil
	case "BOOL_AND", "EVERY":
		if len(bools) == 0 {
			return nil, nil
		}
		for _, value := range bools {
			if !value {
				return false, nil
			}
		}
		return true, nil
	case "BOOL_OR":
		if len(bools) == 0 {
			return nil, nil
		}
		for _, value := range bools {
			if value {
				return true, nil
			}
		}
		return false, nil
	case "BIT_AND", "BIT_OR":
		if !hasBit {
			return nil, nil
		}
		return bitInt, nil
	}
	return nil, fmt.Errorf("%w: aggregate %s", ErrNotSupported, name)
}

func percentileValue(name string, fraction float64, values []float64) any {
	if len(values) == 0 {
		return nil
	}
	sort.Float64s(values)
	if fraction < 0 {
		fraction = 0
	}
	if fraction > 1 {
		fraction = 1
	}
	if name == "PERCENTILE_DISC" {
		index := int(math.Ceil(fraction*float64(len(values)))) - 1
		if index < 0 {
			index = 0
		}
		if index >= len(values) {
			index = len(values) - 1
		}
		return values[index]
	}
	position := fraction * float64(len(values)-1)
	lower := int(math.Floor(position))
	upper := int(math.Ceil(position))
	if lower < 0 {
		lower = 0
	}
	if upper >= len(values) {
		upper = len(values) - 1
	}
	if lower == upper {
		return values[lower]
	}
	weight := position - float64(lower)
	return values[lower] + (values[upper]-values[lower])*weight
}

func statistic(name string, values []float64) any {
	if len(values) == 0 {
		return nil
	}
	mean := 0.0
	for _, value := range values {
		mean += value
	}
	mean /= float64(len(values))
	sum := 0.0
	for _, value := range values {
		delta := value - mean
		sum += delta * delta
	}
	switch name {
	case "VAR_POP":
		return sum / float64(len(values))
	case "STDDEV_POP":
		return math.Sqrt(sum / float64(len(values)))
	case "VAR_SAMP", "VARIANCE":
		if len(values) < 2 {
			return nil
		}
		return sum / float64(len(values)-1)
	case "STDDEV_SAMP", "STDDEV":
		if len(values) < 2 {
			return nil
		}
		return math.Sqrt(sum / float64(len(values)-1))
	}
	return nil
}

func (e *selectEngine) orderValues(orders []query.Order, row evalRow) ([]any, error) {
	if len(orders) == 0 {
		return nil, nil
	}
	values := make([]any, len(orders))
	for i, order := range orders {
		value, err := e.eval(order.Expr, row)
		if err != nil {
			return nil, err
		}
		values[i] = value
	}
	return values, nil
}

func (e *selectEngine) evalBool(expr query.Expr, row evalRow) (bool, error) {
	value, err := e.eval(expr, row)
	if err != nil {
		return false, err
	}
	return truthy(value), nil
}

func (e *selectEngine) eval(expr query.Expr, row evalRow) (any, error) {
	switch typed := expr.(type) {
	case nil:
		return nil, nil
	case query.OuterColumn:
		for i := len(e.outer) - 1; i >= 0; i-- {
			if e.outer[i].has(typed.Name) {
				return e.outer[i].get(typed.Name), nil
			}
		}
		return nil, nil
	case query.Column:
		name := lowerKey(typed.Name)
		if name == "rowid" {
			if typed.Table != "" {
				if value, ok := row.rowids[lowerKey(typed.Table)]; ok {
					return value, nil
				}
			}
			if value, ok := row.rowids["rowid"]; ok {
				return value, nil
			}
		}
		if typed.Table == "" || (row.tableName != "" && typed.Table == row.tableName) {
			if value, ok := row.values[name]; ok {
				return value, nil
			}
		}
		key := name
		if typed.Table != "" {
			key = lowerKey(typed.Table) + "." + name
		}
		if value, ok := row.values[key]; ok {
			return value, nil
		}
		unqualified := ""
		if typed.Table != "" {
			unqualified = name
		}
		for i := len(e.outer) - 1; i >= 0; i-- {
			if value, ok := e.outer[i].values[key]; ok {
				return value, nil
			}
			if unqualified != "" {
				if value, ok := e.outer[i].values[unqualified]; ok {
					return value, nil
				}
			}
		}
		return nil, nil
	case query.Value:
		if blob, ok := spatialiteParamValue(typed.V); ok {
			return blob, nil
		}
		return plainArgs([]any{typed.V})[0], nil
	case query.Star:
		return nil, fmt.Errorf("%w: star outside an aggregate", ErrNotSupported)
	case query.Bin:
		left, err := e.eval(typed.Left, row)
		if err != nil {
			return nil, err
		}
		right, err := e.eval(typed.Right, row)
		if err != nil {
			return nil, err
		}
		return arithmetic(typed.Op, left, right)
	case query.Not:
		value, err := e.eval(typed.Expr, row)
		if err != nil {
			return nil, err
		}
		return sqlNot(value), nil
	case query.And:
		var result any = true
		for _, item := range typed.Exprs {
			value, err := e.eval(item, row)
			if err != nil {
				return nil, err
			}
			result = sqlAnd(result, value)
			if result != nil && !truthy(result) {
				return false, nil
			}
		}
		return result, nil
	case query.Or:
		var result any = false
		for _, item := range typed.Exprs {
			value, err := e.eval(item, row)
			if err != nil {
				return nil, err
			}
			result = sqlOr(result, value)
			if result != nil && truthy(result) {
				return true, nil
			}
		}
		return result, nil
	case query.Cmp:
		left, err := e.eval(typed.Left, row)
		if err != nil {
			return nil, err
		}
		right, err := e.eval(typed.Right, row)
		if err != nil {
			return nil, err
		}
		return compareSQL(typed.Op, left, right)
	case query.IsNull:
		value, err := e.eval(typed.Expr, row)
		if err != nil {
			return nil, err
		}
		if typed.Not {
			return value != nil, nil
		}
		return value == nil, nil
	case query.In:
		value, err := e.eval(typed.Expr, row)
		if err != nil {
			return nil, err
		}
		if value == nil {
			return nil, nil
		}
		matched := false
		unknown := false
		for _, item := range typed.Values {
			other, err := e.eval(item, row)
			if err != nil {
				return nil, err
			}
			if other == nil {
				unknown = true
				continue
			}
			if equalValues(value, other) {
				matched = true
				break
			}
		}
		if matched {
			return !typed.Not, nil
		}
		if unknown {
			return nil, nil
		}
		return typed.Not, nil
	case query.InSubquery:
		if typed.Query == nil {
			return nil, fmt.Errorf("%w: empty subquery", ErrNotSupported)
		}
		value, err := e.eval(typed.Expr, row)
		if err != nil {
			return nil, err
		}
		if value == nil {
			return nil, nil
		}
		data, _, err := e.run(typed.Query)
		if err != nil {
			return nil, err
		}
		matched := false
		unknown := false
		for _, result := range data {
			if len(result) == 0 {
				continue
			}
			if result[0] == nil {
				unknown = true
				continue
			}
			if equalValues(value, result[0]) {
				matched = true
				break
			}
		}
		if matched {
			return !typed.Not, nil
		}
		if unknown {
			return nil, nil
		}
		return typed.Not, nil
	case query.Between:
		value, err := e.eval(typed.Expr, row)
		if err != nil {
			return nil, err
		}
		low, err := e.eval(typed.Low, row)
		if err != nil {
			return nil, err
		}
		high, err := e.eval(typed.High, row)
		if err != nil {
			return nil, err
		}
		atLeast, _ := compareSQL(">=", value, low)
		atMost, _ := compareSQL("<=", value, high)
		inside := sqlAnd(atLeast, atMost)
		if typed.Not {
			return sqlNot(inside), nil
		}
		return inside, nil
	case query.Match:
		return e.evalMatch(typed, row)
	case query.Like:
		value, err := e.eval(typed.Expr, row)
		if err != nil {
			return nil, err
		}
		pattern, err := e.eval(typed.Pattern, row)
		if err != nil {
			return nil, err
		}
		if value == nil || pattern == nil {
			return nil, nil
		}
		text, ok1 := value.(string)
		pat, ok2 := pattern.(string)
		if !ok1 || !ok2 {
			if typed.Not {
				return true, nil
			}
			return false, nil
		}
		escape := rune(0)
		if typed.Escape != "" {
			escape = []rune(typed.Escape)[0]
		}
		matched := likeMatchEscape(text, pat, escape)
		if typed.Not {
			return !matched, nil
		}
		return matched, nil
	case query.Extract:
		value, err := e.eval(typed.Expr, row)
		if err != nil {
			return nil, err
		}
		return extractPart(typed.Part, value)
	case query.JSONExtract:
		value, err := e.eval(typed.Expr, row)
		if err != nil {
			return nil, err
		}
		return jsonExtractValue(value, typed.Path)
	case query.Cast:
		value, err := e.eval(typed.Expr, row)
		if err != nil {
			return nil, err
		}
		return castValue(typed.Type, value), nil
	case query.Random:
		return rand.Int64(), nil
	case query.Func:
		return e.scalarFunc(typed, row)
	case query.DateAdd:
		value, err := e.eval(typed.Expr, row)
		if err != nil {
			return nil, err
		}
		stamp, ok := timeValue(value)
		if !ok {
			return nil, nil
		}
		amount := typed.Amount
		if typed.Subtract {
			amount = -amount
		}
		switch strings.ToLower(typed.Unit) {
		case "year":
			return stamp.AddDate(amount, 0, 0), nil
		case "month":
			return stamp.AddDate(0, amount, 0), nil
		case "week":
			return stamp.AddDate(0, 0, amount*7), nil
		case "day":
			return stamp.AddDate(0, 0, amount), nil
		case "hour":
			return stamp.Add(time.Duration(amount) * time.Hour), nil
		case "minute":
			return stamp.Add(time.Duration(amount) * time.Minute), nil
		case "second":
			return stamp.Add(time.Duration(amount) * time.Second), nil
		default:
			return nil, fmt.Errorf("%w: DateAdd unit %s", ErrNotSupported, typed.Unit)
		}
	case query.Trunc:
		value, err := e.eval(typed.Expr, row)
		if err != nil {
			return nil, err
		}
		stamp, ok := timeValue(value)
		if !ok {
			return nil, nil
		}
		return truncatePart(stamp, typed.Part), nil
	case query.Window:
		return nil, fmt.Errorf("%w: window outside projection", ErrNotSupported)
	case query.Case:
		for _, when := range typed.Whens {
			ok, err := e.evalBool(when.When, row)
			if err != nil {
				return nil, err
			}
			if ok {
				return e.eval(when.Then, row)
			}
		}
		if typed.Else != nil {
			return e.eval(typed.Else, row)
		}
		return nil, nil
	case query.ExistsSubquery:
		if typed.Query == nil {
			return nil, fmt.Errorf("%w: empty EXISTS subquery", ErrNotSupported)
		}
		// What is selected does not matter, and "*" is common.
		inner := *typed.Query
		inner.Columns = slices.Clone(inner.Columns)
		for i, column := range inner.Columns {
			if _, star := column.Expr.(query.Star); star {
				inner.Columns[i] = query.SelectColumn{Expr: query.Value{V: 1}}
			}
		}
		e.outer = append(e.outer, row)
		data, _, err := e.run(&inner)
		e.outer = e.outer[:len(e.outer)-1]
		if err != nil {
			return nil, err
		}
		return len(data) > 0, nil
	case query.ScalarSubquery:
		if typed.Query == nil {
			return nil, fmt.Errorf("%w: empty scalar subquery", ErrNotSupported)
		}
		e.outer = append(e.outer, row)
		data, _, err := e.run(typed.Query)
		e.outer = e.outer[:len(e.outer)-1]
		if err != nil {
			return nil, err
		}
		if len(data) == 0 || len(data[0]) == 0 {
			return nil, nil
		}
		return data[0][0], nil
	}
	return nil, fmt.Errorf("%w: expression %T", ErrNotSupported, expr)
}

func (e *selectEngine) windowValues(window query.Window, rows []evalRow) ([]any, error) {
	fn, ok := window.Expr.(query.Func)
	if !ok {
		return nil, fmt.Errorf("%w: window expression %T", ErrNotSupported, window.Expr)
	}
	partitions := make(map[string][]int)
	order := make([]int, 0, len(rows))
	for index := range rows {
		order = append(order, index)
	}
	if len(window.PartitionBy) > 0 {
		partitions = make(map[string][]int)
		for index, row := range rows {
			values := make([]any, len(window.PartitionBy))
			for i, part := range window.PartitionBy {
				value, err := e.eval(part, row)
				if err != nil {
					return nil, err
				}
				values[i] = value
			}
			key := valuesKey(values)
			partitions[key] = append(partitions[key], index)
		}
	} else {
		partitions[""] = order
	}
	out := make([]any, len(rows))
	for _, indices := range partitions {
		ordered := append([]int(nil), indices...)
		if len(window.OrderBy) > 0 {
			var sortErr error
			sort.SliceStable(ordered, func(i, j int) bool {
				comparison, err := e.compareOrderRows(window.OrderBy, rows[ordered[i]], rows[ordered[j]])
				if err != nil {
					sortErr = err
					return false
				}
				return comparison < 0
			})
			if sortErr != nil {
				return nil, sortErr
			}
		}
		orderValues := make([][]any, len(ordered))
		for position, index := range ordered {
			values := make([]any, len(window.OrderBy))
			for i, term := range window.OrderBy {
				value, err := e.eval(term.Expr, rows[index])
				if err != nil {
					return nil, err
				}
				values[i] = value
			}
			orderValues[position] = values
		}
		name := strings.ToUpper(fn.Name)
		for position, index := range ordered {
			indices := windowFrameIndices(window.Frame, position, ordered, orderValues)
			switch name {
			case "ROW_NUMBER":
				out[index] = int64(position + 1)
			case "RANK", "DENSE_RANK":
				rank := 1
				dense := 1
				for i := 1; i <= position; i++ {
					if valuesKey(orderValues[i]) != valuesKey(orderValues[i-1]) {
						rank = i + 1
						dense++
					}
				}
				if name == "RANK" {
					out[index] = int64(rank)
				} else {
					out[index] = int64(dense)
				}
			case "NTILE":
				buckets := 1
				if len(fn.Args) > 0 {
					if value, err := e.eval(fn.Args[0], rows[index]); err == nil {
						if number, ok := numericValue(value); ok && number > 0 {
							buckets = int(number)
						}
					}
				}
				if buckets < 1 {
					buckets = 1
				}
				out[index] = int64(position*buckets/len(ordered) + 1)
			case "FIRST_VALUE":
				if len(fn.Args) == 0 || len(indices) == 0 {
					out[index] = nil
					continue
				}
				value, err := e.eval(fn.Args[0], rows[ordered[indices[0]]])
				if err != nil {
					return nil, err
				}
				out[index] = value
			case "LAST_VALUE":
				if len(fn.Args) == 0 || len(indices) == 0 {
					out[index] = nil
					continue
				}
				value, err := e.eval(fn.Args[0], rows[ordered[indices[len(indices)-1]]])
				if err != nil {
					return nil, err
				}
				out[index] = value
			case "NTH_VALUE":
				if len(fn.Args) < 2 {
					out[index] = nil
					continue
				}
				nth := 1
				if value, err := e.eval(fn.Args[1], rows[index]); err == nil {
					if number, ok := numericValue(value); ok {
						nth = int(number)
					}
				}
				if nth < 1 || nth > len(indices) {
					out[index] = nil
					continue
				}
				value, err := e.eval(fn.Args[0], rows[ordered[indices[nth-1]]])
				if err != nil {
					return nil, err
				}
				out[index] = value
			case "CUME_DIST":
				peers := position + 1
				for peers < len(ordered) && valuesKey(orderValues[peers]) == valuesKey(orderValues[position]) {
					peers++
				}
				out[index] = float64(peers) / float64(len(ordered))
			case "PERCENT_RANK":
				rank := 1
				for i := 1; i <= position; i++ {
					if valuesKey(orderValues[i]) != valuesKey(orderValues[i-1]) {
						rank = i + 1
					}
				}
				if len(ordered) <= 1 {
					out[index] = float64(0)
				} else {
					out[index] = float64(rank-1) / float64(len(ordered)-1)
				}
			case "LAG", "LEAD":
				offset := 1
				if len(fn.Args) > 1 {
					value, err := e.eval(fn.Args[1], rows[index])
					if err == nil {
						if number, ok := numericValue(value); ok {
							offset = int(number)
						}
					}
				}
				target := position - offset
				if name == "LEAD" {
					target = position + offset
				}
				if len(fn.Args) == 0 || target < 0 || target >= len(ordered) {
					if len(fn.Args) >= 3 {
						value, err := e.eval(fn.Args[2], rows[index])
						if err != nil {
							return nil, err
						}
						if number, ok := numericValue(value); ok {
							if _, isFloat := value.(float64); isFloat {
								value = number
							} else {
								value = int64(number)
							}
						}
						out[index] = value
					} else {
						out[index] = nil
					}
					continue
				}
				value, err := e.eval(fn.Args[0], rows[ordered[target]])
				if err != nil {
					return nil, err
				}
				out[index] = value
			case "SUM", "AVG", "MIN", "MAX", "COUNT":
				var sum float64
				var count int64
				var selected any
				for _, i := range indices {
					ok, err := e.filterRow(fn, rows[ordered[i]])
					if err != nil {
						return nil, err
					}
					if !ok {
						continue
					}
					var value any
					if len(fn.Args) == 1 {
						if _, star := fn.Args[0].(query.Star); star {
							value = int64(1)
						} else {
							var err error
							value, err = e.eval(fn.Args[0], rows[ordered[i]])
							if err != nil {
								return nil, err
							}
						}
					}
					if value == nil {
						continue
					}
					count++
					if number, ok := numericValue(value); ok {
						sum += number
					}
					if selected == nil {
						selected = value
					} else {
						comparison, _ := compareValues("<", value, selected)
						if (name == "MIN" && comparison) || (name == "MAX" && !comparison) {
							selected = value
						}
					}
				}
				switch name {
				case "SUM":
					if count == 0 {
						out[index] = nil
					} else {
						out[index] = sum
					}
				case "AVG":
					if count > 0 {
						out[index] = sum / float64(count)
					}
				case "MIN", "MAX":
					out[index] = selected
				case "COUNT":
					out[index] = count
				}
			case "STDDEV", "STDDEV_POP", "STDDEV_SAMP", "VARIANCE", "VAR_POP", "VAR_SAMP":
				values := make([]float64, 0, len(indices))
				for _, i := range indices {
					ok, err := e.filterRow(fn, rows[ordered[i]])
					if err != nil {
						return nil, err
					}
					if !ok {
						continue
					}
					value, err := e.eval(fn.Args[0], rows[ordered[i]])
					if err != nil {
						return nil, err
					}
					if number, ok := numericValue(value); ok {
						values = append(values, number)
					}
				}
				out[index] = statistic(name, values)
			case "BOOL_AND", "BOOL_OR", "EVERY":
				var bools []bool
				for _, i := range indices {
					ok, err := e.filterRow(fn, rows[ordered[i]])
					if err != nil {
						return nil, err
					}
					if !ok {
						continue
					}
					value, err := e.eval(fn.Args[0], rows[ordered[i]])
					if err != nil {
						return nil, err
					}
					if value != nil {
						bools = append(bools, truthy(value))
					}
				}
				if len(bools) == 0 {
					out[index] = nil
					continue
				}
				result := name != "BOOL_OR"
				for _, value := range bools {
					if name == "BOOL_OR" {
						result = result || value
					} else {
						result = result && value
					}
				}
				out[index] = result
			case "BIT_AND", "BIT_OR":
				var result int64
				has := false
				for _, i := range indices {
					ok, err := e.filterRow(fn, rows[ordered[i]])
					if err != nil {
						return nil, err
					}
					if !ok {
						continue
					}
					value, err := e.eval(fn.Args[0], rows[ordered[i]])
					if err != nil {
						return nil, err
					}
					number, ok := numericValue(value)
					if !ok {
						continue
					}
					current := int64(number)
					if !has {
						result = current
						has = true
					} else if name == "BIT_AND" {
						result &= current
					} else {
						result |= current
					}
				}
				if !has {
					out[index] = nil
				} else {
					out[index] = result
				}
			case "PERCENTILE_CONT", "PERCENTILE_DISC":
				if len(fn.Args) != 2 {
					return nil, fmt.Errorf("%w: window %s needs a fraction and a value", ErrNotSupported, name)
				}
				fraction := 0.5
				if value, err := e.eval(fn.Args[0], rows[index]); err == nil {
					if number, ok := numericValue(value); ok {
						fraction = number
					}
				}
				values := make([]float64, 0, len(indices))
				for _, i := range indices {
					ok, err := e.filterRow(fn, rows[ordered[i]])
					if err != nil {
						return nil, err
					}
					if !ok {
						continue
					}
					value, err := e.eval(fn.Args[1], rows[ordered[i]])
					if err != nil {
						return nil, err
					}
					if number, ok := numericValue(value); ok {
						values = append(values, number)
					}
				}
				out[index] = percentileValue(name, fraction, values)
			default:
				return nil, fmt.Errorf("%w: window function %s", ErrNotSupported, fn.Name)
			}
		}
	}
	return out, nil
}

func (e *selectEngine) compareOrderRows(orders []query.Order, left, right evalRow) (int, error) {
	for _, order := range orders {
		l, err := e.eval(order.Expr, left)
		if err != nil {
			return 0, err
		}
		r, err := e.eval(order.Expr, right)
		if err != nil {
			return 0, err
		}
		comparison := compareOrderTerm(order, l, r)
		if comparison != 0 {
			return comparison, nil
		}
	}
	return 0, nil
}

func parseFrameSpec(frame string) (mode, bounds, exclude string) {
	upper := strings.ToUpper(strings.TrimSpace(frame))
	if index := strings.Index(upper, " EXCLUDE "); index >= 0 {
		exclude = strings.TrimSpace(upper[index+len(" EXCLUDE "):])
		upper = strings.TrimSpace(upper[:index])
	}
	fields := strings.Fields(upper)
	if len(fields) > 0 {
		switch fields[0] {
		case "ROWS", "RANGE", "GROUPS":
			mode = fields[0]
			upper = strings.TrimSpace(strings.TrimPrefix(upper, fields[0]))
		}
	}
	return mode, upper, exclude
}

func windowFrameIndices(frame string, position int, ordered []int, orderValues [][]any) []int {
	length := len(ordered)
	if length == 0 {
		return nil
	}
	mode, bounds, exclude := parseFrameSpec(frame)
	orderedRows := len(orderValues) > 0 && len(orderValues[0]) > 0
	if mode == "RANGE" && strings.ContainsAny(bounds, "0123456789") {
		if indices, ok := rangeFrameIndices(bounds, exclude, position, ordered, orderValues); ok {
			return indices
		}
	}
	if mode == "GROUPS" || mode == "RANGE" {
		return groupFrameIndices(bounds, exclude, position, length, orderValues)
	}
	start, end := frameBounds(bounds, position, length, orderedRows)
	indices := make([]int, 0, end-start+1)
	for index := start; index <= end; index++ {
		if frameExcluded(index, position, exclude, orderValues) {
			continue
		}
		indices = append(indices, index)
	}
	return indices
}

func rangeFrameIndices(bounds, exclude string, position int, ordered []int, orderValues [][]any) ([]int, bool) {
	if len(orderValues) == 0 || len(orderValues[0]) != 1 {
		return nil, false
	}
	current, ok := numericValue(orderValues[position][0])
	if !ok {
		return nil, false
	}
	lower := math.Inf(-1)
	upper := math.Inf(1)
	if strings.HasPrefix(bounds, "BETWEEN") {
		rest := strings.TrimSpace(strings.TrimPrefix(bounds, "BETWEEN"))
		parts := strings.SplitN(rest, " AND ", 2)
		if len(parts) != 2 {
			return nil, false
		}
		lower = rangeBound(parts[0], current, true)
		upper = rangeBound(parts[1], current, false)
	} else {
		lower = rangeBound(bounds, current, true)
		upper = current
	}
	indices := make([]int, 0, len(ordered))
	for index := 0; index < len(ordered); index++ {
		value, ok := numericValue(orderValues[index][0])
		if !ok || value < lower || value > upper {
			continue
		}
		if frameExcluded(index, position, exclude, orderValues) {
			continue
		}
		indices = append(indices, index)
	}
	return indices, true
}

func rangeBound(bound string, current float64, isStart bool) float64 {
	switch strings.TrimSpace(bound) {
	case "UNBOUNDED PRECEDING":
		return math.Inf(-1)
	case "CURRENT ROW":
		return current
	case "UNBOUNDED FOLLOWING":
		return math.Inf(1)
	}
	fields := strings.Fields(bound)
	if len(fields) == 2 {
		if count, err := strconv.ParseFloat(fields[0], 64); err == nil {
			switch fields[1] {
			case "PRECEDING":
				return current - count
			case "FOLLOWING":
				return current + count
			}
		}
	}
	if isStart {
		return math.Inf(-1)
	}
	return math.Inf(1)
}

func groupFrameIndices(bounds, exclude string, position, length int, orderValues [][]any) []int {
	groupOf := make([]int, length)
	group := 0
	for index := 0; index < length; index++ {
		if index > 0 && valuesKey(orderValues[index]) != valuesKey(orderValues[index-1]) {
			group++
		}
		groupOf[index] = group
	}
	groupStarts := make([]int, group+1)
	groupEnds := make([]int, group+1)
	for index := range groupStarts {
		groupStarts[index] = -1
	}
	for index := 0; index < length; index++ {
		g := groupOf[index]
		if groupStarts[g] < 0 {
			groupStarts[g] = index
		}
		groupEnds[g] = index
	}
	currentGroup := groupOf[position]
	start := 0
	end := length - 1
	if strings.TrimSpace(bounds) == "" {
		end = groupEnds[position]
	} else if strings.HasPrefix(bounds, "BETWEEN") {
		rest := strings.TrimSpace(strings.TrimPrefix(bounds, "BETWEEN"))
		parts := strings.SplitN(rest, " AND ", 2)
		if len(parts) == 2 {
			start = groupBound(parts[0], currentGroup, groupStarts, groupEnds, length, true)
			end = groupBound(parts[1], currentGroup, groupStarts, groupEnds, length, false)
		}
	} else {
		start = groupBound(bounds, currentGroup, groupStarts, groupEnds, length, true)
		end = groupEnds[position]
	}
	if start < 0 {
		start = 0
	}
	if end >= length {
		end = length - 1
	}
	if start > end {
		return nil
	}
	indices := make([]int, 0, end-start+1)
	for index := start; index <= end; index++ {
		if frameExcluded(index, position, exclude, orderValues) {
			continue
		}
		indices = append(indices, index)
	}
	return indices
}

func groupBound(bound string, current int, starts, ends []int, length int, isStart bool) int {
	switch strings.TrimSpace(bound) {
	case "UNBOUNDED PRECEDING":
		return 0
	case "CURRENT ROW":
		if isStart {
			return starts[current]
		}
		return ends[current]
	case "UNBOUNDED FOLLOWING":
		return length - 1
	}
	fields := strings.Fields(bound)
	if len(fields) == 2 {
		if count, err := strconv.Atoi(fields[0]); err == nil {
			target := current
			switch fields[1] {
			case "PRECEDING":
				target -= count
			case "FOLLOWING":
				target += count
			default:
				return 0
			}
			if target < 0 {
				return 0
			}
			if target >= len(starts) {
				return length - 1
			}
			// Find the group index at that row and use its start/end.
			groupIndex := target
			if groupIndex >= length {
				groupIndex = length - 1
			}
			if isStart {
				return starts[groupIndex]
			}
			return ends[groupIndex]
		}
	}
	return 0
}

func frameExcluded(index, position int, exclude string, orderValues [][]any) bool {
	switch strings.TrimSpace(exclude) {
	case "CURRENT ROW":
		return index == position
	case "GROUP":
		return valuesKey(orderValues[index]) == valuesKey(orderValues[position])
	case "TIES":
		return index != position && valuesKey(orderValues[index]) == valuesKey(orderValues[position])
	case "NO OTHERS", "":
		return false
	}
	return false
}

func frameBounds(frame string, position, length int, ordered bool) (int, int) {
	if length == 0 {
		return 0, -1
	}
	start, end := 0, length-1
	if strings.TrimSpace(frame) == "" {
		if ordered {
			end = position
		}
		return clampFrame(start, end, length)
	}
	upper := strings.ToUpper(strings.TrimSpace(frame))
	upper = strings.TrimSpace(strings.TrimPrefix(upper, "ROWS"))
	upper = strings.TrimSpace(strings.TrimPrefix(upper, "RANGE"))
	if strings.HasPrefix(upper, "BETWEEN") {
		rest := strings.TrimSpace(strings.TrimPrefix(upper, "BETWEEN"))
		parts := strings.SplitN(rest, " AND ", 2)
		if len(parts) == 2 {
			start = frameBound(parts[0], position, length)
			end = frameBound(parts[1], position, length)
			return clampFrame(start, end, length)
		}
	}
	if upper != "" {
		start = frameBound(upper, position, length)
		end = position
	}
	return clampFrame(start, end, length)
}

func frameBound(bound string, position, length int) int {
	switch strings.TrimSpace(bound) {
	case "UNBOUNDED PRECEDING":
		return 0
	case "CURRENT ROW":
		return position
	case "UNBOUNDED FOLLOWING":
		return length - 1
	}
	fields := strings.Fields(bound)
	if len(fields) == 2 {
		if count, err := strconv.Atoi(fields[0]); err == nil {
			switch fields[1] {
			case "PRECEDING":
				return position - count
			case "FOLLOWING":
				return position + count
			}
		}
	}
	return position
}

func clampFrame(start, end, length int) (int, int) {
	if length <= 0 {
		return 0, -1
	}
	if start < 0 {
		start = 0
	}
	if end >= length {
		end = length - 1
	}
	if start > end {
		start = end
	}
	return start, end
}

func truncatePart(value time.Time, part string) time.Time {
	year, month, day := value.Date()
	hour, minute, second := value.Clock()
	switch strings.ToLower(part) {
	case "year":
		return time.Date(year, 1, 1, 0, 0, 0, 0, value.Location())
	case "decade":
		return time.Date((year/10)*10, 1, 1, 0, 0, 0, 0, value.Location())
	case "century":
		return time.Date(((year-1)/100)*100+1, 1, 1, 0, 0, 0, 0, value.Location())
	case "millennium":
		return time.Date(((year-1)/1000)*1000+1, 1, 1, 0, 0, 0, 0, value.Location())
	case "quarter":
		month := time.Month(((int(month)-1)/3)*3 + 1)
		return time.Date(year, month, 1, 0, 0, 0, 0, value.Location())
	case "week":
		weekday := int(value.Weekday())
		if weekday == 0 {
			weekday = 7
		}
		return time.Date(year, month, day-(weekday-1), 0, 0, 0, 0, value.Location())
	case "month":
		return time.Date(year, month, 1, 0, 0, 0, 0, value.Location())
	case "day":
		return time.Date(year, month, day, 0, 0, 0, 0, value.Location())
	case "hour":
		return time.Date(year, month, day, hour, 0, 0, 0, value.Location())
	case "minute":
		return time.Date(year, month, day, hour, minute, 0, 0, value.Location())
	case "second":
		return time.Date(year, month, day, hour, minute, second, 0, value.Location())
	}
	return value
}

func (e *selectEngine) scalarFunc(fn query.Func, row evalRow) (any, error) {
	name := strings.ToUpper(fn.Name)
	if _, isAggregate := aggregateFunc(fn); isAggregate {
		return nil, fmt.Errorf("%w: aggregate %s outside a projection", ErrNotSupported, name)
	}
	if name == "BM25" || name == "SNIPPET" || name == "HIGHLIGHT" {
		return e.evalFTSAux(name, fn.Args, row)
	}
	args := make([]any, len(fn.Args))
	for i, arg := range fn.Args {
		value, err := e.eval(arg, row)
		if err != nil {
			return nil, err
		}
		args[i] = value
	}
	return scalarFuncValues(name, args)
}

func scalarFuncValues(name string, args []any) (any, error) {
	if result, handled, err := spatialiteFunction(name, args); handled {
		return result, err
	}
	switch name {
	case "LOWER":
		if len(args) == 1 {
			if text, ok := args[0].(string); ok {
				return strings.ToLower(text), nil
			}
		}
	case "UPPER":
		if len(args) == 1 {
			if text, ok := args[0].(string); ok {
				return strings.ToUpper(text), nil
			}
		}
	case "LENGTH":
		if len(args) == 1 {
			if text, ok := args[0].(string); ok {
				return int64(len([]rune(text))), nil
			}
		}
	case "COALESCE":
		for _, arg := range args {
			if arg != nil {
				return arg, nil
			}
		}
		return nil, nil
	case "ABS":
		if len(args) == 1 {
			if number, ok := numericValue(args[0]); ok {
				if number < 0 {
					number = -number
				}
				return number, nil
			}
		}
	case "SUBSTR", "SUBSTRING":
		if len(args) >= 2 {
			text, ok := args[0].(string)
			start, startOK := numericValue(args[1])
			if ok && startOK {
				runes := []rune(text)
				index := int(start) - 1
				if start < 0 {
					index = len(runes) + int(start)
				} else if start == 0 {
					index = 0
				}
				if index < 0 {
					index = 0
				}
				end := len(runes)
				if len(args) >= 3 {
					if length, lengthOK := numericValue(args[2]); lengthOK {
						end = index + int(length)
					}
				}
				if index > len(runes) {
					index = len(runes)
				}
				if end > len(runes) {
					end = len(runes)
				}
				if end < index {
					end = index
				}
				return string(runes[index:end]), nil
			}
		}
	case "TRIM":
		if len(args) == 1 {
			if text, ok := args[0].(string); ok {
				return strings.TrimSpace(text), nil
			}
		}
	case "LTRIM", "RTRIM":
		if len(args) >= 1 {
			if text, ok := args[0].(string); ok {
				cutset := " \t\r\n"
				if len(args) >= 2 {
					if chars, ok := args[1].(string); ok {
						cutset = chars
					}
				}
				if name == "LTRIM" {
					return strings.TrimLeft(text, cutset), nil
				}
				return strings.TrimRight(text, cutset), nil
			}
		}
	case "REPLACE":
		if len(args) == 3 {
			text, ok1 := args[0].(string)
			old, ok2 := args[1].(string)
			replacement, ok3 := args[2].(string)
			if ok1 && ok2 && ok3 {
				return strings.ReplaceAll(text, old, replacement), nil
			}
		}
	case "CONCAT":
		var builder strings.Builder
		for _, arg := range args {
			if arg != nil {
				builder.WriteString(fmt.Sprint(arg))
			}
		}
		return builder.String(), nil
	case "ROUND":
		if len(args) >= 1 {
			if number, ok := numericValue(args[0]); ok {
				places := 0
				if len(args) >= 2 {
					if value, ok := numericValue(args[1]); ok {
						places = int(value)
					}
				}
				scale := math.Pow10(places)
				return math.Round(number*scale) / scale, nil
			}
		}
	case "CEIL", "CEILING":
		if len(args) == 1 {
			if number, ok := numericValue(args[0]); ok {
				return math.Ceil(number), nil
			}
		}
	case "FLOOR":
		if len(args) == 1 {
			if number, ok := numericValue(args[0]); ok {
				return math.Floor(number), nil
			}
		}
	case "POWER", "POW":
		if len(args) == 2 {
			base, ok1 := numericValue(args[0])
			exponent, ok2 := numericValue(args[1])
			if ok1 && ok2 {
				return math.Pow(base, exponent), nil
			}
		}
	case "MOD":
		if len(args) == 2 {
			left, ok1 := numericValue(args[0])
			right, ok2 := numericValue(args[1])
			if ok1 && ok2 {
				if right == 0 {
					return nil, nil
				}
				return math.Mod(left, right), nil
			}
		}
	case "NULLIF":
		if len(args) == 2 && equalValues(args[0], args[1]) {
			return nil, nil
		}
		if len(args) >= 1 {
			return args[0], nil
		}
	case "GREATEST", "LEAST":
		var selected any
		for _, arg := range args {
			if arg == nil {
				continue
			}
			if selected == nil {
				selected = arg
				continue
			}
			greater, err := compareValues(">", arg, selected)
			if err != nil {
				return nil, err
			}
			if (name == "GREATEST" && greater) || (name == "LEAST" && !greater && !equalValues(arg, selected)) {
				selected = arg
			}
		}
		return selected, nil
	case "INITCAP":
		if len(args) == 1 {
			if text, ok := args[0].(string); ok {
				return initcap(text), nil
			}
		}
	case "REVERSE":
		if len(args) == 1 {
			if text, ok := args[0].(string); ok {
				runes := []rune(text)
				for i, j := 0, len(runes)-1; i < j; i, j = i+1, j-1 {
					runes[i], runes[j] = runes[j], runes[i]
				}
				return string(runes), nil
			}
		}
	case "LPAD", "RPAD":
		if len(args) >= 2 {
			text, ok := args[0].(string)
			length, lengthOK := numericValue(args[1])
			if ok && lengthOK {
				pad := " "
				if len(args) >= 3 {
					if value, ok := args[2].(string); ok && value != "" {
						pad = value
					}
				}
				return padString(text, int(length), pad, name == "LPAD"), nil
			}
		}
	case "LEFT", "RIGHT":
		if len(args) == 2 {
			text, ok := args[0].(string)
			count, countOK := numericValue(args[1])
			if ok && countOK {
				runes := []rune(text)
				n := int(count)
				if n < 0 {
					n = 0
				}
				if n > len(runes) {
					n = len(runes)
				}
				if name == "LEFT" {
					return string(runes[:n]), nil
				}
				return string(runes[len(runes)-n:]), nil
			}
		}
	case "REPEAT":
		if len(args) == 2 {
			text, ok := args[0].(string)
			count, countOK := numericValue(args[1])
			if ok && countOK {
				n := int(count)
				if n <= 0 {
					return "", nil
				}
				return strings.Repeat(text, n), nil
			}
		}
	case "STRPOS":
		if len(args) == 2 {
			text, ok1 := args[0].(string)
			needle, ok2 := args[1].(string)
			if ok1 && ok2 {
				return int64(strings.Index(text, needle) + 1), nil
			}
		}
	case "ASCII":
		if len(args) == 1 {
			if text, ok := args[0].(string); ok {
				if text == "" {
					return int64(0), nil
				}
				return int64([]rune(text)[0]), nil
			}
		}
	case "CHR":
		if len(args) == 1 {
			if number, ok := numericValue(args[0]); ok {
				return string(rune(int(number))), nil
			}
		}
	case "CONCAT_WS":
		if len(args) >= 1 {
			separator, _ := args[0].(string)
			parts := make([]string, 0, len(args)-1)
			for _, arg := range args[1:] {
				if arg != nil {
					parts = append(parts, fmt.Sprint(arg))
				}
			}
			return strings.Join(parts, separator), nil
		}
	case "SPLIT_PART":
		if len(args) == 3 {
			text, ok1 := args[0].(string)
			separator, ok2 := args[1].(string)
			index, ok3 := numericValue(args[2])
			if ok1 && ok2 && ok3 {
				if separator == "" {
					if int(index) == 1 {
						return text, nil
					}
					return "", nil
				}
				parts := strings.Split(text, separator)
				position := int(index) - 1
				if position < 0 || position >= len(parts) {
					return "", nil
				}
				return parts[position], nil
			}
		}
	case "TRANSLATE":
		if len(args) == 3 {
			text, ok1 := args[0].(string)
			from, ok2 := args[1].(string)
			to, ok3 := args[2].(string)
			if ok1 && ok2 && ok3 {
				return translateString(text, from, to), nil
			}
		}
	case "MD5":
		if len(args) == 1 {
			if text, ok := args[0].(string); ok {
				sum := md5.Sum([]byte(text))
				return hex.EncodeToString(sum[:]), nil
			}
		}
	case "DATE_PART":
		if len(args) == 2 {
			part, ok := args[0].(string)
			if ok {
				return extractPart(part, args[1])
			}
		}
	case "DATE_TRUNC":
		if len(args) == 2 {
			part, ok := args[0].(string)
			if ok {
				if stamp, ok := timeValue(args[1]); ok {
					return truncatePart(stamp, part), nil
				}
			}
		}
	case "SIGN":
		if len(args) == 1 {
			if number, ok := numericValue(args[0]); ok {
				switch {
				case number > 0:
					return float64(1), nil
				case number < 0:
					return float64(-1), nil
				default:
					return float64(0), nil
				}
			}
		}
	case "SQRT", "CBRT", "EXP", "LN", "LOG", "LOG10", "SIN", "COS", "TAN",
		"ASIN", "ACOS", "ATAN", "RADIANS", "DEGREES", "TRUNC":
		if len(args) >= 1 {
			if number, ok := numericValue(args[0]); ok {
				switch name {
				case "SQRT":
					return math.Sqrt(number), nil
				case "CBRT":
					return math.Cbrt(number), nil
				case "EXP":
					return math.Exp(number), nil
				case "LN":
					return math.Log(number), nil
				case "LOG", "LOG10":
					return math.Log10(number), nil
				case "SIN":
					return math.Sin(number), nil
				case "COS":
					return math.Cos(number), nil
				case "TAN":
					return math.Tan(number), nil
				case "ASIN":
					return math.Asin(number), nil
				case "ACOS":
					return math.Acos(number), nil
				case "ATAN":
					return math.Atan(number), nil
				case "RADIANS":
					return number * math.Pi / 180, nil
				case "DEGREES":
					return number * 180 / math.Pi, nil
				case "TRUNC":
					places := 0
					if len(args) >= 2 {
						if value, ok := numericValue(args[1]); ok {
							places = int(value)
						}
					}
					scale := math.Pow10(places)
					return math.Trunc(number*scale) / scale, nil
				}
			}
		}
	case "ATAN2":
		if len(args) == 2 {
			y, ok1 := numericValue(args[0])
			x, ok2 := numericValue(args[1])
			if ok1 && ok2 {
				return math.Atan2(y, x), nil
			}
		}
	case "PI":
		if len(args) == 0 {
			return math.Pi, nil
		}
	}
	return nil, fmt.Errorf("%w: function %s", ErrNotSupported, name)
}

func initcap(value string) string {
	var builder strings.Builder
	start := true
	for _, r := range value {
		if unicode.IsSpace(r) {
			start = true
			builder.WriteRune(r)
			continue
		}
		if start {
			builder.WriteRune(unicode.ToUpper(r))
			start = false
		} else {
			builder.WriteRune(unicode.ToLower(r))
		}
	}
	return builder.String()
}

func translateString(value, from, to string) string {
	fromRunes := []rune(from)
	toRunes := []rune(to)
	replacements := make(map[rune]string, len(fromRunes))
	for index, r := range fromRunes {
		if index < len(toRunes) {
			replacements[r] = string(toRunes[index])
		} else {
			replacements[r] = ""
		}
	}
	var builder strings.Builder
	for _, r := range value {
		if replacement, ok := replacements[r]; ok {
			builder.WriteString(replacement)
		} else {
			builder.WriteRune(r)
		}
	}
	return builder.String()
}

func padString(value string, length int, pad string, left bool) string {
	runes := []rune(value)
	if length <= 0 {
		return ""
	}
	if len(runes) >= length {
		return string(runes[:length])
	}
	padRunes := []rune(pad)
	if len(padRunes) == 0 {
		return value
	}
	missing := length - len(runes)
	padding := make([]rune, 0, missing)
	for len(padding) < missing {
		padding = append(padding, padRunes...)
	}
	padding = padding[:missing]
	if left {
		return string(padding) + value
	}
	return value + string(padding)
}

// concatValues is the || operator: NULL when either side is.
func concatValues(left, right any) any {
	if left == nil || right == nil {
		return nil
	}
	return textOf(left) + textOf(right)
}

func textOf(value any) string {
	if blob, ok := value.([]byte); ok {
		return string(blob)
	}
	return fmt.Sprint(value)
}

func arithmetic(op string, left, right any) (any, error) {
	if op == "||" {
		return concatValues(left, right), nil
	}
	l, ok1 := numericValue(left)
	r, ok2 := numericValue(right)
	if !ok1 || !ok2 {
		return nil, nil
	}
	// Integers stay integers (7 / 2 is 3), as in SQLite itself.
	if a, isInt := integerValue(left); isInt {
		if b, isInt := integerValue(right); isInt {
			switch op {
			case "+":
				return a + b, nil
			case "-":
				return a - b, nil
			case "*":
				return a * b, nil
			case "/", "%":
				if b == 0 {
					return nil, nil
				}
				if op == "/" {
					return a / b, nil
				}
				return a % b, nil
			}
		}
	}
	switch op {
	case "+":
		return l + r, nil
	case "-":
		return l - r, nil
	case "*":
		return l * r, nil
	case "/":
		if r == 0 {
			return nil, nil
		}
		return l / r, nil
	case "%":
		if r == 0 {
			return nil, nil
		}
		return float64(int64(l) % int64(r)), nil
	}
	return nil, fmt.Errorf("%w: operator %s", ErrNotSupported, op)
}

func integerValue(value any) (int64, bool) {
	switch typed := value.(type) {
	case int:
		return int64(typed), true
	case int32:
		return int64(typed), true
	case int64:
		return typed, true
	}
	return 0, false
}

func numericValue(value any) (float64, bool) {
	switch typed := value.(type) {
	case int:
		return float64(typed), true
	case int8:
		return float64(typed), true
	case int16:
		return float64(typed), true
	case int32:
		return float64(typed), true
	case int64:
		return float64(typed), true
	case uint:
		return float64(typed), true
	case uint8:
		return float64(typed), true
	case uint16:
		return float64(typed), true
	case uint32:
		return float64(typed), true
	case uint64:
		return float64(typed), true
	case float32:
		return float64(typed), true
	case float64:
		return typed, true
	}
	return 0, false
}

func valueKey(value any) string {
	switch typed := value.(type) {
	case nil:
		return "null"
	case []byte:
		return "bytes:" + string(typed)
	case time.Time:
		return "time:" + typed.Format(time.RFC3339Nano)
	default:
		return fmt.Sprintf("%T:%v", value, value)
	}
}

func valuesKey(values []any) string {
	parts := make([]string, len(values))
	for i, value := range values {
		parts[i] = valueKey(value)
	}
	return strings.Join(parts, "|")
}

func compareOrderTerm(order query.Order, left, right any) int {
	if left == nil || right == nil {
		if left == nil && right == nil {
			return 0
		}
		comparison := -1
		if left != nil {
			comparison = 1
		}
		if order.NullsFirst {
			return comparison
		}
		if order.NullsLast {
			return -comparison
		}
		if order.Desc {
			return -comparison
		}
		return comparison
	}
	comparison := compareOrder(left, right)
	if order.Desc {
		comparison = -comparison
	}
	return comparison
}

func compareOrder(left, right any) int {
	if left == nil && right == nil {
		return 0
	}
	if left == nil {
		return -1
	}
	if right == nil {
		return 1
	}
	switch l := left.(type) {
	case string:
		if r, ok := right.(string); ok {
			return strings.Compare(l, r)
		}
	case int64:
		if r, ok := right.(int64); ok {
			switch {
			case l < r:
				return -1
			case l > r:
				return 1
			}
			return 0
		}
	case float64:
		if r, ok := right.(float64); ok {
			switch {
			case l < r:
				return -1
			case l > r:
				return 1
			}
			return 0
		}
	case time.Time:
		if r, ok := right.(time.Time); ok {
			switch {
			case l.Before(r):
				return -1
			case l.After(r):
				return 1
			}
			return 0
		}
	}
	if l, ok := numericValue(left); ok {
		if r, ok := numericValue(right); ok {
			switch {
			case l < r:
				return -1
			case l > r:
				return 1
			}
			return 0
		}
	}
	return strings.Compare(fmt.Sprint(left), fmt.Sprint(right))
}

func extractPart(part string, value any) (any, error) {
	stamp, ok := timeValue(value)
	if !ok {
		return nil, nil
	}
	switch strings.ToUpper(part) {
	case "YEAR":
		return int64(stamp.Year()), nil
	case "MONTH":
		return int64(stamp.Month()), nil
	case "DAY":
		return int64(stamp.Day()), nil
	case "DOW":
		return int64(stamp.Weekday()), nil
	case "HOUR":
		return int64(stamp.Hour()), nil
	case "MINUTE":
		return int64(stamp.Minute()), nil
	case "SECOND":
		return int64(stamp.Second()), nil
	case "WEEK":
		_, week := stamp.ISOWeek()
		return int64(week), nil
	case "QUARTER":
		return int64((int(stamp.Month())-1)/3 + 1), nil
	case "ISOYEAR":
		year, _ := stamp.ISOWeek()
		return int64(year), nil
	case "ISODOW":
		day := int(stamp.Weekday())
		if day == 0 {
			day = 7
		}
		return int64(day), nil
	case "DOY":
		return int64(stamp.YearDay()), nil
	case "EPOCH":
		return float64(stamp.Unix()) + float64(stamp.Nanosecond())/1e9, nil
	case "MILLISECOND":
		return int64(stamp.Second())*1000 + int64(stamp.Nanosecond())/1e6, nil
	case "MICROSECOND":
		return int64(stamp.Second())*1000000 + int64(stamp.Nanosecond())/1e3, nil
	case "TIMEZONE":
		_, offset := stamp.Zone()
		return int64(offset), nil
	case "DECADE":
		return int64(stamp.Year() / 10), nil
	case "CENTURY":
		return int64((stamp.Year()-1)/100 + 1), nil
	case "MILLENNIUM":
		return int64((stamp.Year()-1)/1000 + 1), nil
	}
	return nil, fmt.Errorf("%w: EXTRACT(%s)", ErrNotSupported, part)
}

func timeValue(value any) (time.Time, bool) {
	switch typed := value.(type) {
	case time.Time:
		return typed, true
	case string:
		parsed, err := foundrydb.ParseTime(typed)
		if err != nil {
			return time.Time{}, false
		}
		return parsed, true
	}
	return time.Time{}, false
}

func castValue(target string, value any) any {
	switch strings.ToLower(target) {
	case "date":
		switch typed := value.(type) {
		case time.Time:
			return typed.Format("2006-01-02")
		case string:
			if len(typed) >= 10 {
				return typed[:10]
			}
		}
	case "time":
		switch typed := value.(type) {
		case time.Time:
			return typed.Format("15:04:05.999999999")
		case string:
			if index := strings.IndexByte(typed, ' '); index >= 0 {
				return typed[index+1:]
			}
			if len(typed) >= 8 {
				return typed
			}
		}
	}
	return value
}

func jsonExtractValue(value any, path []string) (any, error) {
	var data []byte
	switch typed := value.(type) {
	case nil:
		return nil, nil
	case string:
		data = []byte(typed)
	case []byte:
		data = typed
	default:
		return nil, nil
	}
	var decoded any
	if err := json.Unmarshal(data, &decoded); err != nil {
		return nil, nil
	}
	current := decoded
	for _, part := range path {
		switch typed := current.(type) {
		case map[string]any:
			current = typed[part]
		case []any:
			index, err := strconv.Atoi(part)
			if err != nil || index < 0 || index >= len(typed) {
				return nil, nil
			}
			current = typed[index]
		default:
			return nil, nil
		}
	}
	switch typed := current.(type) {
	case nil:
		return nil, nil
	case string:
		return typed, nil
	case bool:
		if typed {
			return "true", nil
		}
		return "false", nil
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64), nil
	default:
		return fmt.Sprint(typed), nil
	}
}

func dedupeRows(rows [][]any) [][]any {
	seen := make(map[string]bool, len(rows))
	out := rows[:0]
	for _, row := range rows {
		key := valuesKey(row)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, row)
	}
	return out
}

func intersectRows(left, right [][]any) [][]any {
	present := make(map[string]bool, len(right))
	for _, row := range right {
		present[valuesKey(row)] = true
	}
	out := left[:0]
	for _, row := range left {
		if present[valuesKey(row)] {
			out = append(out, row)
		}
	}
	return dedupeRows(out)
}

func differenceRows(left, right [][]any) [][]any {
	present := make(map[string]bool, len(right))
	for _, row := range right {
		present[valuesKey(row)] = true
	}
	out := left[:0]
	for _, row := range left {
		if !present[valuesKey(row)] {
			out = append(out, row)
		}
	}
	return dedupeRows(out)
}
