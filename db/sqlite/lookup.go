package sqlite

import (
	"slices"
	"sort"
	"strings"

	"github.com/rroblf01/foundry/v3/internal/query"
)

// maxIndexCandidates bounds the rows fetched one by one through an index.
// Conditions matching more than this are cheaper to answer with a scan.
const maxIndexCandidates = 1000

// lookupRowids returns, in ascending order, the rows of table that can satisfy
// where, using the rowid or an index instead of reading the whole table. The
// result is a superset: callers still evaluate where on every row. It reports
// false when no condition can be looked up. joined says whether the statement
// has joins, which makes unqualified columns ambiguous.
func (e *selectEngine) lookupRowids(table query.Table, where query.Expr, joined bool) ([]int64, bool) {
	if where == nil || table.Name == "" || table.Query != nil {
		return nil, false
	}
	if e.db.withoutRowID(table.Name) || e.db.isFTS5Table(table.Name) {
		return nil, false
	}
	if _, ok := e.ctes[strings.ToLower(table.Name)]; ok {
		return nil, false
	}
	columns, err := e.db.Columns(table.Name)
	if err != nil {
		return nil, false
	}
	// As in SQL, an alias hides the table name.
	reference := table.Alias
	if reference == "" {
		reference = table.Name
	}
	conditions := equalityConditions(where, nil)
	var usable []lookupCondition
	for _, condition := range conditions {
		if condition.table == "" && joined || condition.table != "" && !strings.EqualFold(condition.table, reference) {
			continue
		}
		values := make([]any, 0, len(condition.values))
		for _, expr := range condition.values {
			value, err := e.eval(expr, newEvalRow())
			// Other types compare in ways an index does not order.
			if err != nil || !indexable(value) {
				break
			}
			values = append(values, value)
		}
		if len(values) != len(condition.values) {
			continue
		}
		condition.plain = values
		usable = append(usable, condition)
	}
	if len(usable) == 0 {
		return nil, false
	}

	// The primary key needs no index.
	if ipk := findIntPrimaryKey(columns); ipk >= 0 {
		for _, condition := range usable {
			if !strings.EqualFold(condition.column, columns[ipk].Name) {
				continue
			}
			if rowids, ok := integerKeys(condition.plain); ok {
				return rowids, true
			}
		}
	}

	indexes, err := e.db.indexesFor(table.Name)
	if err != nil {
		return nil, false
	}
	// Unique indexes first: they match the fewest rows.
	sort.SliceStable(indexes, func(i, j int) bool { return indexes[i].Unique && !indexes[j].Unique })
	for _, index := range indexes {
		if len(index.Columns) == 0 || index.Where != "" || !index.ascendingBinary {
			continue
		}
		for _, condition := range usable {
			if !strings.EqualFold(index.Columns[0], condition.column) {
				continue
			}
			if rowids, ok := e.db.indexRowids(index.Root, condition.plain); ok {
				return rowids, true
			}
		}
	}
	return nil, false
}

type lookupCondition struct {
	table, column string
	values        []query.Expr
	plain         []any
}

// equalityConditions collects the "column = value" and "column IN (values)"
// terms that every matching row must satisfy.
func equalityConditions(expr query.Expr, out []lookupCondition) []lookupCondition {
	switch typed := expr.(type) {
	case query.And:
		for _, item := range typed.Exprs {
			out = equalityConditions(item, out)
		}
	case query.Cmp:
		if typed.Op != "=" {
			break
		}
		column, isColumn := typed.Left.(query.Column)
		other := typed.Right
		if !isColumn {
			column, isColumn = typed.Right.(query.Column)
			other = typed.Left
		}
		if value, ok := other.(query.Value); ok && isColumn {
			out = append(out, lookupCondition{table: column.Table, column: column.Name, values: []query.Expr{value}})
		}
	case query.In:
		column, ok := typed.Expr.(query.Column)
		if !ok || typed.Not || len(typed.Values) == 0 || len(typed.Values) > maxIndexCandidates {
			break
		}
		for _, item := range typed.Values {
			if _, ok := item.(query.Value); !ok {
				return out
			}
		}
		out = append(out, lookupCondition{table: column.Table, column: column.Name, values: typed.Values})
	}
	return out
}

func indexable(value any) bool {
	switch value.(type) {
	case string, []byte:
		return true
	}
	return isNumber(value)
}

