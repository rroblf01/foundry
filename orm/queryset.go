package orm

import (
	"context"
	"fmt"
	"reflect"
	"sort"
	"strings"
	"time"

	"github.com/rroblf01/foundry/v3/db"
	"github.com/rroblf01/foundry/v3/errs"
	"github.com/rroblf01/foundry/v3/internal/query"
	"github.com/rroblf01/foundry/v3/signals"
)

// QuerySet is a lazy query over a model, the counterpart of Django's
// QuerySet. Build it with foundry.Objects[T]() and chain filters before
// running it with All, Get, Count and friends.
type QuerySet[T any] struct {
	meta        *ModelMeta
	conditions  []query.Expr
	joins       []query.Join
	joinAliases map[string]string
	joinSeq     int
	ordering    []query.Order
	orderingSet bool
	// orderJoins serve orderings on related fields.
	orderJoins pathJoins
	limit      *int64
	offset     int64
	empty      bool
	distinct   bool
	only       []*Field
	alias      string
	err        error

	selectRelated []string
	prefetchNames []string
	prefetches    []PrefetchSpec
	annotations   []annotation
	groupBy       []groupColumn
	groupingSets  [][]groupColumn
	// groupJoins serve related fields of GroupBy, groupOrder and having are
	// resolved by Annotate.
	groupJoins      pathJoins
	groupOrder      []groupTerm
	having          []havingTerm
	forUpdate       bool
	forUpdateNoWait bool
	forUpdateSkip   bool
	forUpdateOf     []string
	setOps          []query.SetOp
}

// Objects returns the base queryset for a model.
func Objects[T any]() *QuerySet[T] {
	meta, err := metaFor[T]()
	return &QuerySet[T]{meta: meta, err: err}
}

// Clone returns a copy of the queryset. Slices are shared lazily and copied
// on write by the chain methods, so cloning is cheap while derived querysets
// remain independent.
func (qs *QuerySet[T]) Clone() *QuerySet[T] {
	next := *qs
	return &next
}

// appendCopy appends values to a fresh slice, preserving copy-on-write
// semantics even when the original slice has spare capacity.
func appendCopy[T any](base []T, values ...T) []T {
	out := make([]T, len(base), len(base)+len(values))
	copy(out, base)
	return append(out, values...)
}

// ownJoinAliases clones the shared join alias map before mutating it.
func (qs *QuerySet[T]) ownJoinAliases() {
	if len(qs.joinAliases) == 0 {
		return
	}
	cloned := make(map[string]string, len(qs.joinAliases))
	for key, alias := range qs.joinAliases {
		cloned[key] = alias
	}
	qs.joinAliases = cloned
}

// Filter adds AND-ed conditions. Arguments alternate lookup and value:
//
//	Filter("published", true, "age__gte", 18)
func (qs *QuerySet[T]) Filter(pairs ...any) *QuerySet[T] {
	next := qs.Clone()
	if next.err != nil {
		return next
	}
	if len(pairs)%2 != 0 {
		next.err = errs.ImproperlyConfigured(
			"foundry: filter arguments must be lookup/value pairs, got %d values", len(pairs))
		return next
	}
	var addedConditions []query.Expr
	var addedJoins []query.Join
	joinStateOwned := false
	for i := 0; i < len(pairs); i += 2 {
		lookup, ok := pairs[i].(string)
		if !ok {
			next.err = errs.ImproperlyConfigured(
				"foundry: filter lookup %d must be a string, got %T", i/2, pairs[i])
			return next
		}
		if aliased, found, err := next.annotationCondition(lookup, pairs[i+1]); found {
			if err != nil {
				next.err = err
				return next
			}
			addedConditions = append(addedConditions, aliased)
			continue
		}
		if strings.Contains(lookup, "__") && !joinStateOwned {
			next.ownJoinAliases()
			joinStateOwned = true
		}
		expr, joins, joined, err := next.joinLookup(lookup, pairs[i+1])
		if err != nil {
			next.err = err
			return next
		}
		if joined {
			addedJoins = append(addedJoins, joins...)
			addedConditions = append(addedConditions, expr)
			continue
		}
		exprs, err := next.meta.pairsToExpr(pairs[i : i+2])
		if err != nil {
			next.err = err
			return next
		}
		for _, expr := range exprs {
			addedConditions = append(addedConditions, next.meta.qualify(expr))
		}
	}
	if len(addedJoins) > 0 {
		next.joins = appendCopy(next.joins, addedJoins...)
	}
	if len(addedConditions) > 0 {
		next.conditions = appendCopy(next.conditions, addedConditions...)
	}
	return next
}

// Exclude keeps rows that do NOT match the conditions.
func (qs *QuerySet[T]) Exclude(pairs ...any) *QuerySet[T] {
	next := qs.Clone()
	if next.err != nil {
		return next
	}
	var exprs []query.Expr
	rest := pairs
	if len(next.annotations) > 0 && len(pairs)%2 == 0 {
		rest = nil
		for i := 0; i < len(pairs); i += 2 {
			lookup, _ := pairs[i].(string)
			aliased, found, err := next.annotationCondition(lookup, pairs[i+1])
			if err != nil {
				next.err = err
				return next
			}
			if found {
				exprs = append(exprs, aliased)
			} else {
				rest = append(rest, pairs[i], pairs[i+1])
			}
		}
	}
	built, err := next.meta.pairsToExpr(rest)
	if err != nil {
		next.err = err
		return next
	}
	exprs = append(exprs, built...)
	if len(exprs) == 0 {
		return next
	}
	next.conditions = appendCopy(next.conditions, next.meta.qualify(next.meta.negate(andAll(exprs))))
	return next
}

