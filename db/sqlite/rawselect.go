package sqlite

import (
	"fmt"
	"strings"

	"github.com/rroblf01/foundry/internal/query"
)

// reservedSelectWords are keywords that end an expression or alias in a
// SELECT statement. They are used by the small SQL front end below.
var reservedSelectWords = map[string]bool{
	"FROM": true, "WHERE": true, "GROUP": true, "ORDER": true,
	"LIMIT": true, "OFFSET": true, "HAVING": true, "UNION": true,
	"INTERSECT": true, "EXCEPT": true, "JOIN": true, "INNER": true,
	"LEFT": true, "RIGHT": true, "CROSS": true, "ON": true, "USING": true,
	"AND": true, "OR": true, "ASC": true, "DESC": true, "NULLS": true,
	"WINDOW": true,
}

func (p *sqlParser) callArguments() ([]sqlExpr, bool, error) {
	distinct := p.acceptKeyword("DISTINCT")
	if p.acceptPunct(")") {
		return nil, distinct, nil
	}
	if p.acceptPunct("*") {
		if err := p.expectPunct(")"); err != nil {
			return nil, false, err
		}
		return []sqlExpr{starExpr{}}, false, nil
	}
	var args []sqlExpr
	for {
		value, err := p.expression()
		if err != nil {
			return nil, false, err
		}
		args = append(args, value)
		if p.acceptPunct(")") {
			break
		}
		if err := p.expectPunct(","); err != nil {
			return nil, false, err
		}
	}
	return args, distinct, nil
}

func (p *sqlParser) createIndex(unique bool) (any, error) {
	statement := &createIndexStmt{unique: unique}
	if p.acceptKeyword("IF") {
		if err := p.expectKeyword("NOT"); err != nil {
			return nil, err
		}
		if err := p.expectKeyword("EXISTS"); err != nil {
			return nil, err
		}
		statement.ifNotExists = true
	}
	name, err := p.identifier()
	if err != nil {
		return nil, err
	}
	statement.name = name
	if err := p.expectKeyword("ON"); err != nil {
		return nil, err
	}
	table, err := p.identifier()
	if err != nil {
		return nil, err
	}
	statement.table = table
	if err := p.expectPunct("("); err != nil {
		return nil, err
	}
	for {
		column, err := p.identifier()
		if err != nil {
			return nil, err
		}
		statement.columns = append(statement.columns, column)
		// SQLite accepts ASC/DESC per column; the engine stores plain columns.
		p.acceptKeyword("ASC")
		p.acceptKeyword("DESC")
		if p.acceptPunct(")") {
			break
		}
		if err := p.expectPunct(","); err != nil {
			return nil, err
		}
	}
	if p.acceptKeyword("WHERE") {
		return nil, fmt.Errorf("%w: partial indexes", ErrNotSupported)
	}
	if p.current().kind != tokEOF && !p.isPunct(";") {
		return nil, fmt.Errorf("%w: CREATE INDEX clause %q", ErrNotSupported, p.current().text)
	}
	return statement, nil
}

func (p *sqlParser) dropIndex() (any, error) {
	statement := &dropIndexStmt{}
	if p.acceptKeyword("IF") {
		if err := p.expectKeyword("EXISTS"); err != nil {
			return nil, err
		}
		statement.ifExists = true
	}
	name, err := p.identifier()
	if err != nil {
		return nil, err
	}
	statement.name = name
	return statement, nil
}

