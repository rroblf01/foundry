package sqlite

import (
	"context"
	"strings"

	"github.com/rroblf01/foundry/v3/internal/query"
)

// boundSubquery is a subquery inside an UPDATE or DELETE. The row being
// written is its outer row, so it may be correlated.
type boundSubquery struct {
	db    *DB
	table string
	expr  query.Expr
}

func (b boundSubquery) eval(row map[string]any) (any, error) {
	current := newEvalRowWithCapacity(2*len(row), 0)
	for name, value := range row {
		current.set(name, value)
		current.set(b.table+"."+name, value)
	}
	engine := &selectEngine{db: b.db, ctx: context.Background()}
	return engine.eval(b.expr, current)
}

// bindSubqueries replaces the subqueries of a DML expression on table with
// nodes evalSQLExpr can evaluate.
func (db *DB) bindSubqueries(table string, expr sqlExpr, args []any) (sqlExpr, error) {
	var err error
	bind := func(child sqlExpr) sqlExpr {
		if err != nil {
			return child
		}
		var bound sqlExpr
		bound, err = db.bindSubqueries(table, child, args)
		return bound
	}
	switch typed := expr.(type) {
	case subqueryExpr, inSubqueryExpr, existsExpr:
		parser := &sqlParser{args: args}
		converted, convertErr := parser.sqlExprToQuery(typed, args)
		if convertErr != nil {
			return nil, convertErr
		}
		return boundSubquery{db: db, table: strings.ToLower(table), expr: converted}, nil
	case binaryExpr:
		typed.left, typed.right = bind(typed.left), bind(typed.right)
		return typed, err
	case notExpr:
		typed.expr = bind(typed.expr)
		return typed, err
	case isNullExpr:
		typed.expr = bind(typed.expr)
		return typed, err
	case inExpr:
		typed.expr = bind(typed.expr)
		list := make([]sqlExpr, len(typed.list))
		for i, item := range typed.list {
			list[i] = bind(item)
		}
		typed.list = list
		return typed, err
	case betweenExpr:
		typed.expr, typed.low, typed.high = bind(typed.expr), bind(typed.low), bind(typed.high)
		return typed, err
	case likeExpr:
		typed.expr, typed.pattern = bind(typed.expr), bind(typed.pattern)
		return typed, err
	case funcExpr:
		list := make([]sqlExpr, len(typed.args))
		for i, item := range typed.args {
			list[i] = bind(item)
		}
		typed.args = list
		return typed, err
	}
	return expr, nil
}
