package sqlite

import (
	"context"
	"path/filepath"
	"testing"
)

// NULLs never collide in a unique index, whichever write path is taken.
func TestUniqueIndexAllowsRepeatedNulls(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "nulls.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	for _, statement := range []string{
		`CREATE TABLE p (id INTEGER PRIMARY KEY, n TEXT, m INTEGER)`,
		`CREATE UNIQUE INDEX pn ON p (n, m)`,
		`INSERT INTO p (n) VALUES ('a')`,
		`INSERT INTO p (n) VALUES ('a')`,
		`INSERT INTO p (n, m) VALUES (NULL, 1), (NULL, 1)`,
		`INSERT INTO p (n) VALUES ('b')`,
		`UPDATE p SET n = 'a' WHERE id = 5`,
	} {
		if _, err := db.Exec(context.Background(), statement); err != nil {
			t.Fatalf("%s: %v", statement, err)
		}
	}
}