// negate inverts a condition. As in Django, rows holding NULL in a tested column
// survive an exclusion, so SQL's "unknown" is read as false when a nullable
// column takes part.
func (m *ModelMeta) negate(expr query.Expr) query.Expr {
	columns, nullable := 0, false
	// qualifyResolve doubles as a visitor of the unqualified columns.
	qualifyResolve(expr, func(name string) string {
		columns++
		if field := m.byColumn[name]; field == nil || field.Null {
			nullable = true
		}
		return ""
	})
	if columns > 0 && !nullable {
		return query.Not{Expr: expr}
	}
	return query.Not{Expr: query.Func{Name: "COALESCE", Args: []query.Expr{expr, query.Value{V: false}}}}
}

// FilterQ adds a Q expression.
func (qs *QuerySet[T]) FilterQ(q *QExpr) *QuerySet[T] {
	next := qs.Clone()
	if next.err != nil || q == nil {
		return next
	}
	expr, err := q.build(next.meta)
	if err != nil {
		next.err = err
		return next
	}
	if expr != nil {
		next.conditions = appendCopy(next.conditions, next.meta.qualify(expr))
	}
	return next
}

// Reverse flips the current ordering, including the model's default one, like
// Django's reverse(). Unordered querysets are ordered by descending primary key.
func (qs *QuerySet[T]) Reverse() *QuerySet[T] { return qs.reversed() }

// OrderBy overrides the ordering. Prefix a name with "-" for descending:
//
//	OrderBy("-created", "title")
func (qs *QuerySet[T]) OrderBy(names ...string) *QuerySet[T] {
	next := qs.Clone()
	if next.err != nil {
		return next
	}
	terms := make([]query.Order, 0, len(names))
	joins := pathJoins{prefix: "fo"}
	grouped := make([]groupTerm, 0, len(names))
	for _, name := range names {
		desc, nullsFirst, nullsLast, plain := parseOrderTerm(name)
		grouped = append(grouped, groupTerm{name: plain, desc: desc, nullsFirst: nullsFirst, nullsLast: nullsLast})
		if expr, found := next.annotationFor(plain); found {
			terms = append(terms, query.Order{Expr: expr, Desc: desc, NullsFirst: nullsFirst, NullsLast: nullsLast})
			continue
		}
		if strings.Contains(plain, "__") {
			column, _, err := next.meta.resolvePath(plain, &joins)
			if err != nil {
				if next.grouped() {
					continue
				}
				next.err = err
				return next
			}
			terms = append(terms, query.Order{Expr: column, Desc: desc, NullsFirst: nullsFirst, NullsLast: nullsLast})
			continue
		}
		term, err := next.meta.OrderTerms([]string{name})
		if err != nil {
			if next.grouped() {
				continue // an aggregate named by Annotate
			}
			next.err = err
			return next
		}
		terms = append(terms, term...)
	}
	next.ordering = terms
	next.groupOrder = grouped
	next.orderingSet = true
	next.orderJoins = joins
	return next
}

// withoutOrderJoins drops the joins made for the ordering, which would repeat
// rows in counts and aggregates.
func (qs *QuerySet[T]) withoutOrderJoins() *QuerySet[T] {
	next := qs.Clone()
	next.orderJoins = pathJoins{}
	return next
}

// OrderByExpr appends a scalar expression to the ordering. It is useful for
// PostgreSQL-specific expressions such as pg_trgm distance.
func (qs *QuerySet[T]) OrderByExpr(expr Expr, desc bool) *QuerySet[T] {
	next := qs.Clone()
	if next.err != nil {
		return next
	}
	if expr == nil {
		next.err = errs.ImproperlyConfigured("foundry: OrderByExpr needs an expression")
		return next
	}
	built, err := expr.buildExpr(next.meta)
	if err != nil {
		next.err = err
		return next
	}
	next.ordering = appendCopy(next.ordering, query.Order{Expr: built, Desc: desc})
	next.groupOrder = appendCopy(next.groupOrder, groupTerm{expr: built, desc: desc})
	next.orderingSet = true
	return next
}

// Limit caps the number of rows.
func (qs *QuerySet[T]) Limit(n int64) *QuerySet[T] {
	next := qs.Clone()
	next.limit = &n
	return next
}

// Offset skips rows.
func (qs *QuerySet[T]) Offset(n int64) *QuerySet[T] {
	next := qs.Clone()
	next.offset = n
	return next
}

// Distinct removes duplicate rows.
func (qs *QuerySet[T]) Distinct() *QuerySet[T] {
	next := qs.Clone()
	next.distinct = true
	return next
}

// Using selects a database alias for reads.
func (qs *QuerySet[T]) Using(alias string) *QuerySet[T] {
	next := qs.Clone()
	next.alias = alias
	return next
}

// Only restricts the selected columns. The primary key is always included so
// that loaded objects can still be saved.
func (qs *QuerySet[T]) Only(names ...string) *QuerySet[T] {
	next := qs.Clone()
	if next.err != nil {
		return next
	}
	fields, err := next.meta.fieldsByName(names)
	if err != nil {
		next.err = err
		return next
	}
	hasPK := false
	for _, field := range fields {
		if field.PrimaryKey {
			hasPK = true
		}
	}
	if !hasPK {
		missing := make([]*Field, 0, len(next.meta.PK))
		for _, pkField := range next.meta.PK {
			present := false
			for _, field := range fields {
				if field == pkField {
					present = true
					break
				}
			}
			if !present {
				missing = append(missing, pkField)
			}
		}
		fields = append(append([]*Field(nil), missing...), fields...)
	}
	next.only = fields
	return next
}

// SelectRelated eager-loads foreign keys with a LEFT JOIN.
func (qs *QuerySet[T]) SelectRelated(names ...string) *QuerySet[T] {
	next := qs.Clone()
	next.selectRelated = appendCopy(next.selectRelated, names...)
	return next
}

