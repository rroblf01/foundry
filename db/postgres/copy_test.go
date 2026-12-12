package postgres

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestCopyFromAndTo(t *testing.T) {
	pool := requireDB(t)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `DROP TABLE IF EXISTS foundry_copy_test`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `CREATE TABLE foundry_copy_test (id INTEGER PRIMARY KEY, name TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	defer pool.Exec(context.Background(), `DROP TABLE IF EXISTS foundry_copy_test`)

	affected, err := pool.CopyFrom(ctx,
		`COPY foundry_copy_test (id, name) FROM STDIN WITH (FORMAT text)`,
		[]byte("1\talice\n2\tbob\n3\tcarol\n"))
	if err != nil {
		t.Fatal(err)
	}
	if affected != 3 {
		t.Fatalf("affected = %d", affected)
	}
	var count int64
	rows, err := pool.Query(ctx, `SELECT count(*) FROM foundry_copy_test`)
	if err != nil {
		t.Fatal(err)
	}
	if !rows.Next() {
		t.Fatal("count returned no row")
	}
	if err := rows.Scan(&count); err != nil {
		t.Fatal(err)
	}
	rows.Close()
	if count != 3 {
		t.Fatalf("count = %d", count)
	}

	data, err := pool.CopyTo(ctx, `COPY (SELECT id, name FROM foundry_copy_test ORDER BY id) TO STDOUT WITH (FORMAT text)`)
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	for _, want := range []string{"1\talice\n", "2\tbob\n", "3\tcarol\n"} {
		if !strings.Contains(text, want) {
			t.Errorf("COPY TO missing %q:\n%s", want, text)
		}
	}
	if _, err := pool.CopyFrom(ctx, `COPY missing_copy_table FROM STDIN`, []byte("x\n")); err == nil {
		t.Fatal("COPY into missing table succeeded")
	}
	if count, err := pool.Exec(ctx, `SELECT 1`); err != nil || count.RowsAffected != 1 {
		t.Fatalf("pool unusable after COPY error: %+v, %v", count, err)
	}
}

func TestCopyInsideTransaction(t *testing.T) {
	pool := requireDB(t)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `DROP TABLE IF EXISTS foundry_copy_tx`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `CREATE TABLE foundry_copy_tx (id INTEGER PRIMARY KEY, name TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	defer pool.Exec(context.Background(), `DROP TABLE IF EXISTS foundry_copy_tx`)
	raw, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	tx := raw.(*tx)
	if _, err := tx.CopyFrom(ctx, `COPY foundry_copy_tx (id, name) FROM STDIN`, []byte("1\tinside\n")); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	var name string
	rows, err := pool.Query(ctx, `SELECT name FROM foundry_copy_tx WHERE id = 1`)
	if err != nil {
		t.Fatal(err)
	}
	if !rows.Next() {
		t.Fatal("transactional copy did not persist")
	}
	if err := rows.Scan(&name); err != nil {
		t.Fatal(err)
	}
	rows.Close()
	if name != "inside" {
		t.Fatalf("name = %q", name)
	}
}

func TestCopyFromBinary(t *testing.T) {
	pool := requireDB(t)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `DROP TABLE IF EXISTS foundry_copy_binary_test`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `CREATE TABLE foundry_copy_binary_test (
		id BIGINT PRIMARY KEY,
		name TEXT,
		payload BYTEA,
		active BOOLEAN,
		score DOUBLE PRECISION,
		stamp TIMESTAMPTZ
	)`); err != nil {
		t.Fatal(err)
	}
	defer pool.Exec(context.Background(), `DROP TABLE IF EXISTS foundry_copy_binary_test`)
	stamp := time.Date(2024, 1, 2, 3, 4, 5, 0, time.UTC)
	affected, err := pool.CopyFromBinary(ctx, "foundry_copy_binary_test",
		[]string{"id", "name", "payload", "active", "score", "stamp"},
		[][]any{
			{int64(1), "alice", []byte{0x01, 0x02}, true, 1.5, stamp},
			{int64(2), "bob", nil, false, -2.25, stamp.Add(time.Hour)},
		})
	if err != nil {
		t.Fatal(err)
	}
	if affected != 2 {
		t.Fatalf("affected = %d", affected)
	}
	rows, err := pool.Query(ctx, `SELECT id, name, payload, active, score FROM foundry_copy_binary_test ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var names []string
	for rows.Next() {
		var id int64
		var name string
		var payload []byte
		var active bool
		var score float64
		if err := rows.Scan(&id, &name, &payload, &active, &score); err != nil {
			t.Fatal(err)
		}
		names = append(names, name)
		if id == 1 && (len(payload) != 2 || payload[0] != 1 || !active || score != 1.5) {
			t.Fatalf("row 1 = %d %q %v %v %v", id, name, payload, active, score)
		}
	}
	if len(names) != 2 || names[0] != "alice" || names[1] != "bob" {
		t.Fatalf("names = %v", names)
	}
}
