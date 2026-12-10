package orm

import (
	"context"

	"github.com/rroblf01/foundry/errs"
	"github.com/rroblf01/foundry/internal/query"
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
	return next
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
	if len(qs.groupBy) == 0 {
		record, err := qs.Aggregate(ctx, aggregates...)
		if err != nil {
			return nil, err
		}
		return []map[string]any{record}, nil
	}
	connection, err := database(ctx, qs.alias)
	if err != nil {
		return nil, err
	}

	columns := make([]query.SelectColumn, 0, len(qs.groupBy)+len(aggregates))
	keys := make([]string, 0, len(qs.groupBy)+len(aggregates))
	groupExprs := make([]query.Expr, 0, len(qs.groupBy))
	for _, field := range qs.groupBy {
		columns = append(columns, query.SelectColumn{
			Expr:  query.Column{Table: qs.meta.Table, Name: field.Column},
			Alias: field.Column,
		})
		keys = append(keys, field.Column)
		groupExprs = append(groupExprs, query.Column{Table: qs.meta.Table, Name: field.Column})
	}
	for _, aggregate := range aggregates {
		expr, alias, err := qs.meta.aggregateExpr(aggregate)
		if err != nil {
			return nil, err
		}
		columns = append(columns, query.SelectColumn{
			Expr:  qualify(expr, qs.meta.Table),
			Alias: alias,
		})
		keys = append(keys, alias)
	}

	statement := qs.selectStatement(nil)
	statement.Columns = columns
	statement.GroupBy = groupExprs
	if qs.orderingSet {
		statement.OrderBy = qualifyOrder(qs.ordering, qs.meta.Table)
	} else {
		statement.OrderBy = nil
	}
	statement.Limit = qs.limit
	statement.Offset = qs.offset
	statement.Distinct = false

	sql, args, err := query.Compile(connection.Dialect(), statement)
	if err != nil {
		return nil, err
	}
	rows, err := connection.Query(ctx, sql, args...)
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
