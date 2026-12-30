package orm

import (
	"context"
	"fmt"
	"reflect"

	"github.com/rroblf01/foundry/v3/internal/query"
)

// BulkCreate inserts many models in a single statement and fills in their
// primary keys. Models are inserted in slice order.
func BulkCreate[T any](ctx context.Context, models []T) error {
	return Objects[T]().BulkCreate(ctx, models)
}

// BulkCreate is the QuerySet form of BulkCreate.
func (qs *QuerySet[T]) BulkCreate(ctx context.Context, models []T) error {
	if qs.err != nil {
		return qs.err
	}
	if len(models) == 0 {
		return nil
	}
	connection, err := database(ctx, qs.alias)
	if err != nil {
		return err
	}

	tracker := qs.meta.newUniqueTracker()
	var columns []string
	rows := make([][]query.Expr, 0, len(models))
	for i := range models {
		value := reflect.ValueOf(&models[i]).Elem()
		if err := qs.meta.prepareInsert(value); err != nil {
			return fmt.Errorf("foundry: bulk create row %d: %w", i, err)
		}
		if err := qs.meta.checkUnique(ctx, value, nil); err != nil {
			return fmt.Errorf("foundry: bulk create row %d: %w", i, err)
		}
		if err := tracker.add(value); err != nil {
			return fmt.Errorf("foundry: bulk create row %d: %w", i, err)
		}
		rowColumns, rowValues, err := qs.meta.columnValues(value, false)
		if err != nil {
			return err
		}
		if i == 0 {
			columns = rowColumns
		} else if !equalStrings(columns, rowColumns) {
			return fmt.Errorf("foundry: bulk create row %d has inconsistent columns", i)
		}
		rows = append(rows, rowValues)
	}

	statement := &query.Insert{
		Table:   query.Table{Name: qs.meta.Table},
		Columns: columns,
		Rows:    rows,
	}
	auto := qs.meta.autoPK()
	if auto != nil {
		statement.Returning = []string{auto.Column}
	}
	if !connection.Dialect().SupportsReturning() || auto == nil {
		clone := *statement
		clone.Returning = nil
		sql, args, err := query.Compile(connection.Dialect(), &clone)
		if err != nil {
			return err
		}
		outcome, err := connection.Exec(ctx, sql, args...)
		if err != nil {
			return err
		}
		if auto != nil {
			// SQLite reports the last id of a multi-row insert, MySQL the first.
			first := outcome.LastInsertID - int64(len(models)) + 1
			if connection.Dialect().Name() == "mysql" {
				first = outcome.LastInsertID
			}
			for i := range models {
				value := reflect.ValueOf(&models[i]).Elem()
				_ = qs.meta.setPKInt64(value, first+int64(i))
				qs.meta.attach(value)
			}
		} else {
			for i := range models {
				qs.meta.attach(reflect.ValueOf(&models[i]).Elem())
			}
		}
		for i := range models {
			if auto == nil && len(qs.meta.PK) == 0 {
				break
			}
			if err := qs.meta.refreshGenerated(ctx, connection, reflect.ValueOf(&models[i]).Elem()); err != nil {
				return err
			}
		}
		return nil
	}
	sql, args, err := query.Compile(connection.Dialect(), statement)
	if err != nil {
		return err
	}
	result, err := connection.Query(ctx, sql, args...)
	if err != nil {
		return err
	}
	defer result.Close()

	index := 0
	for result.Next() {
		if index >= len(models) {
			return fmt.Errorf("foundry: bulk create returned more rows than models")
		}
		var id int64
		if err := result.Scan(&id); err != nil {
			return err
		}
		value := reflect.ValueOf(&models[index]).Elem()
		if err := qs.meta.setPKInt64(value, id); err != nil {
			return err
		}
		qs.meta.attach(value)
		index++
	}
	if err := result.Err(); err != nil {
		return err
	}
	if index != len(models) {
		return fmt.Errorf("foundry: bulk create returned %d ids for %d models", index, len(models))
	}
	if err := result.Close(); err != nil {
		return err
	}
	for i := range models {
		if err := qs.meta.refreshGenerated(ctx, connection, reflect.ValueOf(&models[i]).Elem()); err != nil {
			return err
		}
	}
	return nil
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
