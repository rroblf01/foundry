package orm

import (
	"context"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v3/db"
	"github.com/rroblf01/foundry/v3/db/sqlite"
)

type observerItem struct {
	Model
	Name string `foundry:"CharField,max_length=100"`
}

func (observerItem) Meta() Meta { return Meta{TableName: "observer_items", Ordering: []string{"ID"}} }

func init() { _ = TryRegister[observerItem]() }

func TestQueryObserverSQLiteEventsAndRedaction(t *testing.T) {
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "observer.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	ctx := context.Background()
	if _, err := connection.Exec(ctx, `CREATE TABLE observer_items (id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	previous := dbOverride
	dbOverride = connection
	t.Cleanup(func() { dbOverride = previous })

	if wrapped, err := database(ctx, "default"); err != nil {
		t.Fatal(err)
	} else if _, ok := wrapped.(*observedConn); ok {
		t.Fatal("observer disabled still wrapped the connection")
	}

	var mu sync.Mutex
	var events []db.QueryEvent
	restore := SetQueryObserver(func(event db.QueryEvent) {
		mu.Lock()
		events = append(events, event)
		mu.Unlock()
	})
	defer restore()
	if wrapped, err := database(ctx, "default"); err != nil {
		t.Fatal(err)
	} else if _, ok := wrapped.(*observedConn); !ok {
		t.Fatal("observer enabled did not wrap the connection")
	}

	item := &observerItem{Name: "alice"}
	if err := Create(ctx, item); err != nil {
		t.Fatal(err)
	}
	items, err := Objects[observerItem]().Filter("Name", "alice").All(ctx)
	if err != nil || len(items) != 1 {
		t.Fatalf("items=%v err=%v", items, err)
	}
	if _, err := Raw[observerItem](ctx, `SELECT id, name FROM observer_items WHERE name = 'very-secret'`); err != nil {
		t.Fatal(err)
	}
	if err := Atomic(ctx, func(ctx context.Context) error {
		item.Name = "bob"
		return Save(ctx, item)
	}); err != nil {
		t.Fatal(err)
	}

	mu.Lock()
	captured := append([]db.QueryEvent(nil), events...)
	mu.Unlock()
	if len(captured) < 4 {
		t.Fatalf("captured %d events: %+v", len(captured), captured)
	}
	var sawInsert, sawSelect, sawBegin, sawCommit, sawTxQuery bool
	for _, event := range captured {
		if strings.Contains(event.SQL, "very-secret") {
			t.Fatalf("observer leaked SQL literal: %+v", event)
		}
		if event.ArgsFingerprint == 0 && event.ArgCount > 0 {
			t.Fatalf("missing args fingerprint: %+v", event)
		}
		switch event.Kind {
		case "begin":
			sawBegin = true
		case "commit":
			sawCommit = true
		case "exec":
			if event.Table == "observer_items" && event.RowsAffected == 1 {
				sawInsert = true
			}
		case "query", "select":
			if event.Table == "observer_items" && event.Model == "observerItem" {
				sawSelect = true
			}
			if event.InTx {
				sawTxQuery = true
			}
		}
		if event.InTx && event.Kind == "exec" {
			sawTxQuery = true
		}
	}
	if !sawInsert || !sawSelect || !sawBegin || !sawCommit || !sawTxQuery {
		t.Fatalf("missing event kinds insert=%v select=%v begin=%v commit=%v txQuery=%v events=%+v",
			sawInsert, sawSelect, sawBegin, sawCommit, sawTxQuery, captured)
	}
	// Restoring removes the observer.
	restore()
	events = nil
	if _, err := Objects[observerItem]().Count(ctx); err != nil {
		t.Fatal(err)
	}
	if len(events) != 0 {
		t.Fatalf("observer still received events after restore: %+v", events)
	}
	// Context-scoped observers receive events without installing a global hook.
	contextEvents := 0
	contextCtx := db.WithObserver(ctx, func(event db.QueryEvent) {
		if event.Kind == "query" || event.Kind == "select" {
			contextEvents++
		}
	})
	if _, err := Objects[observerItem]().Count(contextCtx); err != nil {
		t.Fatal(err)
	}
	if contextEvents == 0 {
		t.Fatal("context observer received no events")
	}
}

func TestQueryObserverPoolWaitRecorded(t *testing.T) {
	ctx, trace := db.WithQueryTrace(context.Background())
	db.RecordPoolWait(ctx, 5*time.Millisecond)
	db.RecordPoolWait(ctx, 7*time.Millisecond)
	if trace.PoolWait != 12*time.Millisecond {
		t.Fatalf("pool wait = %v", trace.PoolWait)
	}
}
