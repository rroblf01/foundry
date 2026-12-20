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

func TestStreamingAggregatesAndPointLookup(t *testing.T) {
	path := filepath.Join(t.TempDir(), "stream_aggregate.db")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	if _, err := db.Exec(ctx, `CREATE TABLE items (id INTEGER PRIMARY KEY, title TEXT NOT NULL, published INTEGER NOT NULL DEFAULT 0)`); err != nil {
		t.Fatal(err)
	}
	for start := 0; start < 2100; start += 100 {
		var sb strings.Builder
		sb.WriteString(`INSERT INTO items (title, published) VALUES `)
		args := make([]any, 0, 200)
		for i := 0; i < 100; i++ {
			n := start + i + 1
			if i > 0 {
				sb.WriteString(",")
			}
			sb.WriteString("(?, ?)")
			args = append(args, fmt.Sprintf("Title %d", n), n%2)
		}
		if _, err := db.Exec(ctx, sb.String(), args...); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := db.Query(ctx, `SELECT count(*), count(id), count(distinct published), sum(published), avg(id), min(id), max(id) FROM items`)
	if err != nil {
		t.Fatal(err)
	}
	if !rows.Next() {
		t.Fatal("no aggregate row")
	}
	var countAll, countID, distinctPublished, sumPublished int64
	var avgID float64
	var minID, maxID int64
	if err := rows.Scan(&countAll, &countID, &distinctPublished, &sumPublished, &avgID, &minID, &maxID); err != nil {
		t.Fatal(err)
	}
	rows.Close()
	if countAll != 2100 || countID != 2100 || distinctPublished != 2 || sumPublished != 1050 || avgID != 1050.5 || minID != 1 || maxID != 2100 {
		t.Fatalf("aggregates = countAll=%d countID=%d distinct=%d sum=%d avg=%v min=%d max=%d",
			countAll, countID, distinctPublished, sumPublished, avgID, minID, maxID)
	}
	rows, err = db.Query(ctx, `SELECT sum(id) FROM items WHERE published = 1`)
	if err != nil {
		t.Fatal(err)
	}
	if !rows.Next() {
		t.Fatal("no filtered sum row")
	}
	var filteredSum int64
	if err := rows.Scan(&filteredSum); err != nil {
		t.Fatal(err)
	}
	rows.Close()
	if filteredSum != 1050*1050 {
		t.Fatalf("filtered sum = %d, want %d", filteredSum, 1050*1050)
	}
	// Point lookup path returns exactly one row (or none for missing ids).
	rows, err = db.Query(ctx, `SELECT title FROM items WHERE id = ?`, 1234)
	if err != nil {
		t.Fatal(err)
	}
	if !rows.Next() {
		t.Fatal("point lookup returned no row")
	}
	var title string
	if err := rows.Scan(&title); err != nil || title != "Title 1234" {
		t.Fatalf("point lookup title=%q err=%v", title, err)
	}
	if rows.Next() {
		t.Fatal("point lookup returned multiple rows")
	}
	rows.Close()
	rows, err = db.Query(ctx, `SELECT title FROM items WHERE id = ?`, 999999)
	if err != nil {
		t.Fatal(err)
	}
	if rows.Next() {
		t.Fatal("missing point lookup returned a row")
	}
	rows.Close()
	// Literal primary-key lookups take the same point path.
	rows, err = db.Query(ctx, `SELECT title FROM items WHERE id = 1234`)
	if err != nil {
		t.Fatal(err)
	}
	if !rows.Next() {
		t.Fatal("literal point lookup returned no row")
	}
	if err := rows.Scan(&title); err != nil || title != "Title 1234" {
		t.Fatalf("literal point lookup title=%q err=%v", title, err)
	}
	rows.Close()
}
