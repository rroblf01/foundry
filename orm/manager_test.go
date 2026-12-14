package orm

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3/db/sqlite"
)

type managedItem struct {
	Model
	Name            string `foundry:"CharField,max_length=100"`
	Saved           bool   `foundry:"-"`
	Deleted         bool   `foundry:"-"`
	BeforeSaveCalls int    `foundry:"-"`
}

func (managedItem) Meta() Meta { return Meta{TableName: "managed_items"} }

func (m *managedItem) BeforeSave(context.Context) error {
	m.BeforeSaveCalls++
	m.Name = strings.ToUpper(m.Name)
	return nil
}

func (m *managedItem) AfterSave(context.Context) error {
	m.Saved = true
	return nil
}

func (m *managedItem) BeforeDelete(context.Context) error { return nil }

func (m *managedItem) AfterDelete(context.Context) error {
	m.Deleted = true
	return nil
}

func (m *managedItem) Validate(context.Context) error {
	if strings.EqualFold(m.Name, "invalid") {
		return errors.New("invalid item")
	}
	return nil
}

type managedManager struct{ Manager[managedItem] }

func (m managedManager) Named(ctx context.Context, name string) ([]managedItem, error) {
	return m.Filter("Name", name).All(ctx)
}

var ManagedItems managedManager

func TestCustomManagerAndModelHooks(t *testing.T) {
	ctx := context.Background()
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "manager.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	restore := SetDatabase(connection)
	defer restore()
	if _, err := connection.Exec(ctx, `CREATE TABLE managed_items (id INTEGER PRIMARY KEY, name TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	if err := TryRegister[managedItem](); err != nil {
		t.Fatal(err)
	}
	item := &managedItem{Name: "alice"}
	if err := ManagedItems.Create(ctx, item); err != nil {
		t.Fatal(err)
	}
	if item.Name != "ALICE" || !item.Saved || item.BeforeSaveCalls != 1 {
		t.Fatalf("hooks = %+v", item)
	}
	items, err := ManagedItems.Named(ctx, "ALICE")
	if err != nil || len(items) != 1 || items[0].ID != item.ID {
		t.Fatalf("manager query = %+v, %v", items, err)
	}
	if count, err := ManagedItems.Count(ctx); err != nil || count != 1 {
		t.Fatalf("count = %d, %v", count, err)
	}

	invalid := &managedItem{Name: "invalid"}
	if err := Validate(ctx, invalid); err == nil {
		t.Fatal("model Validate hook accepted invalid data")
	}
	if err := ManagedItems.Create(ctx, invalid); err != nil {
		t.Fatal(err)
	}

	if err := item.Delete(ctx); err != nil {
		t.Fatal(err)
	}
	if !item.Deleted {
		t.Fatal("AfterDelete hook did not run")
	}
}
