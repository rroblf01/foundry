package stamps

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/rroblf01/foundry/v3/db/sqlite"
)

func TestWiden(t *testing.T) {
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "stamps.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	ctx := context.Background()
	if _, err := connection.Exec(ctx, `CREATE TABLE ids (id INTEGER PRIMARY KEY, at TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	if _, err := connection.Exec(ctx, `CREATE TABLE names (name TEXT PRIMARY KEY, at TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	// More than one batch of old values, plus ones that must not change.
	for i := range batch + 2 {
		if _, err := connection.Exec(ctx, `INSERT INTO ids (id, at) VALUES (?, ?)`, i+1, "2024-05-01T10:00:00.5Z"); err != nil {
			t.Fatal(err)
		}
	}
	for name, value := range map[string]string{"empty": "", "bad": "xZ", "old": "2024-05-01T10:00:00Z"} {
		if _, err := connection.Exec(ctx, `INSERT INTO names (name, at) VALUES (?, ?)`, name, value); err != nil {
			t.Fatal(err)
		}
	}
	if err := Widen(ctx, connection, "ids", "id", "at"); err != nil {
		t.Fatal(err)
	}
	if err := Widen(ctx, connection, "names", "name", "at"); err != nil {
		t.Fatal(err)
	}
	scan := func(dest any, query string, args ...any) error {
		rows, err := connection.Query(ctx, query, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		if !rows.Next() {
			return rows.Err()
		}
		return rows.Scan(dest)
	}
	var count int
	if err := scan(&count, `SELECT COUNT(*) FROM ids WHERE at = '2024-05-01T10:00:00.500000000Z'`); err != nil || count != batch+2 {
		t.Fatalf("widened = %d, %v", count, err)
	}
	for name, want := range map[string]string{"empty": "", "bad": "xZ", "old": "2024-05-01T10:00:00.000000000Z"} {
		var got string
		if err := scan(&got, `SELECT at FROM names WHERE name = ?`, name); err != nil || got != want {
			t.Fatalf("%s = %q, %v; want %q", name, got, err, want)
		}
	}
}
