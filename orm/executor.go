package orm

import (
	"context"
	"errors"

	"github.com/rroblf01/foundry/v2/db"
	"github.com/rroblf01/foundry/v2/errs"
	"github.com/rroblf01/foundry/v2/internal/query"
)

// runSelect executes a SELECT through the backend's IR executor when it has
// one (SQLite), and compiles it to SQL text otherwise (PostgreSQL).
func runSelect(ctx context.Context, connection conn, statement *query.Select) (db.Rows, error) {
	if executor, ok := connection.(query.Executor); ok {
		rows, err := executor.ExecSelect(ctx, statement)
		if err == nil || !errors.Is(err, errs.ErrNotSupported) {
			return rows, err
		}
	}
	sql, args, err := query.Compile(connection.Dialect(), statement)
	if err != nil {
		return nil, err
	}
	return connection.Query(ctx, sql, args...)
}

// insertAndReturnID runs an INSERT and returns the generated primary key. When
// the dialect does not support RETURNING (SQLite), it uses LastInsertID.
func insertAndReturnID(ctx context.Context, connection conn, statement *query.Insert) (int64, error) {
	if connection.Dialect().SupportsReturning() {
		sql, args, err := query.Compile(connection.Dialect(), statement)
		if err != nil {
			return 0, err
		}
		rows, err := connection.Query(ctx, sql, args...)
		if err != nil {
			return 0, err
		}
		defer rows.Close()
		if !rows.Next() {
			return 0, errs.ImproperlyConfigured("foundry: insert into %s returned no primary key", statement.Table.Name)
		}
		var id int64
		if err := rows.Scan(&id); err != nil {
			return 0, err
		}
		return id, nil
	}
	clone := *statement
	clone.Returning = nil
	sql, args, err := query.Compile(connection.Dialect(), &clone)
	if err != nil {
		return 0, err
	}
	result, err := connection.Exec(ctx, sql, args...)
	if err != nil {
		return 0, err
	}
	return result.LastInsertID, nil
}
