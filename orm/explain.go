package orm

import (
	"context"
	"fmt"
	"strings"

	"github.com/rroblf01/foundry/v3/errs"
	"github.com/rroblf01/foundry/v3/internal/query"
)

// Explain returns the database query plan as text rows. analyze requests
// execution statistics where supported (EXPLAIN ANALYZE). SQLite is not
// supported by this helper.
func (qs *QuerySet[T]) Explain(ctx context.Context, analyze bool) ([]string, error) {
	if qs == nil || qs.err != nil {
		if qs != nil {
			return nil, qs.err
		}
		return nil, fmt.Errorf("foundry: Explain on nil queryset")
	}
	connection, err := database(ctx, qs.alias)
	if err != nil {
		return nil, err
	}
	switch strings.ToLower(connection.Dialect().Name()) {
	case "sqlite":
		return nil, fmt.Errorf("%w: EXPLAIN is not supported on SQLite", errs.ErrNotSupported)
	case "postgres", "mysql":
	default:
		return nil, fmt.Errorf("%w: EXPLAIN on %s", errs.ErrNotSupported, connection.Dialect().Name())
	}
	fields := qs.meta.Fields
	if len(qs.only) > 0 {
		fields = qs.only
	}
	_, joins, relatedColumns, err := qs.relationPlans()
	if err != nil {
		return nil, err
	}
	statement := qs.selectStatement(fields)
	statement.Joins = append(statement.Joins, joins...)
	statement.Columns = append(statement.Columns, relatedColumns...)
	sql, args, err := query.Compile(connection.Dialect(), statement)
	if err != nil {
		return nil, err
	}
	prefix := "EXPLAIN "
	if analyze && strings.EqualFold(connection.Dialect().Name(), "postgres") {
		prefix = "EXPLAIN ANALYZE "
	}
	rows, err := connection.Query(ctx, prefix+sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	columns := rows.Columns()
	dest := make([]any, len(columns))
	values := make([]any, len(columns))
	for i := range dest {
		dest[i] = &values[i]
	}
	var lines []string
	for rows.Next() {
		if err := rows.Scan(dest...); err != nil {
			return nil, err
		}
		cells := make([]string, len(values))
		for i, value := range values {
			switch typed := value.(type) {
			case []byte:
				cells[i] = string(typed)
			default:
				cells[i] = fmt.Sprint(value)
			}
		}
		lines = append(lines, strings.Join(cells, " | "))
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return lines, nil
}
