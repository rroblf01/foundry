package sqlite

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
)

func TestSQLiteEnforcesNotNullAndCheckConstraints(t *testing.T) {
	connection, err := Open(filepath.Join(t.TempDir(), "constraints.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	ctx := context.Background()
	if _, err := connection.Exec(ctx, `CREATE TABLE enforced (
		id INTEGER PRIMARY KEY,
		name TEXT NOT NULL,
		score INTEGER CHECK (score >= 0)
	)`); err != nil {
		t.Fatal(err)
	}
	if _, err := connection.Exec(ctx, `INSERT INTO enforced (id, name, score) VALUES (1, NULL, 1)`); !errors.Is(err, ErrConstraint) {
		t.Fatalf("NULL NOT NULL insert error = %v", err)
	}
	if _, err := connection.Exec(ctx, `INSERT INTO enforced (id, name, score) VALUES (1, 'bad', -1)`); !errors.Is(err, ErrConstraint) {
		t.Fatalf("CHECK insert error = %v", err)
	}
	if _, err := connection.Exec(ctx, `INSERT INTO enforced (id, name, score) VALUES (1, 'ok', 1)`); err != nil {
		t.Fatal(err)
	}
	if _, err := connection.Exec(ctx, `UPDATE enforced SET score = -2 WHERE id = 1`); !errors.Is(err, ErrConstraint) {
		t.Fatalf("CHECK update error = %v", err)
	}
	if _, err := connection.Exec(ctx, `UPDATE enforced SET name = NULL WHERE id = 1`); !errors.Is(err, ErrConstraint) {
		t.Fatalf("NOT NULL update error = %v", err)
	}
}