func (p *sqlParser) selectStatement() (any, error) {
	p.advance() // SELECT
	statement := &selectStmt{}
	if p.acceptKeyword("DISTINCT") {
		statement.distinct = true
	}
	for {
		column, err := p.selectColumn()
		if err != nil {
			return nil, err
		}
		statement.columns = append(statement.columns, column)
		if !p.acceptPunct(",") {
			break
		}
	}
	if p.acceptKeyword("FROM") {
		table, err := p.identifier()
		if err != nil {
			return nil, err
		}
		statement.from = table
		statement.alias = p.optionalAlias()
		for {
			join, ok, err := p.selectJoin()
			if err != nil {
				return nil, err
			}
			if !ok {
				break
			}
			statement.joins = append(statement.joins, join)
		}
	}
	if p.acceptKeyword("WHERE") {
		where, err := p.expression()
		if err != nil {
			return nil, err
		}
		statement.where = where
	}
	if p.acceptKeyword("GROUP") {
		if err := p.expectKeyword("BY"); err != nil {
			return nil, err
		}
		groupBy, err := p.selectExpressionList()
		if err != nil {
			return nil, err
		}
		statement.groupBy = groupBy
	}
	if p.acceptKeyword("HAVING") {
		having, err := p.expression()
		if err != nil {
			return nil, err
		}
		statement.having = having
	}
	if p.acceptKeyword("ORDER") {
		if err := p.expectKeyword("BY"); err != nil {
			return nil, err
		}
		for {
			value, err := p.expression()
			if err != nil {
				return nil, err
			}
			order := selectOrderStmt{expr: value}
			if p.acceptKeyword("DESC") {
				order.desc = true
			} else {
				p.acceptKeyword("ASC")
			}
			if p.acceptKeyword("NULLS") {
				switch {
				case p.acceptKeyword("FIRST"):
					order.nullsFirst = true
				case p.acceptKeyword("LAST"):
					order.nullsLast = true
				default:
					return nil, fmt.Errorf("%w: NULLS expects FIRST or LAST", ErrInvalidFormat)
				}
			}
			statement.orderBy = append(statement.orderBy, order)
			if !p.acceptPunct(",") {
				break
			}
		}
	}
	if p.acceptKeyword("LIMIT") {
		value, err := p.expression()
		if err != nil {
			return nil, err
		}
		if p.acceptPunct(",") {
			count, err := p.expression()
			if err != nil {
				return nil, err
			}
			offset, err := positiveLimit(value, p.args)
			if err != nil {
				return nil, err
			}
			limit, err := positiveLimit(count, p.args)
			if err != nil {
				return nil, err
			}
			statement.offset = offset
			statement.limit = &limit
		} else {
			limit, omit, err := positiveLimitOrAll(value, p.args)
			if err != nil {
				return nil, err
			}
			if !omit {
				statement.limit = &limit
			}
		}
	}
	if p.acceptKeyword("OFFSET") {
		value, err := p.expression()
		if err != nil {
			return nil, err
		}
		offset, err := positiveLimit(value, p.args)
		if err != nil {
			return nil, err
		}
		statement.offset = offset
	}
	if p.current().kind != tokEOF && !p.isPunct(";") {
		return nil, fmt.Errorf("%w: SELECT clause %q", ErrNotSupported, p.current().text)
	}
	return statement, nil
}

func (p *sqlParser) selectColumn() (selectColumnStmt, error) {
	if p.acceptPunct("*") {
		return selectColumnStmt{expr: starExpr{}}, nil
	}
	value, err := p.expression()
	if err != nil {
		return selectColumnStmt{}, err
	}
	column := selectColumnStmt{expr: value}
	if p.acceptKeyword("AS") {
		alias, err := p.identifier()
		if err != nil {
			return selectColumnStmt{}, err
		}
		column.alias = alias
	} else if p.current().kind == tokIdent && !reservedSelectWords[strings.ToUpper(p.current().text)] {
		column.alias = p.advance().text
	}
	return column, nil
}

func (p *sqlParser) optionalAlias() string {
	if p.acceptKeyword("AS") {
		alias, _ := p.identifier()
		return alias
	}
	if p.current().kind == tokIdent && !reservedSelectWords[strings.ToUpper(p.current().text)] {
		return p.advance().text
	}
	return ""
}

