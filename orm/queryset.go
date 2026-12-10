package orm

import (
	"context"
	"fmt"
	"reflect"
	"strings"

	"github.com/rroblf01/foundry/errs"
	"github.com/rroblf01/foundry/internal/query"
)

// QuerySet is a lazy query over a model, the counterpart of Django's
// QuerySet. Build it with foundry.Objects[T]() and chain filters before
// running it with All, Get, Count and friends.
type QuerySet[T any] struct {
	meta        *ModelMeta
	conditions  []query.Expr
	ordering    []query.Order
	orderingSet bool
	limit       *int64
	offset      int64
	distinct    bool
	only        []*Field
	alias       string
	err         error

	selectRelated []string
	prefetchNames []string
	groupBy       []*Field
}

// Objects returns the base queryset for a model.
func Objects[T any]() *QuerySet[T] {
	meta, err := metaFor[T]()
	return &QuerySet[T]{meta: meta, err: err}
}

// Clone returns a copy of the queryset. It is safe to keep and extend a base
// queryset because every chain method also clones.
func (qs *QuerySet[T]) Clone() *QuerySet[T] {
	next := *qs
	next.conditions = append([]query.Expr(nil), qs.conditions...)
	next.ordering = append([]query.Order(nil), qs.ordering...)
	next.only = append([]*Field(nil), qs.only...)
	next.selectRelated = append([]string(nil), qs.selectRelated...)
	next.prefetchNames = append([]string(nil), qs.prefetchNames...)
	next.groupBy = append([]*Field(nil), qs.groupBy...)
	return &next
}

// Filter adds AND-ed conditions. Arguments alternate lookup and value:
//
//	Filter("published", true, "age__gte", 18)
func (qs *QuerySet[T]) Filter(pairs ...any) *QuerySet[T] {
	next := qs.Clone()
	if next.err != nil {
		return next
	}
	exprs, err := next.meta.pairsToExpr(pairs)
	if err != nil {
		next.err = err
		return next
	}
	for _, expr := range exprs {
		next.conditions = append(next.conditions, qualify(expr, next.meta.Table))
	}
	return next
}

// Exclude keeps rows that do NOT match the conditions.
func (qs *QuerySet[T]) Exclude(pairs ...any) *QuerySet[T] {
	next := qs.Clone()
	if next.err != nil {
		return next
	}
	exprs, err := next.meta.pairsToExpr(pairs)
	if err != nil {
		next.err = err
		return next
	}
	next.conditions = append(next.conditions, qualify(query.Not{Expr: andAll(exprs)}, next.meta.Table))
	return next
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
		next.conditions = append(next.conditions, qualify(expr, next.meta.Table))
	}
	return next
}

// OrderBy overrides the ordering. Prefix a name with "-" for descending:
//
//	OrderBy("-created", "title")
func (qs *QuerySet[T]) OrderBy(names ...string) *QuerySet[T] {
	next := qs.Clone()
	if next.err != nil {
		return next
	}
	terms, err := next.meta.OrderTerms(names)
	if err != nil {
		next.err = err
		return next
	}
	next.ordering = terms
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
		fields = append([]*Field{next.meta.PK}, fields...)
	}
	next.only = fields
	return next
}

// SelectRelated eager-loads foreign keys with a LEFT JOIN.
func (qs *QuerySet[T]) SelectRelated(names ...string) *QuerySet[T] {
	next := qs.Clone()
	next.selectRelated = append(next.selectRelated, names...)
	return next
}

