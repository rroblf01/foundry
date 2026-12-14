package orm

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/rroblf01/foundry/v3/db/sqlite"
	"github.com/rroblf01/foundry/v3/signals"
)

type signalItem struct {
	Model
	Name string `foundry:"CharField,max_length=100"`
}

func (signalItem) Meta() Meta { return Meta{TableName: "signal_items"} }

func init() { _ = TryRegister[signalItem]() }

func TestModelSignals(t *testing.T) {
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "signals.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	restore := SetDatabase(connection)
	defer restore()
	ctx := context.Background()
	if _, err := connection.Exec(ctx, `CREATE TABLE signal_items (id INTEGER PRIMARY KEY, name TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}

	var events []string
	var created []bool
	disconnectPre := signals.PreSave.Connect(func(sender any, _ map[string]any) error {
		if _, ok := sender.(*signalItem); !ok {
			t.Errorf("pre_save sender = %T", sender)
		}
		events = append(events, "pre_save")
		return nil
	})
	defer disconnectPre()
	disconnectPost := signals.PostSave.Connect(func(_ any, kwargs map[string]any) error {
		events = append(events, "post_save")
		value, _ := kwargs["created"].(bool)
		created = append(created, value)
		return nil
	})
	defer disconnectPost()
	disconnectDeletePre := signals.PreDelete.Connect(func(any, map[string]any) error {
		events = append(events, "pre_delete")
		return nil
	})
	defer disconnectDeletePre()
	disconnectDeletePost := signals.PostDelete.Connect(func(any, map[string]any) error {
		events = append(events, "post_delete")
		return nil
	})
	defer disconnectDeletePost()

	item := signalItem{Name: "one"}
	if err := Create(ctx, &item); err != nil {
		t.Fatal(err)
	}
	if len(events) != 2 || events[0] != "pre_save" || events[1] != "post_save" || !created[0] {
		t.Fatalf("create events = %v %v", events, created)
	}

	events = nil
	item.Name = "two"
	if err := Save(ctx, &item); err != nil {
		t.Fatal(err)
	}
	if len(events) != 2 || created[len(created)-1] {
		t.Fatalf("update events = %v %v", events, created)
	}

	events = nil
	if err := Delete(ctx, &item); err != nil {
		t.Fatal(err)
	}
	if len(events) != 2 || events[0] != "pre_delete" || events[1] != "post_delete" {
		t.Fatalf("delete events = %v", events)
	}

	// A failing receiver aborts the save.
	failing := signals.PreSave.Connect(func(any, map[string]any) error {
		return errors.New("blocked")
	})
	defer failing()
	blocked := signalItem{Name: "blocked"}
	if err := Create(ctx, &blocked); err == nil {
		t.Fatal("create succeeded despite a failing pre_save receiver")
	}
	count, err := Objects[signalItem]().Count(ctx)
	if err != nil || count != 0 {
		t.Fatalf("count after blocked create = %d, %v", count, err)
	}
}
