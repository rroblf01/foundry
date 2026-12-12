//go:build !windows && !plan9 && !js && !wasip1

package sqlite

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

func TestWritesLockAcrossHandles(t *testing.T) {
	path := filepath.Join(t.TempDir(), "locking.db")
	first, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	ctx := context.Background()
	if _, err := first.Exec(ctx, `CREATE TABLE lock_t (id INTEGER PRIMARY KEY, name TEXT)`); err != nil {
		t.Fatal(err)
	}
	second, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	tx, err := first.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO lock_t (id, name) VALUES (1, 'first')`); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := second.Exec(ctx, `INSERT INTO lock_t (id, name) VALUES (2, 'second')`)
		done <- err
	}()
	select {
	case err := <-done:
		t.Fatalf("second writer did not block: %v", err)
	case <-time.After(150 * time.Millisecond):
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("second writer: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("second writer did not resume after commit")
	}

	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	if err := second.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	var rows [][]any
	if err := reopened.ScanTable("lock_t", func(_ int64, values []any) error {
		rows = append(rows, append([]any(nil), values...))
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("rows = %+v", rows)
	}
}
