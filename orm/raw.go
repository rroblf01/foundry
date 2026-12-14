package orm

import (
	"context"
	"reflect"

	"github.com/rroblf01/foundry/v2/db"
)

// Raw runs a SQL query and scans the rows into T by matching column names to
// model columns. Columns that do not belong to the model are ignored.
//
//	users, err := foundry.Raw[User](ctx,
//		`SELECT * FROM auth_user WHERE is_active = $1`, true)
func Raw[T any](ctx context.Context, sql string, args ...any) ([]T, error) {
	meta, err := metaFor[T]()
	if err != nil {
		return nil, err
	}
	connection, err := database(ctx, "")
	if err != nil {
		return nil, err
	}
	rows, err := connection.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	columns := rows.Columns()
	var out []T
	for rows.Next() {
		item := new(T)
		value := reflect.ValueOf(item).Elem()
		if err := meta.scanRawRow(rows, value, columns); err != nil {
			return nil, err
		}
		out = append(out, *item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// RawExec runs a SQL statement without scanning rows.
func RawExec(ctx context.Context, sql string, args ...any) (db.Result, error) {
	connection, err := database(ctx, "")
	if err != nil {
		return db.Result{}, err
	}
	return connection.Exec(ctx, sql, args...)
}
