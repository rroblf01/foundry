package orm

import "github.com/rroblf01/foundry/v2/internal/query"

// qualify prefixes every column of an expression with a table name. It is used
// as soon as a query can contain a join, where unqualified columns such as "id"
// would be ambiguous. Subqueries are left untouched: their columns belong to
// their own scope, except for the outer expression that links them.
func qualify(expr query.Expr, table string) query.Expr {
	if expr == nil || table == "" {
		return expr
	}
	switch e := expr.(type) {
	case query.Column:
		if e.Table == "" {
			return query.Column{Table: table, Name: e.Name}
		}
		return e
	case query.And:
		return query.And{Exprs: qualifyAll(e.Exprs, table)}
	case query.Or:
		return query.Or{Exprs: qualifyAll(e.Exprs, table)}
	case query.Not:
		return query.Not{Expr: qualify(e.Expr, table)}
	case query.Cmp:
		return query.Cmp{Op: e.Op, Left: qualify(e.Left, table), Right: qualify(e.Right, table)}
	case query.Bin:
		return query.Bin{Op: e.Op, Left: qualify(e.Left, table), Right: qualify(e.Right, table)}
	case query.IsNull:
		return query.IsNull{Expr: qualify(e.Expr, table), Not: e.Not}
	case query.In:
		return query.In{Expr: qualify(e.Expr, table), Values: qualifyAll(e.Values, table), Not: e.Not}
	case query.Between:
		return query.Between{
			Expr: qualify(e.Expr, table),
			Low:  qualify(e.Low, table),
			High: qualify(e.High, table),
			Not:  e.Not,
		}
	case query.Like:
		return query.Like{
			Expr:        qualify(e.Expr, table),
			Pattern:     qualify(e.Pattern, table),
			Not:         e.Not,
			Insensitive: e.Insensitive,
			Escape:      e.Escape,
		}
	case query.Extract:
		return query.Extract{Part: e.Part, Expr: qualify(e.Expr, table)}
	case query.Cast:
		return query.Cast{Expr: qualify(e.Expr, table), Type: e.Type}
	case query.Func:
		return query.Func{Name: e.Name, Args: qualifyAll(e.Args, table), Distinct: e.Distinct, Filter: qualify(e.Filter, table)}
	case query.InSubquery:
		return query.InSubquery{Expr: qualify(e.Expr, table), Query: e.Query, Not: e.Not}
	case query.ScalarSubquery:
		return e
	case query.Trunc:
		return query.Trunc{Part: e.Part, Expr: qualify(e.Expr, table)}
	case query.DateAdd:
		return query.DateAdd{Expr: qualify(e.Expr, table), Amount: e.Amount, Unit: e.Unit, Subtract: e.Subtract}
	case query.Window:
		result := query.Window{Expr: qualify(e.Expr, table), Frame: e.Frame}
		result.PartitionBy = qualifyAll(e.PartitionBy, table)
		for _, order := range e.OrderBy {
			result.OrderBy = append(result.OrderBy, query.Order{Expr: qualify(order.Expr, table), Desc: order.Desc})
		}
		return result
	case query.Case:
		result := query.Case{Else: qualify(e.Else, table)}
		for _, when := range e.Whens {
			result.Whens = append(result.Whens, query.CaseWhen{
				When: qualify(when.When, table), Then: qualify(when.Then, table),
			})
		}
		return result
	default:
		return expr
	}
}

func qualifyAll(exprs []query.Expr, table string) []query.Expr {
	out := make([]query.Expr, len(exprs))
	for i, expr := range exprs {
		out[i] = qualify(expr, table)
	}
	return out
}

func qualifyOrder(orders []query.Order, table string) []query.Order {
	out := make([]query.Order, len(orders))
	for i, order := range orders {
		out[i] = query.Order{Expr: qualify(order.Expr, table), Desc: order.Desc}
	}
	return out
}
