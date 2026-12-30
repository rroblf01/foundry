package orm

import (
	"context"
	"fmt"
	"reflect"

	"github.com/rroblf01/foundry/v3/internal/query"
)

// refreshGenerated reads back the columns the database computes after a row
// has been written.
func (m *ModelMeta) refreshGenerated(ctx context.Context, connection conn, value reflect.Value) error {
	var fields []*Field
	var columns []query.SelectColumn
	for _, field := range m.Fields {
		if field.Generated != "" {
			fields = append(fields, field)
			columns = append(columns, query.SelectColumn{Expr: query.Column{Name: field.Column}})
		}
	}
	if len(fields) == 0 {
		return nil
	}
	where, err := m.pkWhere(m.pkValues(value))
	if err != nil {
		return err
	}
	sql, args, err := query.Compile(connection.Dialect(), &query.Select{
		Columns: columns, From: query.Table{Name: m.Table}, Where: where,
	})
	if err != nil {
		return err
	}
	rows, err := connection.Query(ctx, sql, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	if rows.Next() {
		if err := m.scanFields(rows, value, fields); err != nil {
			return fmt.Errorf("foundry: read generated columns of %s: %w", m.Table, err)
		}
	}
	return rows.Err()
}