func (p *sqlParser) selectJoin() (selectJoinStmt, bool, error) {
	join := selectJoinStmt{}
	switch {
	case p.acceptKeyword("JOIN"):
		join.kind = "INNER"
	case p.acceptKeyword("INNER"):
		if err := p.expectKeyword("JOIN"); err != nil {
			return join, false, err
		}
		join.kind = "INNER"
	case p.acceptKeyword("LEFT"):
		p.acceptKeyword("OUTER")
		if err := p.expectKeyword("JOIN"); err != nil {
			return join, false, err
		}
		join.kind = "LEFT"
	case p.acceptKeyword("CROSS"):
		if err := p.expectKeyword("JOIN"); err != nil {
			return join, false, err
		}
		join.kind = "CROSS"
	case p.isKeyword("RIGHT"):
		return join, false, fmt.Errorf("%w: RIGHT JOIN", ErrNotSupported)
	default:
		return join, false, nil
	}
	table, err := p.identifier()
	if err != nil {
		return join, false, err
	}
	join.table = table
	join.alias = p.optionalAlias()
	if p.acceptKeyword("ON") {
		on, err := p.expression()
		if err != nil {
			return join, false, err
		}
		join.on = on
	} else if join.kind != "CROSS" {
		return join, false, fmt.Errorf("%w: JOIN without ON", ErrNotSupported)
	}
	return join, true, nil
}

func (p *sqlParser) selectExpressionList() ([]sqlExpr, error) {
	var out []sqlExpr
	for {
		value, err := p.expression()
		if err != nil {
			return nil, err
		}
		out = append(out, value)
		if !p.acceptPunct(",") {
			break
		}
	}
	return out, nil
}

func positiveLimit(expr sqlExpr, args []any) (int64, error) {
	value, err := integerLiteral(expr, args)
	if err != nil {
		return 0, err
	}
	if value < 0 {
		return 0, fmt.Errorf("%w: negative LIMIT/OFFSET", ErrInvalidFormat)
	}
	return value, nil
}

func positiveLimitOrAll(expr sqlExpr, args []any) (int64, bool, error) {
	value, err := integerLiteral(expr, args)
	if err != nil {
		return 0, false, err
	}
	if value < 0 {
		return 0, true, nil
	}
	return value, false, nil
}

func integerLiteral(expr sqlExpr, args []any) (int64, error) {
	switch typed := expr.(type) {
	case literalExpr:
		switch value := typed.value.(type) {
		case int64:
			return value, nil
		case int:
			return int64(value), nil
		}
	case paramExpr:
		if typed.index < 1 || typed.index > len(args) {
			return 0, fmt.Errorf("sqlite: placeholder $%d has no argument", typed.index)
		}
		switch value := args[typed.index-1].(type) {
		case int64:
			return value, nil
		case int:
			return int64(value), nil
		case int32:
			return int64(value), nil
		}
		return 0, fmt.Errorf("%w: LIMIT/OFFSET must be an integer", ErrInvalidFormat)
	}
	return 0, fmt.Errorf("%w: LIMIT/OFFSET must be an integer", ErrInvalidFormat)
}

