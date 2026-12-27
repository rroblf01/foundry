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
	if expr == nil {
		return expr
	}
	switch e := expr.(type) {
	case query.Column:
		if e.Table == "" {
			return query.Column{Table: resolve(e.Name), Name: e.Name}
		}
		return e
	case query.And:
		return query.And{Exprs: qualifyAllResolve(e.Exprs, resolve)}
	case query.Or:
		return query.Or{Exprs: qualifyAllResolve(e.Exprs, resolve)}
	case query.Not:
		return query.Not{Expr: qualifyResolve(e.Expr, resolve)}
	case query.Cmp:
		return query.Cmp{Op: e.Op, Left: qualifyResolve(e.Left, resolve), Right: qualifyResolve(e.Right, resolve)}
	case query.Bin:
		return query.Bin{Op: e.Op, Left: qualifyResolve(e.Left, resolve), Right: qualifyResolve(e.Right, resolve)}
	case query.IsNull:
		return query.IsNull{Expr: qualifyResolve(e.Expr, resolve), Not: e.Not}
	case query.In:
		return query.In{Expr: qualifyResolve(e.Expr, resolve), Values: qualifyAllResolve(e.Values, resolve), Not: e.Not}
	case query.Between:
		return query.Between{
			Expr: qualifyResolve(e.Expr, resolve),
			Low:  qualifyResolve(e.Low, resolve),
			High: qualifyResolve(e.High, resolve),
			Not:  e.Not,
		}
	case query.Like:
		return query.Like{
			Expr:        qualifyResolve(e.Expr, resolve),
			Pattern:     qualifyResolve(e.Pattern, resolve),
			Not:         e.Not,
			Insensitive: e.Insensitive,
			Escape:      e.Escape,
		}
	case query.Match:
		return query.Match{Expr: qualifyResolve(e.Expr, resolve), Query: qualifyResolve(e.Query, resolve), Not: e.Not}
	case query.Extract:
		return query.Extract{Part: e.Part, Expr: qualifyResolve(e.Expr, resolve)}
	case query.Cast:
		return query.Cast{Expr: qualifyResolve(e.Expr, resolve), Type: e.Type}
	case query.Func:
		return query.Func{Name: e.Name, Args: qualifyAllResolve(e.Args, resolve), Distinct: e.Distinct, Filter: qualifyResolve(e.Filter, resolve)}
	case query.InSubquery:
		return query.InSubquery{Expr: qualifyResolve(e.Expr, resolve), Query: e.Query, Not: e.Not}
	case query.ScalarSubquery:
		return e
	case query.Trunc:
		return query.Trunc{Part: e.Part, Expr: qualifyResolve(e.Expr, resolve)}
	case query.DateAdd:
		return query.DateAdd{Expr: qualifyResolve(e.Expr, resolve), Amount: e.Amount, Unit: e.Unit, Subtract: e.Subtract}
	case query.Window:
		result := query.Window{Expr: qualifyResolve(e.Expr, resolve), Frame: e.Frame}
		result.PartitionBy = qualifyAllResolve(e.PartitionBy, resolve)
		for _, order := range e.OrderBy {
			result.OrderBy = append(result.OrderBy, query.Order{
				Expr: qualifyResolve(order.Expr, resolve), Desc: order.Desc,
				NullsFirst: order.NullsFirst, NullsLast: order.NullsLast,
			})
		}
		return result
	case query.Case:
		result := query.Case{Else: qualifyResolve(e.Else, resolve)}
		for _, when := range e.Whens {
			result.Whens = append(result.Whens, query.CaseWhen{
				When: qualifyResolve(when.When, resolve), Then: qualifyResolve(when.Then, resolve),
			})
		}
		return result
	default:
		return expr
	}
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
