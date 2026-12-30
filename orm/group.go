package orm

import (
	"context"

	"github.com/rroblf01/foundry/v3/errs"
	"github.com/rroblf01/foundry/v3/internal/query"
)

// GroupBy groups the rows by the given fields for Annotate.
func (qs *QuerySet[T]) GroupBy(names ...string) *QuerySet[T] {
	next := qs.Clone()
	if next.err != nil {
		return next
	}
	fields, err := next.meta.fieldsByName(names)
	if err != nil {
		next.err = err
		return next
	}
	for _, field := range fields {
		if field.Relation == ManyToMany {
			next.err = errs.ImproperlyConfigured(
				"foundry: cannot group by the many-to-many field %q", field.GoName)
			return next
		}
	}
	next.groupBy = fields
	next.groupingSets = nil
	return next
}

// GroupByRollup groups by every prefix of names, from the full list down to
// the empty set.
func (qs *QuerySet[T]) GroupByRollup(names ...string) *QuerySet[T] {
	next := qs.Clone()
	if next.err != nil {
		return next
	}
	fields, err := next.groupFields(names)
	if err != nil {
		next.err = err
		return next
	}
	sets := make([][]*Field, 0, len(fields)+1)
	for length := len(fields); length >= 0; length-- {
		sets = append(sets, append([]*Field(nil), fields[:length]...))
	}
	next.groupBy = nil
	next.groupingSets = sets
	return next
}

// GroupByCube groups by every subset of names.
func (qs *QuerySet[T]) GroupByCube(names ...string) *QuerySet[T] {
	next := qs.Clone()
	if next.err != nil {
		return next
	}
	fields, err := next.groupFields(names)
	if err != nil {
		next.err = err
		return next
	}
	if len(fields) > 12 {
		next.err = errs.ImproperlyConfigured("foundry: GroupByCube supports at most 12 fields")
		return next
	}
	sets := make([][]*Field, 0, 1<<len(fields))
	for mask := 0; mask < 1<<len(fields); mask++ {
		set := make([]*Field, 0, len(fields))
		for index, field := range fields {
			if mask&(1<<index) != 0 {
				set = append(set, field)
			}
		}
		sets = append(sets, set)
	}
	next.groupBy = nil
	next.groupingSets = sets
	return next
}

// GroupByGroupingSets groups by the explicit sets of field names.
func (qs *QuerySet[T]) GroupByGroupingSets(sets ...[]string) *QuerySet[T] {
	next := qs.Clone()
	if next.err != nil {
		return next
	}
	if len(sets) == 0 {
		next.err = errs.ImproperlyConfigured("foundry: GroupByGroupingSets needs at least one set")
		return next
	}
	result := make([][]*Field, 0, len(sets))
	for _, names := range sets {
		fields, err := next.groupFields(names)
		if err != nil {
			next.err = err
			return next
		}
		result = append(result, fields)
	}
	next.groupBy = nil
	next.groupingSets = result
	return next
}

func (qs *QuerySet[T]) effectiveGroupingSets() [][]*Field {
	if len(qs.groupingSets) > 0 {
		return qs.groupingSets
	}
	if len(qs.groupBy) > 0 {
		return [][]*Field{qs.groupBy}
	}
	return nil
}

func (qs *QuerySet[T]) allGroupFields() []*Field {
	sets := qs.effectiveGroupingSets()
	seen := make(map[string]bool)
	var out []*Field
	for _, set := range sets {
		for _, field := range set {
			if !seen[field.GoName] {
				seen[field.GoName] = true
				out = append(out, field)
			}
		}
	}
	return out
}

func (qs *QuerySet[T]) groupFields(names []string) ([]*Field, error) {
	if len(names) == 0 {
		return nil, nil
	}
	fields, err := qs.meta.fieldsByName(names)
	if err != nil {
		return nil, err
	}
	for _, field := range fields {
		if field.Relation == ManyToMany {
			return nil, errs.ImproperlyConfigured(
				"foundry: cannot group by the many-to-many field %q", field.GoName)
		}
	}
	return fields, nil
}

// Annotate computes aggregates grouped by the fields selected with GroupBy.
// Without GroupBy it behaves like Aggregate and returns a single record.
//
//	rows, err := foundry.Objects[Post]().
//		GroupBy("Author").
//		Annotate(ctx, foundry.Count("ID").As("posts"))
func (qs *QuerySet[T]) Annotate(ctx context.Context, aggregates ...Agg) ([]map[string]any, error) {
	if qs.err != nil {
		return nil, qs.err
	}
	if len(qs.groupBy) == 0 && len(qs.groupingSets) == 0 {
		record, err := qs.Aggregate(ctx, aggregates...)
		if err != nil {
			return nil, err
		}
		return []map[string]any{record}, nil
	}
	if len(qs.orderJoins.joins) > 0 {
		return nil, errs.ImproperlyConfigured("foundry: a grouped query cannot be ordered by a related field")
	}
	connection, err := database(ctx, qs.alias)
	if err != nil {
		return nil, err
	}

	groupFields := qs.allGroupFields()
	columns := make([]query.SelectColumn, 0, len(groupFields)+len(aggregates))
	keys := make([]string, 0, len(groupFields)+len(aggregates))
	for _, field := range groupFields {
		columns = append(columns, query.SelectColumn{
			Expr:  query.Column{Table: qs.meta.Table, Name: field.Column},
			Alias: field.Column,
		})
		keys = append(keys, field.Column)
	}
	for _, aggregate := range aggregates {
		expr, alias, err := qs.meta.aggregateExpr(aggregate)
		if err != nil {
			return nil, err
		}
		columns = append(columns, query.SelectColumn{
			Expr:  qs.meta.qualify(expr),
			Alias: alias,
		})
		keys = append(keys, alias)
	}

	statement := qs.selectStatement(nil)
	statement.Columns = columns
	if len(qs.groupingSets) > 0 {
		statement.GroupingSets = make([][]query.Expr, 0, len(qs.groupingSets))
		for _, set := range qs.groupingSets {
			exprs := make([]query.Expr, 0, len(set))
			for _, field := range set {
				exprs = append(exprs, query.Column{Table: qs.meta.Table, Name: field.Column})
			}
			statement.GroupingSets = append(statement.GroupingSets, exprs)
		}
	} else {
		groupExprs := make([]query.Expr, 0, len(qs.groupBy))
		for _, field := range qs.groupBy {
			groupExprs = append(groupExprs, query.Column{Table: qs.meta.Table, Name: field.Column})
		}
		statement.GroupBy = groupExprs
	}
	if qs.orderingSet {
		statement.OrderBy = qualifyOrder(qs.ordering, qs.meta.Table)
	} else {
		statement.OrderBy = nil
	}
	statement.Limit = qs.limit
	statement.Offset = qs.offset
	statement.Distinct = false

	rows, err := runSelect(ctx, connection, statement)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []map[string]any
	for rows.Next() {
		values := make([]any, len(keys))
		destinations := make([]any, len(keys))
		for i := range values {
			destinations[i] = &values[i]
		}
		if err := rows.Scan(destinations...); err != nil {
			return nil, err
		}
		record := make(map[string]any, len(keys))
		for i, key := range keys {
			record[key] = values[i]
		}
		out = append(out, record)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if out == nil {
		return []map[string]any{}, nil
	}
	return out, nil
}