func integerKeys(values []any) ([]int64, bool) {
	out := make([]int64, 0, len(values))
	for _, value := range values {
		if !isNumber(value) {
			return nil, false
		}
		number := numberValue(value)
		// Beyond 2^53 a float no longer identifies one integer.
		if number != float64(int64(number)) || number > 1<<53 || number < -(1<<53) {
			return nil, false
		}
		out = append(out, int64(number))
	}
	slices.Sort(out)
	return slices.Compact(out), true
}

// indexRowids returns the rows whose first indexed column equals one of values.
// It reports false when there are too many or the index cannot be read, so
// that the caller scans the table instead.
func (db *DB) indexRowids(root uint32, values []any) ([]int64, bool) {
	var out []int64
	for _, value := range values {
		if !db.collectIndexRowids(root, value, &out, 0) {
			return nil, false
		}
	}
	slices.Sort(out)
	return slices.Compact(out), true
}

func (db *DB) collectIndexRowids(pageNum uint32, value any, out *[]int64, depth int) bool {
	// Deeper trees than this only come from a corrupt file with a cycle.
	if depth > 40 {
		return false
	}
	page, err := db.pageCopy(pageNum)
	if err != nil || len(page) < pageBase(pageNum)+8 {
		return false
	}
	add := func(key []any) bool {
		rowid, ok := indexKeyRowID(key)
		if !ok || len(*out) >= maxIndexCandidates {
			return false
		}
		*out = append(*out, rowid)
		return true
	}
	switch page[pageBase(pageNum)] {
	case pageLeafIndex:
		entries, err := db.indexLeafEntries(pageNum, page)
		if err != nil {
			return false
		}
		from := sort.Search(len(entries), func(i int) bool {
			return len(entries[i].key) > 0 && compareIndexValue(entries[i].key[0], value) >= 0
		})
		for _, entry := range entries[from:] {
			if len(entry.key) == 0 || compareIndexValue(entry.key[0], value) != 0 {
				break
			}
			if !add(entry.key) {
				return false
			}
		}
		return true
	case pageInteriorIndex:
		entries, rightMost, err := db.indexInteriorEntries(pageNum, page)
		if err != nil || len(entries) == 0 {
			return false
		}
		from := sort.Search(len(entries), func(i int) bool {
			return len(entries[i].key) > 0 && compareIndexValue(entries[i].key[0], value) >= 0
		})
		// Interior cells are entries too: visit each child that can hold the
		// value and the entry that follows it.
		for _, entry := range entries[from:] {
			if !db.collectIndexRowids(entry.child, value, out, depth+1) {
				return false
			}
			if len(entry.key) == 0 || compareIndexValue(entry.key[0], value) != 0 {
				return true
			}
			if !add(entry.key) {
				return false
			}
		}
		return db.collectIndexRowids(rightMost, value, out, depth+1)
	}
	return false
}

// joinKey is the hash of a value under the equality of the evaluator.
func joinKey(value any) (any, bool) {
	switch typed := value.(type) {
	case string:
		return typed, true
	case []byte:
		return [1]string{string(typed)}, true
	}
	if isNumber(value) {
		return numberValue(value), true
	}
	return nil, false
}

// hashJoinColumns finds an equality in on between a column of the joined table
// and one of the rows already read.
func hashJoinColumns(on query.Expr, table query.Table) (left, right query.Column, ok bool) {
	reference := table.Alias
	if reference == "" {
		reference = table.Name
	}
	switch typed := on.(type) {
	case query.And:
		for _, item := range typed.Exprs {
			if left, right, ok = hashJoinColumns(item, table); ok {
				return left, right, true
			}
		}
	case query.Cmp:
		a, isA := typed.Left.(query.Column)
		b, isB := typed.Right.(query.Column)
		if typed.Op != "=" || !isA || !isB || a.Table == "" || b.Table == "" {
			break
		}
		switch {
		case strings.EqualFold(b.Table, reference) && !strings.EqualFold(a.Table, reference):
			return a, b, true
		case strings.EqualFold(a.Table, reference) && !strings.EqualFold(b.Table, reference):
			return b, a, true
		}
	}
	return left, right, false
}

