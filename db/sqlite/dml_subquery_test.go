package sqlite

import (
	"context"
	"path/filepath"
	"testing"
)

func TestSubqueriesInUpdateAndDelete(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "dml.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	ctx := context.Background()
	for _, statement := range []struct {
		sql      string
		affected int64
	}{
		{"CREATE TABLE a (id INTEGER PRIMARY KEY, n TEXT)", 0},
		{"CREATE TABLE b (id INTEGER PRIMARY KEY, a_id INTEGER, t TEXT)", 0},
		{"INSERT INTO a (id,n) VALUES (1,'x'),(2,'y')", 2},
		{"INSERT INTO b (id,a_id,t) VALUES (1,1,'p'),(2,2,'q'),(3,NULL,'r')", 3},
		{"UPDATE b SET t=(SELECT n FROM a WHERE a.id=b.a_id) WHERE id=2", 1},
		{"UPDATE b SET t='w' WHERE a_id IN (SELECT id FROM a WHERE n='x')", 1},
		{"UPDATE b SET t='v' WHERE (SELECT 1 FROM a WHERE a.id=b.a_id AND a.n='x' LIMIT 1) IS NOT NULL", 1},
		{"DELETE FROM b WHERE t = (SELECT n FROM a WHERE a.id=b.a_id)", 1},
		{"DELETE FROM b WHERE (SELECT 1 FROM a WHERE a.id=b.a_id LIMIT 1) IS NULL", 1},
		{"INSERT INTO b (id,a_id,t) VALUES (4,1,'p'),(5,NULL,'r')", 2},
		{"UPDATE b SET t='e' WHERE EXISTS (SELECT 1 FROM a WHERE a.id=b.a_id)", 2},
		{"UPDATE b SET t='n' WHERE NOT EXISTS (SELECT 1 FROM a WHERE a.id=b.a_id) AND id=5", 1},
		{"DELETE FROM b WHERE EXISTS (SELECT * FROM a WHERE a.id=b.a_id AND a.n='x')", 2},
	} {
		result, err := db.Exec(ctx, statement.sql)
		if err != nil || (statement.affected > 0 && result.RowsAffected != statement.affected) {
			t.Fatalf("%s = %d, %v; want %d", statement.sql, result.RowsAffected, err, statement.affected)
		}
	}
}

func TestExistsInRawSelect(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "exists.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	ctx := context.Background()
	for _, statement := range []string{
		"CREATE TABLE a (id INTEGER PRIMARY KEY, n TEXT)",
		"INSERT INTO a (id,n) VALUES (1,'x'),(2,'y')",
	} {
		if _, err := db.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	var count int
	rows, err := db.Query(ctx, "SELECT COUNT(*) FROM a AS o WHERE EXISTS (SELECT 1 FROM a WHERE a.id=o.id+1)")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	if !rows.Next() {
		t.Fatal("no rows", rows.Err())
	}
	err = rows.Scan(&count)
	if err != nil || count != 1 {
		t.Fatalf("count = %d, %v; want 1", count, err)
	}
}
