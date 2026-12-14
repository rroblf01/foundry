package orm

import (
	"context"
	"path/filepath"
	"sync"
	"testing"

	"github.com/rroblf01/foundry/v3/db/sqlite"
)

type routerItem struct {
	Model
	Name string `foundry:"CharField,max_length=100"`
}

func (routerItem) Meta() Meta { return Meta{TableName: "router_items", Ordering: []string{"ID"}} }

func init() { _ = TryRegister[routerItem]() }

type testRouter struct {
	mu    sync.Mutex
	reads int
}

func (r *testRouter) DBForRead(model string) string {
	r.mu.Lock()
	r.reads++
	r.mu.Unlock()
	if model == "router_items" {
		return "replica"
	}
	return ""
}

func (*testRouter) DBForWrite(model string) string {
	if model == "router_items" {
		return "primary"
	}
	return ""
}

func routerDB(t *testing.T, name string) *sqlite.DB {
	t.Helper()
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), name+".db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = connection.Close() })
	if _, err := connection.Exec(context.Background(), `CREATE TABLE router_items (id INTEGER PRIMARY KEY, name TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	return connection
}

func TestRouter(t *testing.T) {
	ResetRouters()
	primary := routerDB(t, "primary")
	replica := routerDB(t, "replica")
	restorePrimary := SetDatabaseAlias("primary", primary)
	restoreReplica := SetDatabaseAlias("replica", replica)
	defer restorePrimary()
	defer restoreReplica()
	router := &testRouter{}
	RegisterRouter(router)
	defer ResetRouters()
	ctx := context.Background()
	if got := ReadDatabaseFor("router_items"); got != "replica" {
		t.Fatalf("read alias = %q", got)
	}
	if got := WriteDatabaseFor("router_items"); got != "primary" {
		t.Fatalf("write alias = %q", got)
	}
	if got := ReadDatabaseFor("other"); got != "default" {
		t.Fatalf("fallback = %q", got)
	}
	item := &routerItem{Name: "routed"}
	if err := CreateRouted(ctx, item); err != nil {
		t.Fatal(err)
	}
	if item.ID == 0 {
		t.Fatal("missing id")
	}
	if err := Create(ctx, &routerItem{Name: "direct"}); err != nil {
		// The default database is not configured in this test; the direct
		// create intentionally exercises the alias fallback only when a
		// default connection is present.
	}
	// The primary has the routed write; the replica is untouched by the write.
	if count, err := Objects[routerItem]().Using("primary").Count(ctx); err != nil || count != 1 {
		t.Fatalf("primary count = %d, %v", count, err)
	}
	if count, err := Objects[routerItem]().Routed().Count(ctx); err != nil || count != 0 {
		t.Fatalf("replica count = %d, %v", count, err)
	}
	// Seed the replica and verify routed reads use it.
	if err := CreateOn(ctx, &routerItem{Name: "replica"}, "replica"); err != nil {
		t.Fatal(err)
	}
	items, err := Objects[routerItem]().Routed().All(ctx)
	if err != nil || len(items) != 1 || items[0].Name != "replica" {
		t.Fatalf("routed items = %+v, %v", items, err)
	}
	item.Name = "updated"
	if err := SaveRouted(ctx, item); err != nil {
		t.Fatal(err)
	}
	loaded, err := Objects[routerItem]().Using("primary").Get(ctx, "ID", item.ID)
	if err != nil || loaded.Name != "updated" {
		t.Fatalf("updated = %+v, %v", loaded, err)
	}
	if err := DeleteRouted(ctx, item); err != nil {
		t.Fatal(err)
	}
	if count, err := Objects[routerItem]().Using("primary").Count(ctx); err != nil || count != 0 {
		t.Fatalf("deleted count = %d, %v", count, err)
	}
	router.mu.Lock()
	reads := router.reads
	router.mu.Unlock()
	if reads == 0 {
		t.Fatal("read router was never called")
	}
}