// buildSelect converts the parsed statement into the relational IR. Stars are
// expanded later because that needs the database schema.
func (p *sqlParser) buildSelect(statement *selectStmt, args []any) (*query.Select, error) {
	if statement.having != nil {
		return nil, fmt.Errorf("%w: HAVING", ErrNotSupported)
	}
	out := &query.Select{
		Distinct: statement.distinct,
		From:     query.Table{Name: statement.from, Alias: statement.alias},
		Limit:    statement.limit,
		Offset:   statement.offset,
	}
	aliases := make(map[string]sqlExpr, len(statement.columns))
	for _, column := range statement.columns {
		value, err := sqlExprToQuery(column.expr, args)
		if err != nil {
			return nil, err
		}
		out.Columns = append(out.Columns, query.SelectColumn{Expr: value, Alias: column.alias})
		if column.alias != "" {
			aliases[strings.ToLower(column.alias)] = column.expr
		}
	}
	for _, join := range statement.joins {
		kind := query.InnerJoin
		switch join.kind {
		case "LEFT":
			kind = query.LeftJoin
		case "CROSS":
			kind = query.InnerJoin
		}
		value := query.Join{Type: kind, Table: query.Table{Name: join.table, Alias: join.alias}}
		if join.on != nil {
			on, err := sqlExprToQuery(join.on, args)
			if err != nil {
				return nil, err
			}
			value.On = on
		}
		out.Joins = append(out.Joins, value)
	}
	if statement.where != nil {
		where, err := sqlExprToQuery(statement.where, args)
		if err != nil {
			return nil, err
		}
		out.Where = where
	}
	for _, group := range statement.groupBy {
		resolved := resolveSelectAlias(group, aliases)
		value, err := sqlExprToQuery(resolved, args)
		if err != nil {
			return nil, err
		}
		out.GroupBy = append(out.GroupBy, value)
	}
	for _, order := range statement.orderBy {
		resolved := resolveSelectAlias(order.expr, aliases)
		if ordinal, ok := resolved.(literalExpr); ok {
			if index, ok := ordinal.value.(int64); ok {
				if index < 1 || int(index) > len(statement.columns) {
					return nil, fmt.Errorf("%w: ORDER BY position %d", ErrInvalidFormat, index)
				}
				resolved = statement.columns[index-1].expr
			}
		}
		value, err := sqlExprToQuery(resolved, args)
		if err != nil {
			return nil, err
		}
		out.OrderBy = append(out.OrderBy, query.Order{
			Expr:       value,
			Desc:       order.desc,
			NullsFirst: order.nullsFirst,
			NullsLast:  order.nullsLast,
		})
	}
	return out, nil
}

func resolveSelectAlias(expr sqlExpr, aliases map[string]sqlExpr) sqlExpr {
	column, ok := expr.(columnExpr)
	if !ok || column.table != "" {
		return expr
	}
	if value, ok := aliases[strings.ToLower(column.name)]; ok {
		return value
	}
	return expr
}

func sqlExprToQuery(expr sqlExpr, args []any) (query.Expr, error) {
	switch typed := expr.(type) {
	case literalExpr:
		return query.Value{V: typed.value}, nil
	case paramExpr:
		if typed.index < 1 || typed.index > len(args) {
			return nil, fmt.Errorf("sqlite: placeholder $%d has no argument", typed.index)
		}
		return query.Value{V: args[typed.index-1]}, nil
	case columnExpr:
		return query.Column{Table: typed.table, Name: typed.name}, nil
	case starExpr:
		return query.Star{Table: typed.table}, nil
	case funcExpr:
		out := query.Func{Name: typed.name, Distinct: typed.distinct}
		for _, arg := range typed.args {
			value, err := sqlExprToQuery(arg, args)
			if err != nil {
				return nil, err
			}
			out.Args = append(out.Args, value)
		}
		return out, nil
	case notExpr:
		value, err := sqlExprToQuery(typed.expr, args)
		if err != nil {
			return nil, err
		}
		return query.Not{Expr: value}, nil
	case binaryExpr:
		left, err := sqlExprToQuery(typed.left, args)
		if err != nil {
			return nil, err
		}
		right, err := sqlExprToQuery(typed.right, args)
		if err != nil {
			return nil, err
		}
		switch strings.ToUpper(typed.op) {
		case "AND":
			return query.And{Exprs: []query.Expr{left, right}}, nil
		case "OR":
			return query.Or{Exprs: []query.Expr{left, right}}, nil
		case "+", "-", "*", "/", "%":
			return query.Bin{Op: typed.op, Left: left, Right: right}, nil
		default:
			return query.Cmp{Op: typed.op, Left: left, Right: right}, nil
		}
	case isNullExpr:
		value, err := sqlExprToQuery(typed.expr, args)
		if err != nil {
			return nil, err
		}
		return query.IsNull{Expr: value, Not: typed.not}, nil
	case inExpr:
		value, err := sqlExprToQuery(typed.expr, args)
		if err != nil {
			return nil, err
		}
		out := query.In{Expr: value, Not: typed.not}
		for _, item := range typed.list {
			converted, err := sqlExprToQuery(item, args)
			if err != nil {
				return nil, err
			}
			out.Values = append(out.Values, converted)
		}
		return out, nil
	case betweenExpr:
		value, err := sqlExprToQuery(typed.expr, args)
		if err != nil {
			return nil, err
		}
		low, err := sqlExprToQuery(typed.low, args)
		if err != nil {
			return nil, err
		}
		high, err := sqlExprToQuery(typed.high, args)
		if err != nil {
			return nil, err
		}
		return query.Between{Expr: value, Low: low, High: high, Not: typed.not}, nil
	case likeExpr:
		value, err := sqlExprToQuery(typed.expr, args)
		if err != nil {
			return nil, err
		}
		pattern, err := sqlExprToQuery(typed.pattern, args)
		if err != nil {
			return nil, err
		}
		return query.Like{Expr: value, Pattern: pattern, Not: typed.not}, nil
	}
	return nil, fmt.Errorf("%w: expression %T", ErrNotSupported, expr)
}

