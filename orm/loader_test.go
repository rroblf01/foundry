package orm

import (
	"context"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v3/db"
	"github.com/rroblf01/foundry/v3/db/sqlite"
)

type loaderItem struct {
	Model
	Name string `foundry:"CharField,max_length=80"`
}

func (loaderItem) Meta() Meta { return Meta{TableName: "loader_items"} }

func init() { _ = TryRegister[loaderItem]() }

func TestLoaderCachesAndBatches(t *testing.T) {
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "loader.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	ctx := context.Background()
	if _, err := connection.Exec(ctx, `CREATE TABLE loader_items (id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	restoreDB := SetDatabase(connection)
	defer restoreDB()
	var items []loaderItem
	for i := 0; i < 12; i++ {
		item := loaderItem{Name: "item-" + string(rune('a'+i))}
		if err := Create(ctx, &item); err != nil {
			t.Fatal(err)
		}
		items = append(items, item)
	}

	var queries atomic.Int64
	restoreObserver := SetQueryObserver(func(event db.QueryEvent) {
		if event.Kind == "select" || event.Kind == "query" {
			queries.Add(1)
		}
	})
	defer restoreObserver()

	loader := NewLoader[loaderItem]()
	loader.BatchWindow = 5 * time.Millisecond
	ids := []any{items[0].ID, items[1].ID, items[2].ID, items[2].ID}
	loaded, err := loader.LoadMany(ctx, ids)
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded) != 3 || loaded[items[0].ID].Name != "item-a" {
		t.Fatalf("LoadMany = %+v", loaded)
	}
	if queries.Load() != 1 {
		t.Fatalf("LoadMany queries = %d, want 1", queries.Load())
	}

	// Cached entities do not issue another query, and Mutate of the DB is not
	// visible until invalidation.
	if _, err := connection.Exec(ctx, `UPDATE loader_items SET name = 'changed' WHERE id = ?`, items[0].ID); err != nil {
		t.Fatal(err)
	}
	again, err := loader.Load(ctx, items[0].ID)
	if err != nil || again.Name != "item-a" {
		t.Fatalf("cached Load = %+v, %v", again, err)
	}
	if queries.Load() != 1 {
		t.Fatalf("cached Load issued query: %d", queries.Load())
	}
	if err := loader.Invalidate(items[0].ID); err != nil {
		t.Fatal(err)
	}
	refreshed, err := loader.Load(ctx, items[0].ID)
	if err != nil || refreshed.Name != "changed" {
		t.Fatalf("refreshed Load = %+v, %v", refreshed, err)
	}

	// Concurrent Load calls are coalesced into one batch query.
	loader.Invalidate(items[0].ID)
	queries.Store(0)
	var wg sync.WaitGroup
	results := make([]*loaderItem, 6)
	errs := make([]error, 6)
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			results[i], errs[i] = loader.Load(ctx, items[i+3].ID)
		}(i)
	}
	wg.Wait()
	for i := 0; i < 6; i++ {
		if errs[i] != nil || results[i] == nil {
			t.Fatalf("concurrent Load %d = %+v, %v", i, results[i], errs[i])
		}
	}
	if queries.Load() != 1 {
		t.Fatalf("concurrent Load queries = %d, want 1", queries.Load())
	}

	// Missing keys return nil/nil and are omitted from LoadMany.
	missingID := int64(9999)
	if missing, err := loader.Load(ctx, missingID); err != nil || missing != nil {
		t.Fatalf("missing Load = %+v, %v", missing, err)
	}
	missing, err := loader.LoadMany(ctx, []any{items[0].ID, missingID})
	if err != nil || missing[items[0].ID] == nil || len(missing) != 1 {
		t.Fatalf("missing LoadMany = %+v, %v", missing, err)
	}

	// Prime stores a caller-provided entity.
	primed := &loaderItem{Model: Model{ID: 777}, Name: "primed"}
	if err := loader.Prime(primed); err != nil {
		t.Fatal(err)
	}
	if got, err := loader.Load(ctx, int64(777)); err != nil || got != primed {
		t.Fatalf("primed Load = %+v, %v", got, err)
	}
	if loader.Len() < 2 {
		t.Fatalf("Len = %d", loader.Len())
	}
	loader.Clear()
	if loader.Len() != 0 {
		t.Fatalf("Len after Clear = %d", loader.Len())
	}
}

type loaderCompositeItem struct {
	Model
	A int `foundry:"IntegerField,primary_key"`
	B int `foundry:"IntegerField,primary_key"`
}

func (loaderCompositeItem) Meta() Meta {
	return Meta{TableName: "loader_composite_items", PrimaryKey: []string{"A", "B"}}
}

func init() { _ = TryRegister[loaderCompositeItem]() }

func TestLoaderValidation(t *testing.T) {
	composite := NewLoader[loaderCompositeItem]()
	if _, err := composite.Load(context.Background(), 1); err == nil {
		t.Fatal("composite primary key loader accepted")
	}
	var nilLoader *Loader[loaderItem]
	if _, err := nilLoader.Load(context.Background(), 1); err == nil {
		t.Fatal("nil loader accepted")
	}
	loader := NewLoader[loaderItem]()
	if _, err := loader.Load(context.Background(), nil); err == nil {
		t.Fatal("nil id accepted")
	}
	if err := loader.Prime(nil); err == nil {
		t.Fatal("nil Prime accepted")
	}
}
