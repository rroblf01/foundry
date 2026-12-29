package migrations

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/rroblf01/foundry/v3/db"
)

// BatchedBackfill iterates table rows ordered by an integer primary key in
// batches and calls fn inside a transaction for each batch. It is intended for
// online data migrations: each batch commits independently so locks stay short
// and the table remains available while a rolling deployment runs.
//
// The callback receives the transaction and the primary-key values in the
// current batch. Returning an error rolls back only that batch and stops the
// backfill. batchSize <= 0 defaults to 1000.
func BatchedBackfill(ctx context.Context, connection db.DB, table, primaryKey string, batchSize int, fn func(context.Context, db.Tx, []int64) error) (int, error) {
	if connection == nil {
		return 0, errors.New("migrations: BatchedBackfill needs a DB")
	}
	if strings.TrimSpace(table) == "" || strings.TrimSpace(primaryKey) == "" {
		return 0, errors.New("migrations: BatchedBackfill needs a table and primary key")
	}
	if fn == nil {
		return 0, errors.New("migrations: BatchedBackfill needs a callback")
	}
	if batchSize <= 0 {
		batchSize = 1000
	}
	dialect := connection.Dialect()
	quotedTable := dialect.QuoteIdent(table)
	quotedPK := dialect.QuoteIdent(primaryKey)
	querySQL := fmt.Sprintf(`SELECT %s FROM %s WHERE %s > %s ORDER BY %s LIMIT %s`,
		quotedPK, quotedTable, quotedPK, dialect.Placeholder(1), quotedPK, dialect.Placeholder(2))
	total := 0
	last := int64(0)
	for {
		if err := ctx.Err(); err != nil {
			return total, err
		}
		rows, err := connection.Query(ctx, querySQL, last, batchSize)
		if err != nil {
			return total, fmt.Errorf("migrations: backfill select %s: %w", table, err)
		}
		var ids []int64
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return total, fmt.Errorf("migrations: backfill scan %s: %w", table, err)
			}
			ids = append(ids, id)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return total, err
		}
		rows.Close()
		if len(ids) == 0 {
			return total, nil
		}
		if err := func() error {
			tx, err := connection.Begin(ctx)
			if err != nil {
				return fmt.Errorf("migrations: backfill begin: %w", err)
			}
			if err := fn(ctx, tx, ids); err != nil {
				_ = tx.Rollback(ctx)
				return err
			}
			if err := tx.Commit(ctx); err != nil {
				return fmt.Errorf("migrations: backfill commit: %w", err)
			}
			return nil
		}(); err != nil {
			return total, err
		}
		total += len(ids)
		last = ids[len(ids)-1]
		if len(ids) < batchSize {
			return total, nil
		}
	}
}
