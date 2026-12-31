package sqlite

import (
	"errors"
	"fmt"
	"math"
	"regexp"
	"strings"

	foundrydb "github.com/rroblf01/foundry/v3/db"
)

func (db *DB) execute(query string, args []any) (foundrydb.Result, error) {
	args = plainArgs(args)
	parsed, err := parseSQL(query)
	if err != nil {
		return foundrydb.Result{}, err
	}
	switch statement := parsed.(type) {
	case *createTableStmt:
		if statement.virtual {
			if err := db.createVirtualTable(statement.name, statement.columns, statement.ifNotExists, statement.ftsOptions); err != nil {
				return foundrydb.Result{}, err
			}
			return foundrydb.Result{}, nil
		}
		if err := db.createTable(statement.name, statement.columns, statement.primaryKey, statement.uniques, statement.checks, statement.ifNotExists, statement.withoutRowID); err != nil {
			return foundrydb.Result{}, err
		}
		return foundrydb.Result{}, nil

	case *dropTableStmt:
		if err := db.dropTable(statement.name, statement.ifExists); err != nil {
			return foundrydb.Result{}, err
		}
		return foundrydb.Result{}, nil

	case *createIndexStmt:
		where := ""
		if statement.partial {
			where = indexWhere(query)
		}
		columns := statement.columns
		if statement.expressions {
			columns, _ = parseIndexSQL(query)
		}
		if err := db.createPartialIndex(statement.table, statement.name, columns, statement.unique, where); err != nil {
			if statement.ifNotExists && errors.Is(err, ErrTableExists) {
				return foundrydb.Result{}, nil
			}
			return foundrydb.Result{}, err
		}
		return foundrydb.Result{}, nil

	case *dropIndexStmt:
		if err := db.dropIndex(statement.name); err != nil {
			if statement.ifExists && errors.Is(err, ErrNoSuchTable) {
				return foundrydb.Result{}, nil
			}
			return foundrydb.Result{}, err
		}
		return foundrydb.Result{}, nil

	case *insertStmt:
		tuples := make([][]any, 0, len(statement.tuples))
		for i, tuple := range statement.tuples {
			values := make([]any, len(tuple))
			for j, expr := range tuple {
				value, err := evalSQLExpr(expr, nil, args)
				if err != nil {
					return foundrydb.Result{}, fmt.Errorf("insert row %d: %w", i+1, err)
				}
				values[j] = value
			}
			tuples = append(tuples, values)
		}
		if statement.conflict != nil {
			return db.insertOnConflict(statement, tuples)
		}
		last, err := db.insertRows(statement.table, statement.columns, tuples)
		if err != nil {
			return foundrydb.Result{}, err
		}
		return foundrydb.Result{RowsAffected: int64(len(tuples)), LastInsertID: last}, nil

	case *updateStmt:
		columns, err := db.Columns(statement.table)
		if err != nil {
			return foundrydb.Result{}, err
		}
		index := make(map[string]int, len(columns))
		for i, column := range columns {
			index[strings.ToLower(column.Name)] = i
		}
		sets := make([]assignment, 0, len(statement.sets))
		for _, item := range statement.sets {
			position, ok := index[strings.ToLower(item.column)]
			if !ok {
				return foundrydb.Result{}, fmt.Errorf("%w: %s", ErrNoSuchTable, item.column)
			}
			value, err := db.bindSubqueries(statement.table, item.value, args)
			if err != nil {
				return foundrydb.Result{}, err
			}
			sets = append(sets, assignment{column: position, expr: value})
		}
		if rowid, ok, err := simpleRowidWhere(columns, statement.table, statement.where, args); err != nil {
			return foundrydb.Result{}, err
		} else if ok {
			if affected, handled, err := db.tryIncrementalUpdateByRowid(statement.table, columns, rowid, sets, args); handled || err != nil {
				return foundrydb.Result{RowsAffected: affected}, err
			}
		}
		predicate, err := db.predicate(statement.table, statement.where, args)
		if err != nil {
			return foundrydb.Result{}, err
		}
		if rowid, matches := db.narrowedMatch(statement.table, statement.where, args, predicate); matches == 0 {
			return foundrydb.Result{}, nil
		} else if matches == 1 {
			if affected, handled, err := db.tryIncrementalUpdateByRowid(statement.table, columns, rowid, sets, args); handled || err != nil {
				return foundrydb.Result{RowsAffected: affected}, err
			}
		}
		affected, err := db.updateRows(statement.table, sets, predicate, args)
		if err != nil {
			return foundrydb.Result{}, err
		}
		return foundrydb.Result{RowsAffected: affected}, nil

	case *deleteStmt:
		columns, columnsErr := db.Columns(statement.table)
		if columnsErr == nil {
			if rowid, ok, err := simpleRowidWhere(columns, statement.table, statement.where, args); err != nil {
				return foundrydb.Result{}, err
			} else if ok {
				if affected, handled, err := db.tryIncrementalDeleteByRowid(statement.table, columns, rowid); handled || err != nil {
					return foundrydb.Result{RowsAffected: affected}, err
				}
			}
		}
		predicate, err := db.predicate(statement.table, statement.where, args)
		if err != nil {
			return foundrydb.Result{}, err
		}
		if rowid, matches := db.narrowedMatch(statement.table, statement.where, args, predicate); matches == 0 && columnsErr == nil {
			return foundrydb.Result{}, nil
		} else if matches == 1 && columnsErr == nil {
			if affected, handled, err := db.tryIncrementalDeleteByRowid(statement.table, columns, rowid); handled || err != nil {
				return foundrydb.Result{RowsAffected: affected}, err
			}
		}
		affected, err := db.deleteRows(statement.table, predicate)
		if err != nil {
			return foundrydb.Result{}, err
		}
		return foundrydb.Result{RowsAffected: affected}, nil
	}
	return foundrydb.Result{}, fmt.Errorf("%w: %T", ErrNotSupported, parsed)
}