// PrefetchRelated loads the given relations in additional queries.
func (qs *QuerySet[T]) PrefetchRelated(names ...string) *QuerySet[T] {
	next := qs.Clone()
	next.prefetchNames = append(next.prefetchNames, names...)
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
	statement.Joins = joins
	statement.Columns = append(statement.Columns, relatedColumns...)
	sql, args, err := query.Compile(connection.Dialect(), statement)
	if err != nil {
		return nil, err
	}
	rows, err := connection.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var items []T
	for rows.Next() {
		item := new(T)
		value := reflect.ValueOf(item).Elem()
		if len(plans) == 0 {
			err = qs.meta.scanFields(rows, value, fields)
		} else {
			err = qs.meta.scanJoined(rows, value, fields, plans)
		}
		if err != nil {
			return nil, err
		}
		items = append(items, *item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(qs.prefetchNames) > 0 {
		if err := qs.prefetch(ctx, items); err != nil {
			return nil, err
		}
	}
	return items, nil
}

// First returns the first row or ErrDoesNotExist.
func (qs *QuerySet[T]) First(ctx context.Context) (*T, error) {
	next := qs.Clone()
	one := int64(1)
	next.limit = &one
	if !next.orderingSet && len(next.meta.Ordering) == 0 {
		next.ordering = []query.Order{{Expr: query.Column{Name: next.meta.PK.Column}}}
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
	if next.orderingSet {
		for i := range next.ordering {
			next.ordering[i].Desc = !next.ordering[i].Desc
		}
		return next
	}
	terms := next.effectiveOrder()
	if len(terms) > 0 {
		for i := range terms {
			terms[i].Desc = !terms[i].Desc
		}
		next.ordering = terms
		next.orderingSet = true
		return next
	}
	next.ordering = []query.Order{{Expr: query.Column{Name: next.meta.PK.Column}, Desc: true}}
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

// Count returns the number of matching rows, ignoring limit and offset.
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
		count = query.Func{
			Name:     "COUNT",
			Args:     []query.Expr{query.Column{Name: qs.meta.PK.Column}},
			Distinct: true,
		}
	}
	statement := qs.selectStatement(nil)
	statement.Columns = []query.SelectColumn{{Expr: count}}
	statement.OrderBy = nil
	statement.Limit = nil
	statement.Offset = 0
	sql, args, err := query.Compile(connection.Dialect(), statement)
	if err != nil {
		return 0, err
	}
	rows, err := connection.Query(ctx, sql, args...)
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
	return total, nil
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
	sql, args, err := query.Compile(connection.Dialect(), statement)
	if err != nil {
		return false, err
	}
	rows, err := connection.Query(ctx, sql, args...)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	return rows.Next(), nil
}

// Values returns rows as maps keyed by column name.
func (qs *QuerySet[T]) Values(ctx context.Context, names ...string) ([]map[string]any, error) {
	fields, rows, err := qs.valueRows(ctx, names)
	if err != nil {
		return nil, err
	}
	out := make([]map[string]any, 0, len(rows))
	for _, values := range rows {
		record := make(map[string]any, len(fields))
		for i, field := range fields {
			record[field.Column] = values[i]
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

func (qs *QuerySet[T]) valueRows(ctx context.Context, names []string) ([]*Field, [][]any, error) {
	if qs.err != nil {
		return nil, nil, qs.err
	}
	fields, err := qs.meta.fieldsByName(names)
	if err != nil {
		return nil, nil, err
	}
	connection, err := database(ctx, qs.alias)
	if err != nil {
		return nil, nil, err
	}
	statement := qs.selectStatement(fields)
	sql, args, err := query.Compile(connection.Dialect(), statement)
	if err != nil {
		return nil, nil, err
	}
	result, err := connection.Query(ctx, sql, args...)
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
		rows = append(rows, values)
	}
	if err := result.Err(); err != nil {
		return nil, nil, err
	}
	return fields, rows, nil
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
	statement := &query.Update{
		Table: query.Table{Name: qs.meta.Table},
		Sets:  assignments,
		Where: andAll(qs.conditions),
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
	connection, err := database(ctx, qs.alias)
	if err != nil {
		return 0, err
	}
	statement := &query.Delete{
		Table: query.Table{Name: qs.meta.Table},
		Where: andAll(qs.conditions),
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

func (qs *QuerySet[T]) selectStatement(fields []*Field) *query.Select {
	statement := &query.Select{
		Distinct: qs.distinct,
		From:     query.Table{Name: qs.meta.Table},
		Where:    andAll(qs.conditions),
		OrderBy:  qs.effectiveOrder(),
		Limit:    qs.limit,
		Offset:   qs.offset,
	}
	for _, field := range fields {
		statement.Columns = append(statement.Columns, query.SelectColumn{
			Expr: query.Column{Table: qs.meta.Table, Name: field.Column},
		})
	}
	statement.OrderBy = qualifyOrder(statement.OrderBy, qs.meta.Table)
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
		field := m.FieldFor(strings.SplitN(name, "__", 2)[0])
		if field == nil {
			return nil, errs.ImproperlyConfigured("foundry: %s has no field %q", m.GoType.Name(), name)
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
	switch typed := value.(type) {
	case *FExpr:
		expr, err := typed.build(m)
		if err != nil {
			return query.Assignment{}, err
		}
		return query.Assignment{Column: field.Column, Value: expr}, nil
	case FRef:
		column, err := m.Column(typed.Name)
		if err != nil {
			return query.Assignment{}, err
		}
		return query.Assignment{Column: field.Column, Value: column}, nil
	case *FRef:
		column, err := m.Column(typed.Name)
		if err != nil {
			return query.Assignment{}, err
		}
		return query.Assignment{Column: field.Column, Value: column}, nil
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
