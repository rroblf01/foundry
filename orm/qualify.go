package orm

import "github.com/rroblf01/foundry/v3/internal/query"

// qualify prefixes every column of an expression with a table name. It is used
// as soon as a query can contain a join, where unqualified columns such as "id"
// would be ambiguous. Subqueries are left untouched: their columns belong to
// their own scope, except for the outer expression that links them.
func qualify(expr query.Expr, table string) query.Expr {
	if table == "" {
		return expr
	}
	return qualifyResolve(expr, func(string) string { return table })
}

func qualifyResolve(expr query.Expr, resolve func(string) string) query.Expr {
	return mapColumns(expr, func(column query.Column) query.Column {
		if column.Table == "" {
			return query.Column{Table: resolve(column.Name), Name: column.Name}
		}
		return column
	})
}

// mapColumns rewrites every column of an expression, leaving the inside of
// subqueries alone.
func mapColumns(expr query.Expr, mapping func(query.Column) query.Column) query.Expr {
	if expr == nil {
		return expr
	}
	switch e := expr.(type) {
	case query.Column:
		return mapping(e)
	case query.And:
		return query.And{Exprs: mapAllColumns(e.Exprs, mapping)}
	case query.Or:
		return query.Or{Exprs: mapAllColumns(e.Exprs, mapping)}
	case query.Not:
		return query.Not{Expr: mapColumns(e.Expr, mapping)}
	case query.Cmp:
		return query.Cmp{Op: e.Op, Left: mapColumns(e.Left, mapping), Right: mapColumns(e.Right, mapping)}
	case query.Bin:
		return query.Bin{Op: e.Op, Left: mapColumns(e.Left, mapping), Right: mapColumns(e.Right, mapping)}
	case query.IsNull:
		return query.IsNull{Expr: mapColumns(e.Expr, mapping), Not: e.Not}
	case query.In:
		return query.In{Expr: mapColumns(e.Expr, mapping), Values: mapAllColumns(e.Values, mapping), Not: e.Not}
	case query.Between:
		return query.Between{
			Expr: mapColumns(e.Expr, mapping),
			Low:  mapColumns(e.Low, mapping),
			High: mapColumns(e.High, mapping),
			Not:  e.Not,
		}
	case query.Like:
		return query.Like{
			Expr:        mapColumns(e.Expr, mapping),
			Pattern:     mapColumns(e.Pattern, mapping),
			Not:         e.Not,
			Insensitive: e.Insensitive,
			Escape:      e.Escape,
		}
	case query.Match:
		return query.Match{Expr: mapColumns(e.Expr, mapping), Query: mapColumns(e.Query, mapping), Not: e.Not}
	case query.Extract:
		return query.Extract{Part: e.Part, Expr: mapColumns(e.Expr, mapping)}
	case query.Cast:
		return query.Cast{Expr: mapColumns(e.Expr, mapping), Type: e.Type}
	case query.Func:
		return query.Func{Name: e.Name, Args: mapAllColumns(e.Args, mapping), Distinct: e.Distinct, Filter: mapColumns(e.Filter, mapping)}
	case query.InSubquery:
		return query.InSubquery{Expr: mapColumns(e.Expr, mapping), Query: e.Query, Not: e.Not}
	case query.ScalarSubquery:
		return e
	case query.Trunc:
		return query.Trunc{Part: e.Part, Expr: mapColumns(e.Expr, mapping)}
	case query.DateAdd:
		return query.DateAdd{Expr: mapColumns(e.Expr, mapping), Amount: e.Amount, Unit: e.Unit, Subtract: e.Subtract}
	case query.Window:
		result := query.Window{Expr: mapColumns(e.Expr, mapping), Frame: e.Frame}
		result.PartitionBy = mapAllColumns(e.PartitionBy, mapping)
		for _, order := range e.OrderBy {
			result.OrderBy = append(result.OrderBy, query.Order{
				Expr: mapColumns(order.Expr, mapping), Desc: order.Desc,
				NullsFirst: order.NullsFirst, NullsLast: order.NullsLast,
			})
		}
		return result
	case query.Case:
		result := query.Case{Else: mapColumns(e.Else, mapping)}
		for _, when := range e.Whens {
			result.Whens = append(result.Whens, query.CaseWhen{
				When: mapColumns(when.When, mapping), Then: mapColumns(when.Then, mapping),
			})
		}
		return result
	default:
		return expr
	}
}

func mapAllColumns(exprs []query.Expr, mapping func(query.Column) query.Column) []query.Expr {
	out := make([]query.Expr, len(exprs))
	for i, expr := range exprs {
		out[i] = mapColumns(expr, mapping)
	}
	return out
}

// aliasSelfReference gives a subquery over the outer query's own table an
// alias; otherwise the references to the outer row would read the inner one.
func aliasSelfReference(statement *query.Select, outerTable string) {
	if statement.From.Name != outerTable || statement.From.Alias != "" {
		return
	}
	const alias = "sub_self"
	statement.From.Alias = alias
	rename := func(column query.Column) query.Column {
		if column.Table == outerTable {
			column.Table = alias
		}
		return column
	}
	statement.Where = mapColumns(statement.Where, rename)
	for i := range statement.Columns {
		statement.Columns[i].Expr = mapColumns(statement.Columns[i].Expr, rename)
	}
	joins := append([]query.Join(nil), statement.Joins...)
	for i := range joins {
		joins[i].On = mapColumns(joins[i].On, rename)
	}
	statement.Joins = joins
}

func qualifyAll(exprs []query.Expr, table string) []query.Expr {
	return qualifyAllResolve(exprs, func(string) string { return table })
}

func qualifyAllResolve(exprs []query.Expr, resolve func(string) string) []query.Expr {
	out := make([]query.Expr, len(exprs))
	for i, expr := range exprs {
		out[i] = qualifyResolve(expr, resolve)
	}
	return out
}

func qualifyOrder(orders []query.Order, table string) []query.Order {
	return qualifyOrderResolve(orders, func(string) string { return table })
}

func qualifyOrderResolve(orders []query.Order, resolve func(string) string) []query.Order {
	out := make([]query.Order, len(orders))
	for i, order := range orders {
		out[i] = query.Order{Expr: qualifyResolve(order.Expr, resolve), Desc: order.Desc, NullsFirst: order.NullsFirst, NullsLast: order.NullsLast}
	}
	return out
}
