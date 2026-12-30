package sqlite

import (
	"fmt"
	"regexp"
	"strings"
)

// Generated columns are kept like STORED ones: their value is computed whenever
// a row is written and saved in the record.

// generatedExpression returns the expression of a column's GENERATED clause.
func generatedExpression(clause string) string {
	open := strings.IndexByte(clause, '(')
	end := strings.LastIndexByte(clause, ')')
	if open < 0 || end <= open {
		return ""
	}
	return strings.TrimSpace(clause[open+1 : end])
}

// withoutGenerated removes the GENERATED clause from a column definition so
// that words inside its expression are not read as constraints.
func withoutGenerated(definition string) string {
	location := generatedStart.FindStringIndex(definition)
	if location == nil {
		return definition
	}
	depth, quote := 0, byte(0)
	for i := location[1] - 1; i < len(definition); i++ {
		switch c := definition[i]; {
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case c == '\'' || c == '"':
			quote = c
		case c == '(':
			depth++
		case c == ')':
			if depth--; depth == 0 {
				return definition[:location[0]] + definition[i+1:]
			}
		}
	}
	return definition
}

var generatedStart = regexp.MustCompile(`(?i)\b(GENERATED\s+ALWAYS\s+)?AS\s*\(`)

func hasGenerated(columns []Column) bool {
	for _, column := range columns {
		if column.GeneratedSQL != "" {
			return true
		}
	}
	return false
}

// computeGenerated fills the generated columns of one record. values may hold
// nil for an INTEGER PRIMARY KEY, whose value is rowid.
func computeGenerated(table string, columns []Column, rowid int64, values []any) error {
	if !hasGenerated(columns) {
		return nil
	}
	effective := effectiveValues(values, findIntPrimaryKey(columns), rowid)
	row := make(map[string]any, len(columns))
	for i, column := range columns {
		if column.GeneratedSQL == "" && i < len(effective) {
			row[strings.ToLower(column.Name)] = effective[i]
		}
	}
	for i, column := range columns {
		if column.GeneratedSQL == "" || i >= len(values) {
			continue
		}
		parsed, err := parseExpressionSQL(generatedExpression(column.GeneratedSQL))
		if err != nil {
			return fmt.Errorf("sqlite: generated column %s.%s: %w", table, column.Name, err)
		}
		value, err := evalSQLExpr(parsed, row, nil)
		if err != nil {
			return fmt.Errorf("sqlite: generated column %s.%s: %w", table, column.Name, err)
		}
		values[i] = value
		row[strings.ToLower(column.Name)] = value
	}
	return nil
}

func errGeneratedWrite(table, column string) error {
	return fmt.Errorf("%w: cannot write to generated column %s.%s", ErrConstraint, table, column)
}

// renameInExpression replaces references to a renamed column, leaving string
// literals alone.
func renameInExpression(clause, from, to string) string {
	word := regexp.MustCompile(`(?i)\b` + regexp.QuoteMeta(from) + `\b`)
	parts := strings.Split(clause, "'")
	for i := 0; i < len(parts); i += 2 {
		parts[i] = word.ReplaceAllLiteralString(parts[i], to)
	}
	return strings.Join(parts, "'")
}