func simpleRowidWhere(columns []Column, table string, where sqlExpr, args []any) (int64, bool, error) {
	ipk := findIntPrimaryKey(columns)
	if ipk < 0 || where == nil {
		return 0, false, nil
	}
	cmp, ok := where.(binaryExpr)
	if !ok || cmp.op != "=" {
		return 0, false, nil
	}
	var column columnExpr
	var valueExpr sqlExpr
	if left, ok := cmp.left.(columnExpr); ok {
		column, valueExpr = left, cmp.right
	} else if right, ok := cmp.right.(columnExpr); ok {
		column, valueExpr = right, cmp.left
	} else {
		return 0, false, nil
	}
	if !strings.EqualFold(column.name, columns[ipk].Name) {
		return 0, false, nil
	}
	if column.table != "" && !strings.EqualFold(column.table, table) {
		return 0, false, nil
	}
	value, err := evalSQLExpr(valueExpr, nil, args)
	if err != nil {
		return 0, false, err
	}
	rowid, ok := indexID(value)
	if !ok {
		return 0, false, nil
	}
	return rowid, true, nil
}

func (db *DB) predicate(table string, where sqlExpr, args []any) (func(int64, []any) (bool, error), error) {
	if where == nil {
		return func(int64, []any) (bool, error) { return true, nil }, nil
	}
	where, err := db.bindSubqueries(table, where, args)
	if err != nil {
		return nil, err
	}
	columns, err := db.Columns(table)
	if err != nil {
		return nil, err
	}
	var index *ftsIndex
	if db.isFTS5Table(table) {
		index, err = db.loadFTSIndex(table)
		if err != nil {
			return nil, err
		}
	}
	return func(rowid int64, values []any) (bool, error) {
		row := make(map[string]any, len(columns)+1)
		for i, column := range columns {
			if i < len(values) {
				row[strings.ToLower(column.Name)] = values[i]
			}
		}
		row["rowid"] = rowid
		var value any
		var err error
		if index != nil {
			value, err = evalFTSExpr(where, row, args, table, rowid, index, columns)
		} else {
			value, err = evalSQLExpr(where, row, args)
		}
		if err != nil {
			return false, err
		}
		return truthy(value), nil
	}, nil
}

