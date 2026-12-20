package sqlite

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

func setupWriteBenchmark(b *testing.B, rows int) (*DB, context.Context) {
	b.Helper()
	path := filepath.Join(b.TempDir(), "write_bench.db")
	db, err := Open(path)
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { _ = db.Close() })
	ctx := context.Background()
	if _, err := db.Exec(ctx, `CREATE TABLE bench_items (id INTEGER PRIMARY KEY, title TEXT NOT NULL, slug TEXT UNIQUE NOT NULL, body TEXT NOT NULL, published INTEGER NOT NULL DEFAULT 0)`); err != nil {
		b.Fatal(err)
	}
	if _, err := db.Exec(ctx, `CREATE INDEX bench_items_pub_idx ON bench_items (published)`); err != nil {
		b.Fatal(err)
	}
	body := strings.Repeat("body ", 50)
	for start := 0; start < rows; start += 500 {
		var sb strings.Builder
		sb.WriteString(`INSERT INTO bench_items (title, slug, body, published) VALUES `)
		args := make([]any, 0, 2000)
		for i := 0; i < 500; i++ {
			n := start + i
			if i > 0 {
				sb.WriteString(",")
			}
			sb.WriteString("(?, ?, ?, ?)")
			args = append(args, fmt.Sprintf("Title %d", n), fmt.Sprintf("slug-%d", n), body, n%2)
		}
		if _, err := db.Exec(ctx, sb.String(), args...); err != nil {
			b.Fatal(err)
		}
	}
	return db, ctx
}

func BenchmarkIncrementalWrites(b *testing.B) {
	const rows = 5000
	b.Run("Insert", func(b *testing.B) {
		db, ctx := setupWriteBenchmark(b, rows)
		body := strings.Repeat("body ", 50)
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			if _, err := db.Exec(ctx, `INSERT INTO bench_items (title, slug, body, published) VALUES (?, ?, ?, ?)`,
				fmt.Sprintf("New %d", i), fmt.Sprintf("new-%d", i), body, 1); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("SelectByID", func(b *testing.B) {
		db, ctx := setupWriteBenchmark(b, rows)
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			id := int64(i%rows) + 1
			rows, err := db.Query(ctx, `SELECT title FROM bench_items WHERE id = ?`, id)
			if err != nil {
				b.Fatal(err)
			}
			if !rows.Next() {
				rows.Close()
				b.Fatalf("missing row %d", id)
			}
			var title string
			if err := rows.Scan(&title); err != nil {
				rows.Close()
				b.Fatal(err)
			}
			rows.Close()
		}
	})
	b.Run("Update", func(b *testing.B) {
		db, ctx := setupWriteBenchmark(b, rows)
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			id := int64(i%rows) + 1
			if _, err := db.Exec(ctx, `UPDATE bench_items SET title = ?, published = ? WHERE id = ?`,
				fmt.Sprintf("Updated %d", i), i%2, id); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("Delete", func(b *testing.B) {
		db, ctx := setupWriteBenchmark(b, rows)
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			id := int64(i%rows) + 1
			if _, err := db.Exec(ctx, `DELETE FROM bench_items WHERE id = ?`, id); err != nil {
				b.Fatal(err)
			}
		}
	})
}
