package sqlite

import (
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"
)

// Expression indexes (CREATE INDEX ... (lower(name))) key each row by computed
// values. Only deterministic expressions whose result matches SQLite's own are
// accepted, so that a file stays valid for other SQLite implementations.

var plainIdentifier = regexp.MustCompile(`^(?:[A-Za-z_][A-Za-z0-9_$]*|"(?:[^"]|"")+"|` + "`[^`]+`" + `|\[[^\]]+\])$`)

// indexFunctions maps the functions allowed in an index expression to their
// accepted argument counts.
var indexFunctions = map[string][2]int{
	"LOWER": {1, 1}, "UPPER": {1, 1}, "LENGTH": {1, 1}, "ABS": {1, 1},
	"COALESCE": {2, 127}, "NULLIF": {2, 2}, "SUBSTR": {2, 3}, "SUBSTRING": {2, 3},
	"TRIM": {1, 1}, "LTRIM": {1, 1}, "RTRIM": {1, 1}, "REPLACE": {3, 3},
}

// indexPart is one key column of an index: a table column, or an expression
// when expr is not nil.
type indexPart struct {
	text string
	expr sqlExpr
}

// splitDirection removes a trailing ASC or DESC, which the engine does not
// apply to its index trees.
func splitDirection(part string) string {
	part = strings.TrimSpace(part)
	for _, keyword := range []string{" ASC", " DESC"} {
		if len(part) > len(keyword) && strings.EqualFold(part[len(part)-len(keyword):], keyword) {
			return strings.TrimSpace(part[:len(part)-len(keyword)])
		}
	}
	return part
}

// parseIndexExpression parses and validates an indexed expression over the
// columns of a table.
func parseIndexExpression(text string, columns []Column) (sqlExpr, error) {
	expr, err := parseExpressionSQL(text)
	if err != nil {
		return nil, fmt.Errorf("sqlite: index expression %q: %w", text, err)
	}
	used := 0
	var walk func(sqlExpr) error
	walk = func(node sqlExpr) error {
		switch typed := node.(type) {
		case literalExpr:
			return nil
		case columnExpr:
			if typed.table != "" || findColumn(columns, typed.name) < 0 {
				return fmt.Errorf("%w: index expression %q: no column %s", ErrNoSuchTable, text, typed.name)
			}
			used++
			return nil
		case funcExpr:
			arity, ok := indexFunctions[typed.name]
			if !ok || typed.distinct || len(typed.args) < arity[0] || len(typed.args) > arity[1] {
				return fmt.Errorf("%w: function %s in an index expression", ErrNotSupported, typed.name)
			}
			for _, argument := range typed.args {
				if err := walk(argument); err != nil {
					return err
				}
			}
			return nil
		case binaryExpr:
			switch typed.op {
			case "+", "-", "*", "/", "%":
				if err := walk(typed.left); err != nil {
					return err
				}
				return walk(typed.right)
			}
		}
		return fmt.Errorf("%w: index expression %q", ErrNotSupported, text)
	}
	if err := walk(expr); err != nil {
		return nil, err
	}
	if used == 0 {
		return nil, fmt.Errorf("%w: index expression %q uses no column", ErrInvalidFormat, text)
	}
	return expr, nil
}

// evalIndexExpression computes a validated expression as SQLite does: LOWER and
// UPPER fold ASCII only and TRIM removes spaces.
func evalIndexExpression(expr sqlExpr, row map[string]any) (any, error) {
	switch typed := expr.(type) {
	case literalExpr:
		return typed.value, nil
	case columnExpr:
		return row[strings.ToLower(typed.name)], nil
	case binaryExpr:
		left, err := evalIndexExpression(typed.left, row)
		if err != nil {
			return nil, err
		}
		right, err := evalIndexExpression(typed.right, row)
		if err != nil || left == nil || right == nil {
			return nil, err
		}
		return arithmetic(typed.op, left, right)
	case funcExpr:
		args := make([]any, len(typed.args))
		for i, argument := range typed.args {
			value, err := evalIndexExpression(argument, row)
			if err != nil {
				return nil, err
			}
			args[i] = value
		}
		return indexFunction(typed.name, args)
	}
	return nil, fmt.Errorf("%w: index expression %T", ErrNotSupported, expr)
}

func indexFunction(name string, args []any) (any, error) {
	switch name {
	case "COALESCE":
		for _, argument := range args {
			if argument != nil {
				return argument, nil
			}
		}
		return nil, nil
	case "NULLIF":
		if args[0] != nil && args[1] != nil && equalValues(args[0], args[1]) {
			return nil, nil
		}
		return args[0], nil
	}
	if args[0] == nil {
		return nil, nil
	}
	if name == "ABS" {
		if number, ok := integerValue(args[0]); ok {
			return max(number, -number), nil
		}
		number, ok := numericValue(args[0])
		if !ok {
			return float64(0), nil
		}
		return max(number, -number), nil
	}
	text, ok := args[0].(string)
	if !ok {
		return nil, fmt.Errorf("%w: %s in an index expression needs text, got %T", ErrNotSupported, name, args[0])
	}
	switch name {
	case "LOWER", "UPPER":
		from, to := byte('A'), byte('Z')
		if name == "UPPER" {
			from, to = 'a', 'z'
		}
		folded := []byte(text)
		for i, c := range folded {
			if c >= from && c <= to {
				folded[i] = c ^ 0x20
			}
		}
		return string(folded), nil
	case "LENGTH":
		return int64(utf8.RuneCountInString(text)), nil
	case "TRIM":
		return strings.Trim(text, " "), nil
	case "LTRIM":
		return strings.TrimLeft(text, " "), nil
	case "RTRIM":
		return strings.TrimRight(text, " "), nil
	}
	// REPLACE and SUBSTR behave as in queries; NULL arguments give NULL.
	for _, argument := range args[1:] {
		if argument == nil {
			return nil, nil
		}
	}
	return scalarFuncValues(name, args)
}

// rowMap keys the values of a row by lowercase column name.
func rowMap(columns []Column, values []any) map[string]any {
	row := make(map[string]any, len(columns))
	for i, column := range columns {
		var value any
		if i < len(values) {
			value = values[i]
		}
		row[strings.ToLower(column.Name)] = value
	}
	return row
}

// keyValues returns the indexed values of a row.
func (info indexInfo) keyValues(columns []Column, values []any) ([]any, error) {
	key := make([]any, 0, len(info.Columns)+1)
	var row map[string]any
	for i, name := range info.Columns {
		if i < len(info.exprs) && info.exprs[i] != nil {
			if row == nil {
				row = rowMap(columns, values)
			}
			value, err := evalIndexExpression(info.exprs[i], row)
			if err != nil {
				return nil, fmt.Errorf("sqlite: index %s: %w", info.Name, err)
			}
			key = append(key, value)
			continue
		}
		position := findColumn(columns, name)
		if position < 0 {
			return nil, fmt.Errorf("%w: %s has no column %s", ErrNoSuchTable, info.Table, name)
		}
		var value any
		if position < len(values) {
			value = values[position]
		}
		key = append(key, value)
	}
	return key, nil
}

// referencesColumn reports whether the index keys or condition use column.
func (info indexInfo) referencesColumn(column string) bool {
	for i, name := range info.Columns {
		if i < len(info.exprs) && info.exprs[i] != nil {
			if replaceIdentifier(name, column, "?") != name {
				return true
			}
		} else if strings.EqualFold(name, column) {
			return true
		}
	}
	return info.Where != replaceIdentifier(info.Where, column, "?")
}