// SelectForUpdate locks the selected rows with FOR UPDATE on PostgreSQL.
// SQLite has no row locks and treats it as a no-op.
func (qs *QuerySet[T]) SelectForUpdate() *QuerySet[T] {
	next := qs.Clone()
	next.forUpdate = true
	return next
}

// SelectForUpdateNowait adds NOWAIT to FOR UPDATE.
func (qs *QuerySet[T]) SelectForUpdateNowait() *QuerySet[T] {
	next := qs.SelectForUpdate()
	next.forUpdateNoWait = true
	return next
}

// SelectForUpdateSkipLocked adds SKIP LOCKED to FOR UPDATE.
func (qs *QuerySet[T]) SelectForUpdateSkipLocked() *QuerySet[T] {
	next := qs.SelectForUpdate()
	next.forUpdateSkip = true
	return next
}

// Defer removes fields from the SELECT list. The primary key is always kept.
func (qs *QuerySet[T]) Defer(names ...string) *QuerySet[T] {
	next := qs.Clone()
	if next.err != nil {
		return next
	}
	excluded := make(map[string]bool, len(names))
	for _, name := range names {
		field := next.meta.FieldFor(name)
		if field == nil {
			next.err = errs.ImproperlyConfigured("foundry: %s has no field %q", next.meta.GoType.Name(), name)
			return next
		}
		excluded[field.GoName] = true
	}
	base := next.only
	if len(base) == 0 {
		base = next.meta.Fields
	}
	fields := make([]*Field, 0, len(base))
	for _, field := range base {
		if excluded[field.GoName] && !field.PrimaryKey {
			continue
		}
		fields = append(fields, field)
	}
	if len(fields) == 0 {
		fields = append(fields, next.meta.Fields[0])
	}
	next.only = fields
	return next
}

// PrefetchRelated loads the given relations in additional queries.
func (qs *QuerySet[T]) PrefetchRelated(names ...string) *QuerySet[T] {
	next := qs.Clone()
	next.prefetchNames = appendCopy(next.prefetchNames, names...)
	return next
}

// All runs the query and returns every matching row.
func (qs *QuerySet[T]) All(ctx context.Context) ([]T, error) {
	if qs.err != nil {
		return nil, qs.err
	}
	connection, err := database(ctx, qs.alias)
	if err != nil {
		return nil, err
	}
	fields := qs.meta.Fields
	if len(qs.only) > 0 {
		fields = qs.only
	}
	plans, joins, relatedColumns, err := qs.relationPlans()
	if err != nil {
		return nil, err
	}
	statement := qs.selectStatement(fields)
	statement.Joins = append(statement.Joins, joins...)
	statement.Columns = append(statement.Columns, relatedColumns...)
	rows, err := runSelect(ctx, connection, statement)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items, err := qs.scanResultRows(rows, fields, plans)
	if err != nil {
		return nil, err
	}
	if len(qs.selectRelated) > 0 {
		if err := qs.loadSelectRelated(ctx, items); err != nil {
			return nil, err
		}
	}
	if len(qs.prefetches) > 0 {
		if err := qs.runPrefetches(ctx, items); err != nil {
			return nil, err
		}
	}
	if len(qs.prefetchNames) > 0 {
		if err := qs.prefetch(ctx, items); err != nil {
			return nil, err
		}
	}
	return items, nil
}

