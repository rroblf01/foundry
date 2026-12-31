package sqlite

import (
	"context"
	"fmt"
	"strings"
	"unicode"
)

// Partial indexes (CREATE INDEX ... WHERE condition) only hold the rows that
// satisfy their condition, so a partial unique index constrains those alone.

// CreatePartialIndex builds an index over the rows satisfying where.
func (db *DB) CreatePartialIndex(ctx context.Context, table, name string, columns []string, unique bool, where string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return db.writeTransaction(func() error { return db.createPartialIndex(table, name, columns, unique, where) })
}

// CreatePartialIndex is the transaction-bound form of DB.CreatePartialIndex.
func (tx *Tx) CreatePartialIndex(ctx context.Context, table, name string, columns []string, unique bool, where string) error {
	if tx.done {
		return fmt.Errorf("sqlite: transaction already finished")
	}
	return tx.db.createPartialIndex(table, name, columns, unique, where)
}

// indexWhere returns the condition of a CREATE INDEX statement, or "".
func indexWhere(sql string) string {
	depth := 0
	var quote rune
	for i, r := range sql {
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			}
		case r == '\'' || r == '"' || r == '`':
			quote = r
		case r == '(':
			depth++
		case r == ')':
			depth--
			if depth == 0 {
				rest := strings.TrimSpace(sql[i+1:])
				rest = strings.TrimSpace(strings.TrimSuffix(rest, ";"))
				if len(rest) > 5 && strings.EqualFold(rest[:5], "WHERE") {
					return strings.TrimSpace(rest[5:])
				}
				return ""
			}
		}
	}
	return ""
}

// covers reports whether the row belongs in the index.
func (info indexInfo) covers(columns []Column, values []any) (bool, error) {
	if info.filter == nil {
		return true, nil
	}
	row := make(map[string]any, len(columns))
	for i, column := range columns {
		var value any
		if i < len(values) {
			value = values[i]
		}
		row[strings.ToLower(column.Name)] = value
	}
	result, err := evalSQLExpr(info.filter, row, nil)
	if err != nil {
		return false, fmt.Errorf("sqlite: condition of index %s: %w", info.Name, err)
	}
	return result != nil && truthy(result), nil
}

func newIndexInfo(name, table string, root uint32, sql string) (indexInfo, error) {
	columns, unique := parseIndexSQL(sql)
	info := indexInfo{Name: name, Table: table, Root: root, Columns: columns, Unique: unique, Where: indexWhere(sql)}
	upper := strings.ToUpper(sql)
	info.ascendingBinary = !strings.Contains(upper, " DESC") && !strings.Contains(upper, " COLLATE")
	if info.Where != "" {
		filter, err := parseExpressionSQL(info.Where)
		if err != nil {
			return info, fmt.Errorf("sqlite: condition of index %s: %w", name, err)
		}
		info.filter = filter
	}
	return info, nil
}

// replaceIdentifier renames an identifier in a SQL expression, leaving string
// literals alone.
func replaceIdentifier(expression, from, to string) string {
	runes := []rune(expression)
	isWord := func(r rune) bool { return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) }
	var out strings.Builder
	for i := 0; i < len(runes); {
		r := runes[i]
		switch {
		case r == '\'' || r == '"' || r == '`':
			end := i + 1
			for end < len(runes) && runes[end] != r {
				end++
			}
			end = min(end+1, len(runes))
			text := string(runes[i:end])
			if r != '\'' && len(text) >= 2 && strings.EqualFold(text[1:len(text)-1], from) {
				text = quoteIdent(to)
			}
			out.WriteString(text)
			i = end
		case isWord(r):
			end := i
			for end < len(runes) && isWord(runes[end]) {
				end++
			}
			word := string(runes[i:end])
			if strings.EqualFold(word, from) {
				word = quoteIdent(to)
			}
			out.WriteString(word)
			i = end
		default:
			out.WriteRune(r)
			i++
		}
	}
	return out.String()
}
