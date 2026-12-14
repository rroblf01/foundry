// Package search provides portable and PostgreSQL full-text search helpers for
// Foundry querysets.
package search

import (
	"context"
	"fmt"
	"strings"

	"github.com/rroblf01/foundry/v2/db"
	"github.com/rroblf01/foundry/v2/orm"
)

// Filter applies a portable case-insensitive OR search over fields using
// icontains. It works on SQLite and PostgreSQL. An empty term returns the
// queryset unchanged.
func Filter[T any](qs *orm.QuerySet[T], term string, fields ...string) *orm.QuerySet[T] {
	term = strings.TrimSpace(term)
	if qs == nil || term == "" {
		return qs
	}
	if len(fields) == 0 {
		fields = defaultFields[T]()
	}
	var condition *orm.QExpr
	for _, field := range fields {
		next := orm.Q(field+"__icontains", term)
		if condition == nil {
			condition = next
		} else {
			condition = condition.Or(next)
		}
	}
	if condition == nil {
		return qs
	}
	return qs.FilterQ(condition)
}

// PostgresRanked runs a PostgreSQL full-text search with ts_rank ordering.
// Table and column names come from the registered model schema; only schema
// fields are accepted.
func PostgresRanked[T any](ctx context.Context, term string, fields ...string) ([]T, error) {
	term = strings.TrimSpace(term)
	if term == "" {
		return orm.Objects[T]().All(ctx)
	}
	schema, err := orm.SchemaFor[T]()
	if err != nil {
		return nil, err
	}
	connection, err := orm.Connection(ctx, "default")
	if err != nil {
		return nil, err
	}
	if !strings.EqualFold(connection.Dialect().Name(), "postgres") {
		return nil, fmt.Errorf("search: PostgresRanked requires PostgreSQL")
	}
	selected, err := columns(schema, fields)
	if err != nil {
		return nil, err
	}
	vector := vectorExpression(connection.Dialect(), selected)
	table := connection.Dialect().QuoteIdent(schema.Table)
	placeholder := connection.Dialect().Placeholder(1)
	pk := ""
	if len(schema.PrimaryKey) > 0 {
		pk = connection.Dialect().QuoteIdent(schema.PrimaryKey[0])
	} else {
		for _, field := range schema.Fields {
			if field.PrimaryKey {
				pk = connection.Dialect().QuoteIdent(field.Column)
				break
			}
		}
	}
	order := "ts_rank(" + vector + ", plainto_tsquery('simple', " + placeholder + ")) DESC"
	if pk != "" {
		order += ", " + pk + " ASC"
	}
	statement := fmt.Sprintf(`SELECT * FROM %s
		WHERE %s @@ plainto_tsquery('simple', %s)
		ORDER BY %s`, table, vector, placeholder, order)
	return orm.Raw[T](ctx, statement, term)
}

// PostgresCount counts full-text matches.
func PostgresCount[T any](ctx context.Context, term string, fields ...string) (int64, error) {
	term = strings.TrimSpace(term)
	if term == "" {
		return orm.Objects[T]().Count(ctx)
	}
	schema, err := orm.SchemaFor[T]()
	if err != nil {
		return 0, err
	}
	connection, err := orm.Connection(ctx, "default")
	if err != nil {
		return 0, err
	}
	if !strings.EqualFold(connection.Dialect().Name(), "postgres") {
		return 0, fmt.Errorf("search: PostgresCount requires PostgreSQL")
	}
	selected, err := columns(schema, fields)
	if err != nil {
		return 0, err
	}
	vector := vectorExpression(connection.Dialect(), selected)
	placeholder := connection.Dialect().Placeholder(1)
	statement := fmt.Sprintf(`SELECT COUNT(*) FROM %s WHERE %s @@ plainto_tsquery('simple', %s)`,
		connection.Dialect().QuoteIdent(schema.Table), vector, placeholder)
	rows, err := connection.Query(ctx, statement, term)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	if !rows.Next() {
		return 0, rows.Err()
	}
	var count int64
	if err := rows.Scan(&count); err != nil {
		return 0, err
	}
	return count, rows.Err()
}

func defaultFields[T any]() []string {
	schema, err := orm.SchemaFor[T]()
	if err != nil {
		return nil
	}
	var fields []string
	for _, field := range schema.Fields {
		switch field.Type {
		case "CharField", "TextField", "SlugField", "EmailField", "URLField":
			fields = append(fields, field.Name)
		}
	}
	return fields
}

func columns(schema orm.SchemaModel, fields []string) ([]orm.SchemaField, error) {
	if len(fields) == 0 {
		for _, field := range schema.Fields {
			switch field.Type {
			case "CharField", "TextField", "SlugField", "EmailField", "URLField":
				fields = append(fields, field.Name)
			}
		}
	}
	byName := make(map[string]orm.SchemaField, len(schema.Fields))
	for _, field := range schema.Fields {
		byName[strings.ToLower(field.Name)] = field
		byName[strings.ToLower(field.Column)] = field
	}
	selected := make([]orm.SchemaField, 0, len(fields))
	for _, name := range fields {
		field, ok := byName[strings.ToLower(name)]
		if !ok {
			return nil, fmt.Errorf("search: unknown field %q", name)
		}
		switch field.Type {
		case "CharField", "TextField", "SlugField", "EmailField", "URLField":
			selected = append(selected, field)
		default:
			return nil, fmt.Errorf("search: field %q is not textual", name)
		}
	}
	return selected, nil
}

func vectorExpression(dialect db.Dialect, fields []orm.SchemaField) string {
	parts := make([]string, len(fields))
	for i, field := range fields {
		parts[i] = "coalesce(" + dialect.QuoteIdent(field.Column) + ", '')"
	}
	return "to_tsvector('simple', " + strings.Join(parts, " || ' ' || ") + ")"
}