// hashJoinRows groups the joined rows by their side of the equality, so that
// each row on the left is only compared with those that can match it.
func (e *selectEngine) hashJoinRows(right []evalRow, column query.Column) (map[any][]evalRow, bool) {
	buckets := make(map[any][]evalRow, len(right))
	for _, row := range right {
		value, err := e.eval(column, row)
		if err != nil {
			return nil, false
		}
		if value == nil {
			continue
		}
		key, ok := joinKey(value)
		if !ok {
			return nil, false
		}
		buckets[key] = append(buckets[key], row)
	}
	return buckets, true
}

// maxJoinProbes is the most rows on the left for which the joined table is
// read through an index instead of whole.
const maxJoinProbes = 100

// joinedTableRows returns the rows of the joined table that can match any of
// the rows on the left.
func (e *selectEngine) joinedTableRows(left []evalRow, join query.Join) ([]evalRow, []Column, error) {
	probe, column, ok := hashJoinColumns(join.On, join.Table)
	if !ok || len(left) == 0 || len(left) > maxJoinProbes {
		return e.tableRows(join.Table)
	}
	values := make([]query.Expr, 0, len(left))
	for _, row := range left {
		value, err := e.eval(probe, row)
		if err != nil {
			return e.tableRows(join.Table)
		}
		if value != nil {
			values = append(values, query.Value{V: value})
		}
	}
	if len(values) == 0 {
		return e.tableRows(join.Table)
	}
	stream, fetched, ok := e.lookupFetch(join.Table, query.In{Expr: column, Values: values}, true)
	if !ok {
		return e.tableRows(join.Table)
	}
	rows := make([]evalRow, 0, len(fetched))
	for _, row := range fetched {
		rows = append(rows, stream.fill(row.rowid, row.values).clone())
	}
	return rows, stream.columns, nil
}

// narrowedMatch evaluates the condition of an UPDATE or DELETE on the rows an
// index narrows it down to. It returns how many match, with the rowid of the
// last one, or -1 when the whole table has to be read.
func (db *DB) narrowedMatch(table string, where sqlExpr, args []any, predicate func(int64, []any) (bool, error)) (int64, int) {
	condition := indexedTerms(where, args)
	if condition == nil {
		return 0, -1
	}
	engine := &selectEngine{db: db}
	stream, rows, ok := engine.lookupFetch(query.Table{Name: table}, condition, false)
	if !ok {
		return 0, -1
	}
	var rowid int64
	matches := 0
	for _, row := range rows {
		if stream.ipk >= 0 && stream.ipk < len(row.values) && row.values[stream.ipk] == nil {
			row.values[stream.ipk] = row.rowid
		}
		match, err := predicate(row.rowid, row.values)
		if err != nil {
			// The scan reports the error as it always has.
			return 0, -1
		}
		if match {
			rowid = row.rowid
			matches++
		}
	}
	return rowid, matches
}

// indexedTerms translates the equality terms that a parsed condition requires,
// or returns nil when there are none.
func indexedTerms(expr sqlExpr, args []any) query.Expr {
	value := func(expr sqlExpr) (query.Expr, bool) {
		switch typed := expr.(type) {
		case literalExpr:
			return query.Value{V: typed.value}, true
		case paramExpr:
			if typed.index >= 1 && typed.index <= len(args) {
				return query.Value{V: args[typed.index-1]}, true
			}
		}
		return nil, false
	}
	switch typed := expr.(type) {
	case binaryExpr:
		switch typed.op {
		case "AND":
			var terms []query.Expr
			for _, side := range []sqlExpr{typed.left, typed.right} {
				if term := indexedTerms(side, args); term != nil {
					terms = append(terms, term)
				}
			}
			if len(terms) > 0 {
				return query.And{Exprs: terms}
			}
		case "=":
			column, isColumn := typed.left.(columnExpr)
			other := typed.right
			if !isColumn {
				column, isColumn = typed.right.(columnExpr)
				other = typed.left
			}
			if operand, ok := value(other); ok && isColumn {
				return query.Cmp{Op: "=", Left: query.Column{Table: column.table, Name: column.name}, Right: operand}
			}
		}
	case inExpr:
		column, ok := typed.expr.(columnExpr)
		if !ok || typed.not {
			break
		}
		operands := make([]query.Expr, len(typed.list))
		for i, item := range typed.list {
			if operands[i], ok = value(item); !ok {
				return nil
			}
		}
		return query.In{Expr: query.Column{Table: column.table, Name: column.name}, Values: operands}
	}
	return nil
}