func evalSQLExpr(expr sqlExpr, row map[string]any, args []any) (any, error) {
	switch typed := expr.(type) {
	case nil:
		return nil, nil
	case boundSubquery:
		return typed.eval(row)
	case literalExpr:
		return typed.value, nil
	case paramExpr:
		if typed.index < 1 || typed.index > len(args) {
			return nil, fmt.Errorf("sqlite: placeholder $%d has no argument", typed.index)
		}
		if blob, ok := spatialiteParamValue(args[typed.index-1]); ok {
			return blob, nil
		}
		return args[typed.index-1], nil
	case funcExpr:
		values := make([]any, len(typed.args))
		for i, arg := range typed.args {
			value, err := evalSQLExpr(arg, row, args)
			if err != nil {
				return nil, err
			}
			values[i] = value
		}
		return scalarFuncValues(strings.ToUpper(typed.name), values)
	case columnExpr:
		if row == nil {
			return nil, fmt.Errorf("sqlite: column references are not allowed here")
		}
		return row[strings.ToLower(typed.name)], nil
	case notExpr:
		value, err := evalSQLExpr(typed.expr, row, args)
		if err != nil {
			return nil, err
		}
		return sqlNot(value), nil
	case binaryExpr:
		if typed.op == "AND" || typed.op == "OR" {
			left, err := evalSQLExpr(typed.left, row, args)
			if err != nil {
				return nil, err
			}
			if typed.op == "AND" && left != nil && !truthy(left) {
				return false, nil
			}
			if typed.op == "OR" && left != nil && truthy(left) {
				return true, nil
			}
			right, err := evalSQLExpr(typed.right, row, args)
			if err != nil {
				return nil, err
			}
			if typed.op == "AND" {
				return sqlAnd(left, right), nil
			}
			return sqlOr(left, right), nil
		}
		left, err := evalSQLExpr(typed.left, row, args)
		if err != nil {
			return nil, err
		}
		right, err := evalSQLExpr(typed.right, row, args)
		if err != nil {
			return nil, err
		}
		switch typed.op {
		case "||":
			return concatValues(left, right), nil
		case "+", "-", "*", "/", "%":
			if left == nil || right == nil {
				return nil, nil
			}
			return arithmetic(typed.op, left, right)
		}
		return compareSQL(typed.op, left, right)
	case isNullExpr:
		value, err := evalSQLExpr(typed.expr, row, args)
		if err != nil {
			return nil, err
		}
		if typed.not {
			return value != nil, nil
		}
		return value == nil, nil
	case inExpr:
		value, err := evalSQLExpr(typed.expr, row, args)
		if err != nil {
			return nil, err
		}
		if value == nil {
			return nil, nil
		}
		found := false
		unknown := false
		for _, candidate := range typed.list {
			other, err := evalSQLExpr(candidate, row, args)
			if err != nil {
				return nil, err
			}
			if other == nil {
				unknown = true
				continue
			}
			if equalValues(value, other) {
				found = true
				break
			}
		}
		if found {
			return !typed.not, nil
		}
		if unknown {
			return nil, nil
		}
		return typed.not, nil
	case betweenExpr:
		value, err := evalSQLExpr(typed.expr, row, args)
		if err != nil {
			return nil, err
		}
		low, err := evalSQLExpr(typed.low, row, args)
		if err != nil {
			return nil, err
		}
		high, err := evalSQLExpr(typed.high, row, args)
		if err != nil {
			return nil, err
		}
		atLeast, _ := compareSQL(">=", value, low)
		atMost, _ := compareSQL("<=", value, high)
		inside := sqlAnd(atLeast, atMost)
		if typed.not {
			return sqlNot(inside), nil
		}
		return inside, nil
	case likeExpr:
		value, err := evalSQLExpr(typed.expr, row, args)
		if err != nil {
			return nil, err
		}
		pattern, err := evalSQLExpr(typed.pattern, row, args)
		if err != nil {
			return nil, err
		}
		if value == nil || pattern == nil {
			return nil, nil
		}
		text, ok1 := value.(string)
		pat, ok2 := pattern.(string)
		if !ok1 || !ok2 {
			if typed.not {
				return true, nil
			}
			return false, nil
		}
		matched := likeMatch(text, pat)
		if typed.not {
			return !matched, nil
		}
		return matched, nil
	}
	return nil, fmt.Errorf("sqlite: cannot evaluate %T", expr)
}

func sqlNot(value any) any {
	if value == nil {
		return nil
	}
	return !truthy(value)
}

func sqlAnd(left, right any) any {
	if left != nil && !truthy(left) {
		return false
	}
	if right != nil && !truthy(right) {
		return false
	}
	if left == nil || right == nil {
		return nil
	}
	return true
}

