package migrations

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3/db"
)

func TestBatchedBackfillSQLite(t *testing.T) {
	connection := sqliteMigrationDB(t)
	ctx := context.Background()
	if _, err := connection.Exec(ctx, `CREATE TABLE backfill_items (id INTEGER PRIMARY KEY, name TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 25; i++ {
		if _, err := connection.Exec(ctx, `INSERT INTO backfill_items (id, name) VALUES (?, ?)`, i, "old"); err != nil {
			t.Fatal(err)
		}
	}
	batches := 0
	total, err := BatchedBackfill(ctx, connection, "backfill_items", "id", 7, func(ctx context.Context, tx db.Tx, ids []int64) error {
		batches++
		if len(ids) == 0 || len(ids) > 7 {
			t.Fatalf("batch ids = %v", ids)
		}
		for _, id := range ids {
			if _, err := tx.Exec(ctx, `UPDATE backfill_items SET name = ? WHERE id = ?`, "new", id); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil || total != 25 || batches != 4 {
		t.Fatalf("total=%d batches=%d err=%v", total, batches, err)
	}
	rows, err := connection.Query(ctx, `SELECT COUNT(*) FROM backfill_items WHERE name = 'new'`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	if !rows.Next() {
		t.Fatal("missing count")
	}
	var count int64
	if err := rows.Scan(&count); err != nil || count != 25 {
		t.Fatalf("updated count = %d, %v", count, err)
	}

	// A callback error rolls back that batch and stops the backfill.
	failure := errors.New("stop")
	before, err := BatchedBackfill(ctx, connection, "backfill_items", "id", 5, func(ctx context.Context, tx db.Tx, ids []int64) error {
		if ids[0] > 5 {
			if _, err := tx.Exec(ctx, `UPDATE backfill_items SET name = 'rolled-back' WHERE id = ?`, ids[0]); err != nil {
				return err
			}
			return failure
		}
		return nil
	})
	if !errors.Is(err, failure) || before != 5 {
		t.Fatalf("failed backfill total=%d err=%v", before, err)
	}
	rows2, err := connection.Query(ctx, `SELECT name FROM backfill_items WHERE id = 6`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows2.Close()
	if !rows2.Next() {
		t.Fatal("missing row 6")
	}
	var name string
	if err := rows2.Scan(&name); err != nil || name != "new" {
		t.Fatalf("rolled-back row = %q, %v", name, err)
	}
	if _, err := BatchedBackfill(ctx, nil, "t", "id", 1, nil); err == nil {
		t.Fatal("nil args accepted")
	}
	if _, err := BatchedBackfill(ctx, connection, "", "id", 1, func(context.Context, db.Tx, []int64) error { return nil }); err == nil {
		t.Fatal("empty table accepted")
	}
	if _, err := BatchedBackfill(ctx, connection, "backfill_items", "id", 1, nil); err == nil || !strings.Contains(err.Error(), "callback") {
		t.Fatalf("nil callback error = %v", err)
	}
}
