package orm

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v3/db/sqlite"
)

type ctxItem struct {
	Model
	Name string `foundry:"CharField,max_length=80"`
}

func (ctxItem) Meta() Meta { return Meta{TableName: "ctx_items"} }

func init() { _ = TryRegister[ctxItem]() }

func TestContextCancellationPropagates(t *testing.T) {
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "ctx.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	restore := SetDatabase(connection)
	defer restore()
	ctx := context.Background()
	if _, err := connection.Exec(ctx, `CREATE TABLE ctx_items (id INTEGER PRIMARY KEY, name TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	if err := Create(ctx, &ctxItem{Name: "kept"}); err != nil {
		t.Fatal(err)
	}

	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := Objects[ctxItem]().All(cancelled); !errors.Is(err, context.Canceled) {
		t.Fatalf("All with canceled context = %v, want context.Canceled", err)
	}
	if err := Create(cancelled, &ctxItem{Name: "never"}); !errors.Is(err, context.Canceled) {
		t.Fatalf("Create with canceled context = %v, want context.Canceled", err)
	}
	if err := Atomic(cancelled, func(context.Context) error { return nil }); !errors.Is(err, context.Canceled) {
		t.Fatalf("Atomic with canceled context = %v, want context.Canceled", err)
	}
	expired, cancelExpired := context.WithDeadline(ctx, time.Now().Add(-time.Second))
	defer cancelExpired()
	if _, err := Objects[ctxItem]().Filter("Name", "kept").First(expired); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("First with expired context = %v, want context.DeadlineExceeded", err)
	}
	items, err := Objects[ctxItem]().All(ctx)
	if err != nil || len(items) != 1 || items[0].Name != "kept" {
		t.Fatalf("items after canceled writes = %+v, %v", items, err)
	}
}