func sqlOr(left, right any) any {
	if left != nil && truthy(left) {
		return true
	}
	if right != nil && truthy(right) {
		return true
	}
	if left == nil || right == nil {
		return nil
	}
	return false
}

func compareSQL(op string, left, right any) (any, error) {
	if left == nil || right == nil {
		return nil, nil
	}
	return compareValues(op, left, right)
}

func truthy(value any) bool {
	if value == nil {
		return false
	}
	switch typed := value.(type) {
	case bool:
		return typed
	case string:
		return typed != ""
	}
	if number, ok := numericValue(value); ok {
		return number != 0
	}
	return false
}

func equalValues(left, right any) bool {
	if left == nil || right == nil {
		return left == nil && right == nil
	}
	if isNumber(left) && isNumber(right) {
		return numberValue(left) == numberValue(right)
	}
	switch l := left.(type) {
	case string:
		r, ok := right.(string)
		return ok && l == r
	case []byte:
		r, ok := right.([]byte)
		if !ok || len(l) != len(r) {
			return false
		}
		for i := range l {
			if l[i] != r[i] {
				return false
			}
		}
		return true
	}
	return false
}

func compareValues(op string, left, right any) (bool, error) {
	switch op {
	case "=", "==":
		return equalValues(left, right), nil
	case "<>", "!=":
		return !equalValues(left, right), nil
	case "~", "~*", "!~", "!~*":
		text, ok1 := left.(string)
		pattern, ok2 := right.(string)
		if !ok1 || !ok2 {
			return false, nil
		}
		if strings.HasSuffix(op, "*") {
			pattern = "(?i)" + pattern
		}
		matched, err := regexp.MatchString(pattern, text)
		if err != nil {
			return false, err
		}
		if strings.HasPrefix(op, "!") {
			return !matched, nil
		}
		return matched, nil
	}
	if left == nil || right == nil {
		return false, nil
	}
	if isNumber(left) && isNumber(right) {
		l := numberValue(left)
		r := numberValue(right)
		switch op {
		case "<":
			return l < r, nil
		case "<=":
			return l <= r, nil
		case ">":
			return l > r, nil
		case ">=":
			return l >= r, nil
		}
	}
	ls, ok1 := left.(string)
	rs, ok2 := right.(string)
	if ok1 && ok2 {
		switch op {
		case "<":
			return ls < rs, nil
		case "<=":
			return ls <= rs, nil
		case ">":
			return ls > rs, nil
		case ">=":
			return ls >= rs, nil
		}
	}
	return false, nil
}

func isNumber(value any) bool {
	switch value.(type) {
	case bool, int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64, float32, float64:
		return true
	}
	return false
}

func numberValue(value any) float64 {
	switch typed := value.(type) {
	case bool:
		if typed {
			return 1
		}
		return 0
	case int:
		return float64(typed)
	case int8:
		return float64(typed)
	case int16:
		return float64(typed)
	case int32:
		return float64(typed)
	case int64:
		return float64(typed)
	case uint:
		return float64(typed)
	case uint8:
		return float64(typed)
	case uint16:
		return float64(typed)
	case uint32:
		return float64(typed)
	case uint64:
		return float64(typed)
	case float32:
		return float64(typed)
	case float64:
		return typed
	}
	return math.NaN()
}

// likeMatch implements SQLite's LIKE with % and _ wildcards, case-insensitive
// for ASCII.
func likeMatch(text, pattern string) bool {
	return likeMatchEscape(text, pattern, 0)
}

func likeMatchEscape(text, pattern string, escape rune) bool {
	value := []rune(strings.ToLower(text))
	want := []rune(strings.ToLower(pattern))
	vi, pi := 0, 0
	star, match := -1, 0
	for vi < len(value) {
		if pi < len(want) {
			if escape != 0 && want[pi] == escape && pi+1 < len(want) {
				if value[vi] == want[pi+1] {
					vi++
					pi += 2
					continue
				}
			} else if want[pi] == '%' {
				star = pi
				match = vi
				pi++
				continue
			} else if want[pi] == '_' || want[pi] == value[vi] {
				vi++
				pi++
				continue
			}
		}
		if star >= 0 {
			pi = star + 1
			match++
			vi = match
			continue
		}
		return false
	}
	for pi < len(want) && want[pi] == '%' {
		pi++
	}
	return pi == len(want)
}