func (qs *QuerySet[T]) scanResultRows(rows db.Rows, fields []*Field, plans []relationPlan) ([]T, error) {
	capacity := 0
	if counter, ok := rows.(interface{ RemainingRows() int }); ok {
		if remaining := counter.RemainingRows(); remaining > 0 {
			capacity = remaining
		}
	}
	items := make([]T, 0, capacity)
	for rows.Next() {
		var zero T
		items = append(items, zero)
		item := &items[len(items)-1]
		value := reflect.ValueOf(item).Elem()
		var err error
		if len(plans) == 0 {
			err = qs.meta.scanFields(rows, value, fields)
		} else {
			err = qs.meta.scanJoined(rows, value, fields, plans)
		}
		if err != nil {
			return nil, err
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return items, nil
}

// First returns the first row or ErrDoesNotExist.
func (qs *QuerySet[T]) First(ctx context.Context) (*T, error) {
	next := qs.Clone()
	one := int64(1)
	next.limit = &one
	if !next.orderingSet && len(next.meta.Ordering) == 0 {
		next.ordering = next.meta.defaultPKOrder()
		next.orderingSet = true
	}
	items, err := next.All(ctx)
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, fmt.Errorf("%w: %s matching query does not exist", errs.ErrDoesNotExist, qs.meta.GoType.Name())
	}
	return &items[0], nil
}

// Last returns the last row or ErrDoesNotExist.
func (qs *QuerySet[T]) Last(ctx context.Context) (*T, error) {
	return qs.reversed().First(ctx)
}

func (qs *QuerySet[T]) reversed() *QuerySet[T] {
	next := qs.Clone()
	next.groupOrder = appendCopy([]groupTerm(nil), next.groupOrder...)
	for i := range next.groupOrder {
		term := &next.groupOrder[i]
		term.desc = !term.desc
		term.nullsFirst, term.nullsLast = term.nullsLast, term.nullsFirst
	}
	if next.orderingSet {
		ordering := appendCopy([]query.Order(nil), next.ordering...)
		for i := range ordering {
			ordering[i].Desc = !ordering[i].Desc
			ordering[i].NullsFirst, ordering[i].NullsLast = ordering[i].NullsLast, ordering[i].NullsFirst
		}
		next.ordering = ordering
		return next
	}
	terms := appendCopy([]query.Order(nil), next.effectiveOrder()...)
	if len(terms) > 0 {
		for i := range terms {
			terms[i].Desc = !terms[i].Desc
			terms[i].NullsFirst, terms[i].NullsLast = terms[i].NullsLast, terms[i].NullsFirst
		}
		next.ordering = terms
		next.orderingSet = true
		return next
	}
	next.ordering = next.meta.defaultPKOrder()
	for i := range next.ordering {
		next.ordering[i].Desc = true
	}
	next.orderingSet = true
	return next
}

// Get returns exactly one row. It fails with ErrDoesNotExist or
// ErrMultipleObjects otherwise.
func (qs *QuerySet[T]) Get(ctx context.Context, pairs ...any) (*T, error) {
	next := qs.Filter(pairs...)
	two := int64(2)
	next.limit = &two
	items, err := next.All(ctx)
	if err != nil {
		return nil, err
	}
	switch len(items) {
	case 0:
		return nil, fmt.Errorf("%w: %s matching query does not exist", errs.ErrDoesNotExist, qs.meta.GoType.Name())
	case 1:
		return &items[0], nil
	default:
		return nil, fmt.Errorf("%w: %s matched more than one row", errs.ErrMultipleObjects, qs.meta.GoType.Name())
	}
}

// sliced reports whether Limit or Offset restrict the queryset. None is not
// considered a slice.
func (qs *QuerySet[T]) sliced() bool {
	return !qs.empty && (qs.limit != nil || qs.offset != 0)
}

// unsliced returns the queryset without Limit and Offset.
func (qs *QuerySet[T]) unsliced() *QuerySet[T] {
	if !qs.sliced() {
		return qs
	}
	next := qs.Clone()
	next.limit = nil
	next.offset = 0
	return next
}

// Count returns the number of matching rows. As in Django, a sliced queryset
// counts only the rows inside the Limit/Offset window.
//
// After GroupBy it counts the groups; a Having on an aggregate is only known to
// Annotate, so count its records instead.
func (qs *QuerySet[T]) Count(ctx context.Context) (int64, error) {
	if qs.err != nil {
		return 0, qs.err
	}
	connection, err := database(ctx, qs.alias)
	if err != nil {
		return 0, err
	}
	count := query.Func{Name: "COUNT", Args: []query.Expr{query.Star{}}}
	if qs.distinct {
		pkTable := qs.meta.PK[0].Table
		if pkTable == "" {
			pkTable = qs.meta.Table
		}
		count = query.Func{
			Name:     "COUNT",
			Args:     []query.Expr{query.Column{Table: pkTable, Name: qs.meta.PK[0].Column}},
			Distinct: true,
		}
	}
	statement := qs.withoutOrderJoins().selectStatement(nil)
	statement.Columns = []query.SelectColumn{{Expr: count}}
	statement.OrderBy = nil
	statement.Limit = nil
	statement.Offset = 0
	if qs.grouped() {
		if statement, err = qs.countGroups(); err != nil {
			return 0, err
		}
	}
	rows, err := runSelect(ctx, connection, statement)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	if !rows.Next() {
		return 0, fmt.Errorf("foundry: count on %s returned no rows", qs.meta.Table)
	}
	var total int64
	if err := rows.Scan(&total); err != nil {
		return 0, err
	}
	if qs.sliced() {
		total = max(total-qs.offset, 0)
		if qs.limit != nil {
			total = min(total, max(*qs.limit, 0))
		}
	}
	return total, nil
}

// Contains reports whether the saved instance is part of the queryset, like
// Django's QuerySet.contains().
func (qs *QuerySet[T]) Contains(ctx context.Context, instance *T) (bool, error) {
	if qs.err != nil {
		return false, qs.err
	}
	if instance == nil {
		return false, errs.ImproperlyConfigured("foundry: Contains needs an instance")
	}
	value := reflect.ValueOf(instance).Elem()
	if qs.meta.pkIsZeroValue(value) {
		return false, errs.ImproperlyConfigured("foundry: Contains needs a saved %s", qs.meta.GoType.Name())
	}
	keys := qs.meta.pkValues(value)
	// A slice must be applied before looking for the object.
	if qs.limit != nil || qs.offset != 0 {
		items, err := qs.All(ctx)
		if err != nil {
			return false, err
		}
		wanted := qs.meta.pkDescription(keys)
		for i := range items {
			if qs.meta.pkDescription(qs.meta.pkValues(reflect.ValueOf(&items[i]).Elem())) == wanted {
				return true, nil
			}
		}
		return false, nil
	}
	pairs := make([]any, 0, len(qs.meta.PK)*2)
	for i, field := range qs.meta.PK {
		pairs = append(pairs, field.GoName, keys[i])
	}
	return qs.Filter(pairs...).Exists(ctx)
}

// Exists reports whether at least one row matches.
func (qs *QuerySet[T]) Exists(ctx context.Context) (bool, error) {
	if qs.err != nil {
		return false, qs.err
	}
	connection, err := database(ctx, qs.alias)
	if err != nil {
		return false, err
	}
	one := int64(1)
	statement := qs.selectStatement(nil)
	statement.Columns = []query.SelectColumn{{Expr: query.Value{V: 1}}}
	statement.OrderBy = nil
	statement.Limit = &one
	statement.Offset = 0
	rows, err := runSelect(ctx, connection, statement)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	return rows.Next(), nil
}

// Values returns rows as maps keyed by column name.
func (qs *QuerySet[T]) Values(ctx context.Context, names ...string) ([]map[string]any, error) {
	keys, rows, err := qs.valueRows(ctx, names)
	if err != nil {
		return nil, err
	}
	out := make([]map[string]any, 0, len(rows))
	for _, values := range rows {
		record := make(map[string]any, len(keys))
		for i, key := range keys {
			record[key] = values[i]
		}
		out = append(out, record)
	}
	return out, nil
}

// ValuesList returns rows as slices in the requested column order.
func (qs *QuerySet[T]) ValuesList(ctx context.Context, names ...string) ([][]any, error) {
	_, rows, err := qs.valueRows(ctx, names)
	return rows, err
}

// valueColumns resolves projected names, which may follow relations
// ("author__name"). Own columns are keyed by column name, related ones and
// "pk" by the requested name.
func (qs *QuerySet[T]) valueColumns(names []string) ([]string, []*Field, []query.SelectColumn, []query.Join, error) {
	if len(names) == 0 {
		for _, field := range qs.meta.Fields {
			names = append(names, field.GoName)
		}
	}
	// Joins made for the ordering are reused, so ordering by a to-many
	// relation and projecting it see the same rows.
	joins := qs.orderJoins.clone()
	joins.prefix = "fo"
	ordered := len(joins.joins)
	fields := make([]*Field, 0, len(names))
	keys := make([]string, 0, len(names))
	columns := make([]query.SelectColumn, 0, len(names))
	for _, name := range names {
		if field, err := qs.meta.localField(name); err == nil {
			table := field.Table
			if table == "" {
				table = qs.meta.Table
			}
			keys = append(keys, field.Column)
			fields = append(fields, field)
			columns = append(columns, query.SelectColumn{Expr: query.Column{Table: table, Name: field.Column}})
			continue
		}
		column, field, err := qs.meta.resolvePath(name, &joins)
		if err != nil {
			return nil, nil, nil, nil, err
		}
		keys = append(keys, name)
		fields = append(fields, field)
		columns = append(columns, query.SelectColumn{Expr: column})
	}
	return keys, fields, columns, joins.joins[ordered:], nil
}

func (qs *QuerySet[T]) valueRows(ctx context.Context, names []string) ([]string, [][]any, error) {
	if qs.err != nil {
		return nil, nil, qs.err
	}
	keys, fields, columns, joins, err := qs.valueColumns(names)
	if err != nil {
		return nil, nil, err
	}
	connection, err := database(ctx, qs.alias)
	if err != nil {
		return nil, nil, err
	}
	statement := qs.selectStatement(nil)
	statement.Columns = columns
	statement.Joins = append(statement.Joins, joins...)
	result, err := runSelect(ctx, connection, statement)
	if err != nil {
		return nil, nil, err
	}
	defer result.Close()

	var rows [][]any
	for result.Next() {
		values := make([]any, len(fields))
		destinations := make([]any, len(fields))
		for i := range values {
			destinations[i] = &values[i]
		}
		if err := result.Scan(destinations...); err != nil {
			return nil, nil, err
		}
		for i, field := range fields {
			values[i] = typedValue(field, values[i])
		}
		rows = append(rows, values)
	}
	if err := result.Err(); err != nil {
		return nil, nil, err
	}
	return keys, rows, nil
}

// typedValue gives booleans and times the same Go type on every backend:
// SQLite and MySQL report them as integers or text.
func typedValue(field *Field, value any) any {
	target := field.GoType
	if value == nil || target == nil {
		return value
	}
	if target.Kind() == reflect.Pointer {
		target = target.Elem()
	}
	if target.Kind() != reflect.Bool && target != reflect.TypeOf(time.Time{}) {
		return value
	}
	converted := reflect.New(target)
	if err := db.AssignOne(converted.Interface(), value); err != nil {
		return value
	}
	return converted.Elem().Interface()
}

// Update applies the lookup/value assignments to every matching row and
// returns the number of rows changed.
func (qs *QuerySet[T]) Update(ctx context.Context, pairs ...any) (int64, error) {
	if qs.err != nil {
		return 0, qs.err
	}
	if len(pairs)%2 != 0 {
		return 0, errs.ImproperlyConfigured("foundry: update arguments must be field/value pairs")
	}
	if qs.sliced() {
		return 0, errs.ImproperlyConfigured("foundry: cannot update a queryset once Limit or Offset has been applied")
	}
	if qs.empty {
		return 0, nil
	}
	if qs.meta.Parent != nil {
		items, err := qs.All(ctx)
		if err != nil {
			return 0, err
		}
		var updated int64
		for i := range items {
			value := reflect.ValueOf(&items[i]).Elem()
			for j := 0; j < len(pairs); j += 2 {
				name, ok := pairs[j].(string)
				if !ok {
					return updated, errs.ImproperlyConfigured("foundry: update field %d must be a string", j/2)
				}
				field := qs.meta.FieldFor(name)
				if field == nil {
					return updated, errs.ImproperlyConfigured("foundry: %s has no field %q", qs.meta.GoType.Name(), name)
				}
				if field.PrimaryKey {
					return updated, errs.ImproperlyConfigured("foundry: cannot update the primary key")
				}
				raw, err := normalizeValue(field, pairs[j+1])
				if err != nil {
					return updated, err
				}
				target := fieldAt(value, field.Index)
				if field.Relation == ForeignKey || field.Relation == OneToOne {
					id, err := relationID(pairs[j+1])
					if err != nil {
						return updated, err
					}
					if err := dbAssignKey(target, id); err != nil {
						return updated, err
					}
					continue
				}
				if err := assignFieldValue(target, raw); err != nil {
					return updated, err
				}
			}
			if err := qs.meta.updateValue(ctx, value, qs.alias); err != nil {
				return updated, err
			}
			updated++
		}
		return updated, nil
	}
	assignments := make([]query.Assignment, 0, len(pairs)/2)
	for i := 0; i < len(pairs); i += 2 {
		name, ok := pairs[i].(string)
		if !ok {
			return 0, errs.ImproperlyConfigured("foundry: update field %d must be a string", i/2)
		}
		assignment, err := qs.meta.assignment(name, pairs[i+1])
		if err != nil {
			return 0, err
		}
		assignments = append(assignments, assignment)
	}
	connection, err := database(ctx, qs.alias)
	if err != nil {
		return 0, err
	}
	where, err := qs.writeCondition(ctx, connection)
	if err != nil {
		return 0, err
	}
	statement := &query.Update{
		Table: query.Table{Name: qs.meta.Table},
		Sets:  assignments,
		Where: where,
	}
	sql, args, err := query.Compile(connection.Dialect(), statement)
	if err != nil {
		return 0, err
	}
	result, err := connection.Exec(ctx, sql, args...)
	if err != nil {
		return 0, err
	}
	return result.RowsAffected, nil
}

// Delete removes every matching row and returns the number of rows deleted.
func (qs *QuerySet[T]) Delete(ctx context.Context) (int64, error) {
	if qs.err != nil {
		return 0, qs.err
	}
	if qs.sliced() {
		return 0, errs.ImproperlyConfigured("foundry: cannot delete from a queryset once Limit or Offset has been applied")
	}
	if qs.empty {
		return 0, nil
	}
	if qs.meta.Parent != nil {
		items, err := qs.All(ctx)
		if err != nil {
			return 0, err
		}
		var deleted int64
		for i := range items {
			if err := qs.meta.deleteValue(ctx, reflect.ValueOf(&items[i]).Elem(), qs.alias); err != nil {
				return deleted, err
			}
			deleted++
		}
		return deleted, nil
	}
	if signals.PreDelete.ReceiverCount() > 0 || signals.PostDelete.ReceiverCount() > 0 {
		return qs.deleteWithSignals(ctx)
	}
	return qs.bulkDelete(ctx)
}

// deleteWithSignals loads the rows first so receivers see every object, as
// Django's QuerySet.delete does. Rows removed by database cascades send nothing.
func (qs *QuerySet[T]) deleteWithSignals(ctx context.Context) (int64, error) {
	var deleted int64
	err := AtomicOn(ctx, qs.alias, func(ctx context.Context) error {
		all := qs.Clone()
		all.only, all.selectRelated, all.prefetchNames, all.prefetches = nil, nil, nil, nil
		items, err := all.All(ctx)
		if err != nil || len(items) == 0 {
			return err
		}
		send := func(signal *signals.Signal) error {
			for i := range items {
				if err := sendSignal(signal, reflect.ValueOf(&items[i]).Elem(), map[string]any{
					"context": ctx, "using": qs.alias,
				}); err != nil {
					return err
				}
			}
			return nil
		}
		if err := send(&signals.PreDelete); err != nil {
			return err
		}
		if deleted, err = qs.bulkDelete(ctx); err != nil {
			return err
		}
		return send(&signals.PostDelete)
	})
	if err != nil {
		return 0, err
	}
	return deleted, nil
}

func (qs *QuerySet[T]) bulkDelete(ctx context.Context) (int64, error) {
	connection, err := database(ctx, qs.alias)
	if err != nil {
		return 0, err
	}
	where, err := qs.writeCondition(ctx, connection)
	if err != nil {
		return 0, err
	}
	statement := &query.Delete{
		Table: query.Table{Name: qs.meta.Table},
		Where: where,
	}
	sql, args, err := query.Compile(connection.Dialect(), statement)
	if err != nil {
		return 0, err
	}
	result, err := connection.Exec(ctx, sql, args...)
	if err != nil {
		return 0, err
	}
	return result.RowsAffected, nil
}

// Create inserts model and returns it through the pointer.
func (qs *QuerySet[T]) Create(ctx context.Context, model *T) error {
	if qs.err != nil {
		return qs.err
	}
	return qs.meta.insertValue(ctx, reflect.ValueOf(model).Elem(), qs.alias)
}

// writeCondition keeps UPDATE/DELETE valid when a filter used JOIN lookups:
// the aliases only exist inside a SELECT, so the write uses a primary-key
// subquery instead.
func (qs *QuerySet[T]) writeCondition(ctx context.Context, connection conn) (query.Expr, error) {
	// The native SQLite engine cannot evaluate subqueries while writing, and
	// MySQL rejects those that read the written table (error 1093), so such
	// conditions are resolved to keys first, like joins.
	if len(qs.joins) == 0 && (strings.EqualFold(connection.Dialect().Name(), "postgres") || !hasSubquery(andAll(qs.conditions))) {
		return andAll(qs.conditions), nil
	}
	if len(qs.meta.PK) != 1 {
		return nil, errs.ImproperlyConfigured(
			"foundry: joined filters cannot update/delete %s with a composite primary key", qs.meta.GoType.Name())
	}
	pk := qs.meta.PK[0]
	statement := qs.selectStatement(nil)
	statement.Columns = []query.SelectColumn{{Expr: query.Column{Table: qs.meta.Table, Name: pk.Column}}}
	statement.OrderBy = nil
	statement.Limit = nil
	statement.Offset = 0
	statement.Distinct = false
	switch strings.ToLower(connection.Dialect().Name()) {
	case "postgres":
		return query.InSubquery{
			Expr:  query.Column{Table: qs.meta.Table, Name: pk.Column},
			Query: statement,
		}, nil
	case "mysql":
		// MySQL rejects selecting from the target table directly in an
		// UPDATE/DELETE subquery (error 1093); wrap it in a derived table.
		inner := qs.selectStatement(nil)
		inner.Columns = []query.SelectColumn{{Expr: query.Column{Table: qs.meta.Table, Name: pk.Column}, Alias: pk.Column}}
		inner.OrderBy = nil
		inner.Limit = nil
		inner.Offset = 0
		inner.Distinct = false
		wrapped := &query.Select{
			Columns: []query.SelectColumn{{Expr: query.Column{Name: pk.Column}}},
			From:    query.Table{Alias: "foundry_write_keys", Query: inner},
		}
		return query.InSubquery{
			Expr:  query.Column{Table: qs.meta.Table, Name: pk.Column},
			Query: wrapped,
		}, nil
	}
	// The native SQLite executor runs UPDATE/DELETE with the row evaluator,
	// which does not understand IN (SELECT ...). Resolve the matching keys
	// first and use a plain IN list.
	rows, err := runSelect(ctx, connection, statement)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	values := make([]query.Expr, 0)
	for rows.Next() {
		var id any
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		values = append(values, query.Value{V: id})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return query.In{Expr: query.Column{Name: pk.Column}, Values: values}, nil
}

func (qs *QuerySet[T]) selectStatement(fields []*Field) *query.Select {
	joins := append([]query.Join(nil), qs.joins...)
	joins = append(joins, qs.meta.ancestorJoins()...)
	joins = append(joins, qs.orderJoins.joins...)
	statement := &query.Select{
		Distinct:        qs.distinct,
		From:            query.Table{Name: qs.meta.Table},
		Joins:           joins,
		Where:           andAll(qs.conditions),
		OrderBy:         qs.effectiveOrder(),
		Limit:           qs.limit,
		Offset:          qs.offset,
		ForUpdate:       qs.forUpdate,
		ForUpdateNoWait: qs.forUpdateNoWait,
		ForUpdateSkip:   qs.forUpdateSkip,
		ForUpdateOf:     append([]string(nil), qs.forUpdateOf...),
		SetOps:          append([]query.SetOp(nil), qs.setOps...),
	}
	statement.Columns = make([]query.SelectColumn, 0, len(fields))
	for _, field := range fields {
		table := field.Table
		if table == "" {
			table = qs.meta.Table
		}
		statement.Columns = append(statement.Columns, query.SelectColumn{
			Expr: query.Column{Table: table, Name: field.Column},
		})
	}
	statement.OrderBy = qs.meta.qualifyOrder(statement.OrderBy)
	return statement
}

func (qs *QuerySet[T]) effectiveOrder() []query.Order {
	if qs.orderingSet {
		return qs.ordering
	}
	if len(qs.meta.Ordering) > 0 {
		if terms, err := qs.meta.OrderTerms(qs.meta.Ordering); err == nil {
			return terms
		}
	}
	return nil
}

func (m *ModelMeta) fieldsByName(names []string) ([]*Field, error) {
	if len(names) == 0 {
		return m.Fields, nil
	}
	fields := make([]*Field, 0, len(names))
	for _, name := range names {
		field, err := m.localField(name)
		if err != nil {
			return nil, err
		}
		fields = append(fields, field)
	}
	return fields, nil
}

func (m *ModelMeta) assignment(name string, value any) (query.Assignment, error) {
	field := m.FieldFor(name)
	if field == nil {
		return query.Assignment{}, errs.ImproperlyConfigured("foundry: %s has no field %q", m.GoType.Name(), name)
	}
	if field.PrimaryKey {
		return query.Assignment{}, errs.ImproperlyConfigured("foundry: cannot update the primary key")
	}
	if field.Generated != "" {
		return query.Assignment{}, errs.ImproperlyConfigured("foundry: %s is a generated column", field.GoName)
	}
	switch typed := value.(type) {
	case *FExpr:
		expr, err := typed.build(m)
		if err != nil {
			return query.Assignment{}, err
		}
		return query.Assignment{Column: field.Column, Value: expr}, nil
	case FRef:
		column, err := m.refExpr(typed.Name)
		if err != nil {
			return query.Assignment{}, err
		}
		return query.Assignment{Column: field.Column, Value: column}, nil
	case *FRef:
		column, err := m.refExpr(typed.Name)
		if err != nil {
			return query.Assignment{}, err
		}
		return query.Assignment{Column: field.Column, Value: column}, nil
	}
	if field.Relation == ForeignKey || field.Relation == OneToOne {
		if targetMeta, err := metaForType(field.Target); err == nil && len(targetMeta.PK) > 1 {
			keys, err := ParseRelationKeyValue(targetMeta, value)
			if err != nil {
				return query.Assignment{}, err
			}
			if len(keys) == 0 || pkIsZeroTuple(keys) {
				return query.Assignment{Column: field.Column, Value: query.Value{V: nil}}, nil
			}
			if err := coerceCompositeKeys(targetMeta, keys); err != nil {
				return query.Assignment{}, err
			}
			encoded, err := EncodeRelationKey(keys)
			if err != nil {
				return query.Assignment{}, err
			}
			return query.Assignment{Column: field.Column, Value: query.Value{V: encoded}}, nil
		}
	}
	normalized, err := normalizeValue(field, value)
	if err != nil {
		return query.Assignment{}, err
	}
	return query.Assignment{Column: field.Column, Value: query.Value{V: normalized}}, nil
}

func andAll(exprs []query.Expr) query.Expr {
	switch len(exprs) {
	case 0:
		return nil
	case 1:
		return exprs[0]
	default:
		return query.And{Exprs: exprs}
	}
}

// Dates returns the distinct dates of field truncated to kind ("year",
// "month", "day" or "week"), sorted ascending. It reads matching values and
// truncates them in Go.
func (qs *QuerySet[T]) Dates(ctx context.Context, field, kind string) ([]time.Time, error) {
	return qs.truncatedValues(ctx, field, kind, false)
}

// Datetimes is Dates with additional "hour", "minute" and "second" kinds.
func (qs *QuerySet[T]) Datetimes(ctx context.Context, field, kind string) ([]time.Time, error) {
	return qs.truncatedValues(ctx, field, kind, true)
}

func (qs *QuerySet[T]) truncatedValues(ctx context.Context, field, kind string, withTime bool) ([]time.Time, error) {
	modelField := qs.meta.FieldFor(field)
	if modelField == nil {
		return nil, errs.ImproperlyConfigured("foundry: %s has no field %q", qs.meta.GoType.Name(), field)
	}
	if modelField.Type != "DateField" && modelField.Type != "DateTimeField" {
		return nil, errs.ImproperlyConfigured("foundry: %s.%s is not a date field", qs.meta.GoType.Name(), field)
	}
	kinds := map[string]bool{"year": true, "month": true, "day": true, "week": true}
	if withTime {
		kinds["hour"], kinds["minute"], kinds["second"] = true, true, true
	}
	if !kinds[kind] {
		return nil, errs.ImproperlyConfigured("foundry: invalid date truncation %q", kind)
	}
	rows, err := qs.Values(ctx, field)
	if err != nil {
		return nil, err
	}
	seen := make(map[time.Time]bool)
	var out []time.Time
	for _, row := range rows {
		stamp, ok := timeValue(row[modelField.Column])
		if !ok {
			continue
		}
		truncated := truncateTime(stamp, kind)
		if seen[truncated] {
			continue
		}
		seen[truncated] = true
		out = append(out, truncated)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Before(out[j]) })
	return out, nil
}

func timeValue(value any) (time.Time, bool) {
	switch typed := value.(type) {
	case time.Time:
		return typed, true
	case string:
		for _, layout := range []string{
			"2006-01-02 15:04:05.999999999Z07:00",
			"2006-01-02 15:04:05Z07:00",
			time.RFC3339Nano,
			"2006-01-02 15:04:05.999999999",
			"2006-01-02 15:04:05",
			"2006-01-02",
		} {
			if stamp, err := time.Parse(layout, typed); err == nil {
				return stamp, true
			}
		}
	case []byte:
		return timeValue(string(typed))
	}
	return time.Time{}, false
}

func truncateTime(value time.Time, kind string) time.Time {
	year, month, day := value.Date()
	hour, minute, second := value.Clock()
	switch kind {
	case "year":
		return time.Date(year, 1, 1, 0, 0, 0, 0, value.Location())
	case "month":
		return time.Date(year, month, 1, 0, 0, 0, 0, value.Location())
	case "week":
		weekday := int(value.Weekday())
		if weekday == 0 {
			weekday = 7
		}
		start := value.AddDate(0, 0, -(weekday - 1))
		return time.Date(start.Year(), start.Month(), start.Day(), 0, 0, 0, 0, value.Location())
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

// None returns an empty queryset.
func (qs *QuerySet[T]) None() *QuerySet[T] {
	next := qs.Clone()
	next.conditions = []query.Expr{query.Value{V: false}}
	zero := int64(0)
	next.limit = &zero
	next.empty = true
	return next
}

// SelectForUpdateOf locks only the named tables (PostgreSQL). It implies
// SelectForUpdate.
func (qs *QuerySet[T]) SelectForUpdateOf(tables ...string) *QuerySet[T] {
	next := qs.Clone()
	next.forUpdate = true
	next.forUpdateOf = append([]string(nil), tables...)
	return next
}

// Union combines two querysets with UNION. all selects UNION ALL.
func (qs *QuerySet[T]) Union(other *QuerySet[T], all bool) *QuerySet[T] {
	return qs.setOperation(query.SetUnion, other, all)
}

// Intersection combines two querysets with INTERSECT.
func (qs *QuerySet[T]) Intersection(other *QuerySet[T], all bool) *QuerySet[T] {
	return qs.setOperation(query.SetIntersection, other, all)
}

// Difference combines two querysets with EXCEPT.
func (qs *QuerySet[T]) Difference(other *QuerySet[T], all bool) *QuerySet[T] {
	return qs.setOperation(query.SetDifference, other, all)
}

func (qs *QuerySet[T]) setOperation(kind query.SetOpKind, other *QuerySet[T], all bool) *QuerySet[T] {
	if qs == nil {
		return &QuerySet[T]{err: fmt.Errorf("foundry: set operation on nil queryset")}
	}
	next := qs.Clone()
	if next.err != nil {
		return next
	}
	if other == nil {
		next.err = fmt.Errorf("foundry: set operation needs another queryset")
		return next
	}
	if other.err != nil {
		next.err = other.err
		return next
	}
	if next.meta == nil || other.meta == nil || next.meta.Table != other.meta.Table {
		next.err = fmt.Errorf("foundry: set operations require querysets for the same model")
		return next
	}
	operand := other.selectStatement(other.meta.Fields)
	next.setOps = appendCopy(next.setOps, query.SetOp{Kind: kind, All: all, Query: operand})
	return next
}

// ArrayContains filters a PostgreSQL array field with @>.
func (qs *QuerySet[T]) ArrayContains(field string, values any) *QuerySet[T] {
	return qs.containerLookup(field, "@>", values)
}

// ArrayOverlap filters a PostgreSQL array field with &&.
func (qs *QuerySet[T]) ArrayOverlap(field string, values any) *QuerySet[T] {
	return qs.containerLookup(field, "&&", values)
}

// HStoreContains filters a PostgreSQL hstore field with @>.
func (qs *QuerySet[T]) HStoreContains(field string, values any) *QuerySet[T] {
	return qs.containerLookup(field, "@>", values)
}

// RangeContains filters a PostgreSQL range field with @>.
func (qs *QuerySet[T]) RangeContains(field string, value any) *QuerySet[T] {
	return qs.containerLookup(field, "@>", value)
}

func (qs *QuerySet[T]) containerLookup(field, operator string, value any) *QuerySet[T] {
	next := qs.Clone()
	if next.err != nil {
		return next
	}
	modelField := next.meta.FieldFor(field)
	if modelField == nil {
		next.err = errs.ImproperlyConfigured("foundry: %s has no field %q", next.meta.GoType.Name(), field)
		return next
	}
	next.conditions = appendCopy(next.conditions, query.Expr(query.Cmp{
		Op:    operator,
		Left:  query.Column{Name: modelField.Column},
		Right: query.Value{V: value},
	}))
	return next
}
