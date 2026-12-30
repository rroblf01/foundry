package orm

import (
	"context"
	"fmt"
	"strings"

	"github.com/rroblf01/foundry/v3/errs"
	"github.com/rroblf01/foundry/v3/internal/query"
)

// Agg is an aggregate expression such as SUM(age) or COUNT(*).
type Agg struct {
	Func     string
	Field    string
	Alias    string
	Distinct bool
	Filter   *QExpr
}

// Where attaches an aggregate FILTER (WHERE ...) condition.
func (a Agg) Where(condition *QExpr) Agg {
	a.Filter = condition
	return a
}

// As renames the aggregate in the result map.
func (a Agg) As(alias string) Agg {
	a.Alias = alias
	return a
}

// Sum builds SUM(field).
func Sum(field string) Agg { return Agg{Func: "SUM", Field: field} }

// Avg builds AVG(field).
func Avg(field string) Agg { return Agg{Func: "AVG", Field: field} }

// Min builds MIN(field).
func Min(field string) Agg { return Agg{Func: "MIN", Field: field} }

// Max builds MAX(field).
func Max(field string) Agg { return Agg{Func: "MAX", Field: field} }

// CountAgg builds COUNT(field); an empty field means COUNT(*).
func CountAgg(field string) Agg { return Agg{Func: "COUNT", Field: field} }

// Aggregate runs the aggregate expressions over the filtered rows and returns
// their values keyed by alias.
func (qs *QuerySet[T]) Aggregate(ctx context.Context, aggregates ...Agg) (map[string]any, error) {
	if qs.err != nil {
		return nil, qs.err
	}
	if len(aggregates) == 0 {
		return nil, errs.ImproperlyConfigured("foundry: Aggregate needs at least one expression")
	}
	connection, err := database(ctx, qs.alias)
	if err != nil {
		return nil, err
	}

	columns := make([]query.SelectColumn, 0, len(aggregates))
	aliases := make([]string, 0, len(aggregates))
	for _, aggregate := range aggregates {
		expr, alias, err := qs.meta.aggregateExpr(aggregate)
		if err != nil {
			return nil, err
		}
		columns = append(columns, query.SelectColumn{
			Expr:  qs.meta.qualify(expr),
			Alias: alias,
		})
		aliases = append(aliases, alias)
	}

	statement := qs.withoutOrderJoins().selectStatement(nil)
	statement.Columns = columns
	statement.OrderBy = nil
	statement.Limit = nil
	statement.Offset = 0
	statement.Distinct = false

	rows, err := runSelect(ctx, connection, statement)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	if !rows.Next() {
		return nil, fmt.Errorf("foundry: aggregate on %s returned no rows", qs.meta.Table)
	}
	values := make([]any, len(aliases))
	destinations := make([]any, len(aliases))
	for i := range values {
		destinations[i] = &values[i]
	}
	if err := rows.Scan(destinations...); err != nil {
		return nil, err
	}
	result := make(map[string]any, len(aliases))
	for i, alias := range aliases {
		result[alias] = values[i]
	}
	return result, nil
}

func (m *ModelMeta) aggregateExpr(aggregate Agg) (query.Expr, string, error) {
	if aggregate.Func == "" {
		return nil, "", errs.ImproperlyConfigured("foundry: aggregate without a function")
	}
	var args []query.Expr
	var alias string
	if aggregate.Field == "" {
		if aggregate.Func != "COUNT" {
			return nil, "", errs.ImproperlyConfigured("foundry: %s needs a field", aggregate.Func)
		}
		args = []query.Expr{query.Star{}}
		alias = "count"
	} else {
		field := m.FieldFor(aggregate.Field)
		if field == nil {
			return nil, "", errs.ImproperlyConfigured(
				"foundry: %s has no field %q", m.GoType.Name(), aggregate.Field)
		}
		args = []query.Expr{query.Column{Name: field.Column}}
		alias = strings.ToLower(aggregate.Func) + "_" + field.Column
	}
	if aggregate.Alias != "" {
		alias = aggregate.Alias
	}
	var filter query.Expr
	if aggregate.Filter != nil {
		built, err := aggregate.Filter.build(m)
		if err != nil {
			return nil, "", err
		}
		filter = m.qualify(built)
	}
	return query.Func{
		Name:     aggregate.Func,
		Args:     args,
		Distinct: aggregate.Distinct,
		Filter:   filter,
	}, alias, nil
}
