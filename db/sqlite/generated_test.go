package sqlite

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
)

func TestGeneratedColumns(t *testing.T) {
	ctx := context.Background()
	connection, err := Open(filepath.Join(t.TempDir(), "generated.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := connection.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	read := func() string {
		t.Helper()
		rows, err := connection.Query(ctx, `SELECT * FROM item ORDER BY id`)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var out []any
		for rows.Next() {
			columns := rows.Columns()
			values := make([]any, len(columns))
			targets := make([]any, len(columns))
			for i := range values {
				targets[i] = &values[i]
			}
			if err := rows.Scan(targets...); err != nil {
				t.Fatal(err)
			}
			out = append(out, values)
		}
		return fmt.Sprint(out...)
	}
	exec(`CREATE TABLE item (id INTEGER PRIMARY KEY, price INTEGER, qty INTEGER, total INTEGER GENERATED ALWAYS AS (price * qty) STORED)`)
	exec(`INSERT INTO item (price, qty) VALUES (?, ?)`, 3, 4)
	exec(`UPDATE item SET qty = ? WHERE id = ?`, 5, 1)
	if got := read(); got != "[1 3 5 15]" {
		t.Fatalf("after update: %s", got)
	}
	for _, sql := range []string{`INSERT INTO item (price, total) VALUES (1, 2)`, `UPDATE item SET total = 0`} {
		if _, err := connection.Exec(ctx, sql); err == nil {
			t.Fatalf("%s was accepted", sql)
		}
	}
	if err := connection.RenameColumn(ctx, "item", "qty", "amount"); err != nil {
		t.Fatal(err)
	}
	if err := connection.AddColumn(ctx, "item", "label", "INTEGER GENERATED ALWAYS AS (total + 1) STORED", nil); err != nil {
		t.Fatal(err)
	}
	exec(`INSERT INTO item (price, amount) VALUES (2, 2)`)
	if got := read(); got != "[1 3 5 15 16] [2 2 2 4 5]" {
		t.Fatalf("after alter: %s", got)
	}
}