// parseSelectSQL parses a raw SELECT statement against args.
func parseSelectSQL(sql string, args []any) (*query.Select, error) {
	tokens, err := lexSQL(sql)
	if err != nil {
		return nil, err
	}
	parser := &sqlParser{tokens: tokens, args: args}
	if !parser.isKeyword("SELECT") {
		return nil, fmt.Errorf("%w: Query expects SELECT", ErrNotSupported)
	}
	statement, err := parser.selectStatement()
	if err != nil {
		return nil, err
	}
	for parser.isPunct(";") {
		parser.advance()
	}
	if parser.current().kind != tokEOF {
		return nil, fmt.Errorf("%w: unexpected token %q", ErrInvalidFormat, parser.current().text)
	}
	selectStatement, ok := statement.(*selectStmt)
	if !ok {
		return nil, fmt.Errorf("%w: SELECT", ErrInvalidFormat)
	}
	return parser.buildSelect(selectStatement, args)
}

// expandSelectStars turns SELECT * into explicit columns for the engine.
func (db *DB) expandSelectStars(stmt *query.Select) error {
	tables := make([]query.Table, 0, len(stmt.Joins)+1)
	if stmt.From.Name != "" {
		tables = append(tables, stmt.From)
	}
	for _, join := range stmt.Joins {
		tables = append(tables, join.Table)
	}
	if len(tables) == 0 {
		return nil
	}
	var out []query.SelectColumn
	for _, column := range stmt.Columns {
		star, ok := column.Expr.(query.Star)
		if !ok {
			out = append(out, column)
			continue
		}
		matched := false
		for _, table := range tables {
			reference := table.Name
			if table.Alias != "" {
				reference = table.Alias
			}
			if star.Table != "" && !strings.EqualFold(star.Table, table.Name) &&
				!strings.EqualFold(star.Table, table.Alias) {
				continue
			}
			matched = true
			columns, err := db.Columns(table.Name)
			if err != nil {
				return err
			}
			for _, column := range columns {
				out = append(out, query.SelectColumn{
					Expr: query.Column{Table: reference, Name: column.Name},
				})
			}
		}
		if !matched {
			return fmt.Errorf("%w: star table %q", ErrNoSuchTable, star.Table)
		}
	}
	if len(out) == 0 {
		return fmt.Errorf("%w: SELECT has no columns", ErrInvalidFormat)
	}
	stmt.Columns = out
	return nil
}
