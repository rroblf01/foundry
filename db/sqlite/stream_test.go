package sqlite

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

func TestStreamingSimpleSelectsOnLargeTable(t *testing.T) {
	path := filepath.Join(t.TempDir(), "stream_select.db")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	if _, err := db.Exec(ctx, `CREATE TABLE items (id INTEGER PRIMARY KEY, title TEXT NOT NULL, body TEXT NOT NULL, published INTEGER NOT NULL DEFAULT 0)`); err != nil {
		t.Fatal(err)
	}
	for start := 0; start < 2100; start += 100 {
		var sb strings.Builder
		sb.WriteString(`INSERT INTO items (title, body, published) VALUES `)
		args := make([]any, 0, 300)
		for i := 0; i < 100; i++ {
			n := start + i + 1
			if i > 0 {
				sb.WriteString(",")
			}
			sb.WriteString("(?, ?, ?)")
			args = append(args, fmt.Sprintf("Title %d", n), strings.Repeat("body ", 20), n%2)
		}
		if _, err := db.Exec(ctx, sb.String(), args...); err != nil {
			t.Fatal(err)
		}
	}
	queryInt := func(sql string, args ...any) int {
		t.Helper()
		rows, err := db.Query(ctx, sql, args...)
		if err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
		defer rows.Close()
		if !rows.Next() {
			t.Fatalf("%s: no rows", sql)
		}
		var value int
		if err := rows.Scan(&value); err != nil {
			t.Fatal(err)
		}
		return value
	}
	if got := queryInt(`SELECT count(*) FROM items`); got != 2100 {
		t.Fatalf("count(*) = %d", got)
	}
	if got := queryInt(`SELECT count(id) FROM items WHERE published = 1`); got != 1050 {
		t.Fatalf("filtered count(id) = %d", got)
	}
	if got := queryInt(`SELECT count(*) FROM items WHERE title LIKE ?`, "%Title 20%"); got == 0 {
		t.Fatal("LIKE count unexpectedly 0")
	}
	if got := queryInt(`SELECT id FROM items WHERE title LIKE ? ORDER BY id DESC LIMIT 1`, "%Title 5%"); got != 599 {
		t.Fatalf("ordered limited id = %d, want 599", got)
	}
	if got := queryInt(`SELECT id FROM items WHERE published = 1 LIMIT 1 OFFSET 2`); got != 5 {
		t.Fatalf("limited/offset id = %d, want 5", got)
	}
	rows, err := db.Query(ctx, `SELECT DISTINCT published FROM items ORDER BY published`)
	if err != nil {
		t.Fatal(err)
	}
	var distinct []int
	for rows.Next() {
		var value int
		if err := rows.Scan(&value); err != nil {
			rows.Close()
			t.Fatal(err)
		}
		distinct = append(distinct, value)
	}
	rows.Close()
	if len(distinct) != 2 || distinct[0] != 0 || distinct[1] != 1 {
		t.Fatalf("distinct published = %v", distinct)
	}
	// A LIMIT 0 query must not return aggregate or detail rows.
	rows, err = db.Query(ctx, `SELECT count(*) FROM items LIMIT 0`)
	if err != nil {
		t.Fatal(err)
	}
	if rows.Next() {
		rows.Close()
		t.Fatal("aggregate LIMIT 0 returned a row")
	}
	rows.Close()
}
