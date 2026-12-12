package sqlite

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
)

func TestUTF16ReadAndWrite(t *testing.T) {
	for _, encoding := range []string{"UTF-16le", "UTF-16be"} {
		encoding := encoding
		t.Run(encoding, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "u16.db")
			runSQL(t, path,
				`PRAGMA encoding='`+encoding+`'`,
				`CREATE TABLE u16 (id INTEGER PRIMARY KEY, name TEXT)`,
				`INSERT INTO u16 (id, name) VALUES (1, 'ñandú'), (2, '日本語')`,
			)
			db, err := Open(path)
			if err != nil {
				t.Fatalf("Open: %v", err)
			}
			var rows [][]any
			if err := db.ScanTable("u16", func(_ int64, values []any) error {
				rows = append(rows, append([]any(nil), values...))
				return nil
			}); err != nil {
				t.Fatalf("ScanTable: %v", err)
			}
			if len(rows) != 2 || fmt.Sprint(rows[0][1]) != "ñandú" || fmt.Sprint(rows[1][1]) != "日本語" {
				t.Fatalf("rows = %+v", rows)
			}
			ctx := context.Background()
			if _, err := db.Exec(ctx, `INSERT INTO u16 (id, name) VALUES (?, ?)`, 3, "café"); err != nil {
				t.Fatalf("insert: %v", err)
			}
			if _, err := db.Exec(ctx, `UPDATE u16 SET name = ? WHERE id = 2`, "漢字"); err != nil {
				t.Fatalf("update: %v", err)
			}
			if err := db.Close(); err != nil {
				t.Fatal(err)
			}
			if output := querySQL(t, path, `PRAGMA integrity_check; SELECT id, name FROM u16 ORDER BY id`); output != "ok\n1|ñandú\n2|漢字\n3|café" {
				t.Fatalf("oracle = %q", output)
			}
		})
	}
}
