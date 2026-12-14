package orm

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v2/db/sqlite"
	"github.com/rroblf01/foundry/v2/errs"
)

type helperItem struct {
	Model
	Name    string    `foundry:"CharField,max_length=100,unique"`
	Age     int       `foundry:"IntegerField,default=0"`
	Score   *int      `foundry:"IntegerField,null"`
	Created time.Time `foundry:"DateTimeField,auto_now_add"`
}

func (helperItem) Meta() Meta { return Meta{TableName: "helper_items", Ordering: []string{"id"}} }

func init() { _ = TryRegister[helperItem]() }

func helperDB(t *testing.T) {
	t.Helper()
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "helpers.db"))
	if err != nil {
		t.Fatal(err)
	}
	restore := SetDatabase(connection)
	t.Cleanup(func() {
		_ = connection.Close()
		restore()
	})
	if _, err := connection.Exec(context.Background(), `CREATE TABLE helper_items (
		id INTEGER PRIMARY KEY,
		name TEXT NOT NULL,
		age INTEGER NOT NULL DEFAULT 0,
		score INTEGER,
		created TEXT NOT NULL
	)`); err != nil {
		t.Fatal(err)
	}
}

func TestGetOrCreate(t *testing.T) {
	helperDB(t)
	ctx := context.Background()

	item, created, err := Objects[helperItem]().GetOrCreate(ctx, map[string]any{"Age": 30}, "Name", "alice")
	if err != nil || !created {
		t.Fatalf("first get_or_create = %v, %v, %v", item, created, err)
	}
	if item.ID == 0 || item.Age != 30 {
		t.Fatalf("item = %+v", item)
	}
	again, created, err := Objects[helperItem]().GetOrCreate(ctx, map[string]any{"Age": 99}, "Name", "alice")
	if err != nil || created || again.ID != item.ID || again.Age != 30 {
		t.Fatalf("second get_or_create = %+v, %v, %v", again, created, err)
	}
	count, err := Objects[helperItem]().Count(ctx)
	if err != nil || count != 1 {
		t.Fatalf("count = %d, %v", count, err)
	}
}

func TestUpdateOrCreate(t *testing.T) {
	helperDB(t)
	ctx := context.Background()
	if _, _, err := Objects[helperItem]().GetOrCreate(ctx, map[string]any{"Age": 20}, "Name", "alice"); err != nil {
		t.Fatal(err)
	}
	item, created, err := Objects[helperItem]().UpdateOrCreate(ctx, map[string]any{"Age": 42}, "Name", "alice")
	if err != nil || created || item.Age != 42 {
		t.Fatalf("update = %+v, %v, %v", item, created, err)
	}
	createdItem, created, err := Objects[helperItem]().UpdateOrCreate(ctx, map[string]any{"Age": 7}, "Name", "bob")
	if err != nil || !created || createdItem.Age != 7 {
		t.Fatalf("create = %+v, %v, %v", createdItem, created, err)
	}
}

func TestInBulkAndLatest(t *testing.T) {
	helperDB(t)
	ctx := context.Background()
	names := []string{"alice", "bob", "carol"}
	ages := []int{40, 20, 30}
	for i, name := range names {
		if err := Objects[helperItem]().Create(ctx, &helperItem{Name: name, Age: ages[i]}); err != nil {
			t.Fatal(err)
		}
	}
	all, err := Objects[helperItem]().All(ctx)
	if err != nil || len(all) != 3 {
		t.Fatalf("all = %d, %v", len(all), err)
	}
	ids := []int64{all[0].ID, all[2].ID}
	bulk, err := Objects[helperItem]().InBulk(ctx, ids)
	if err != nil || len(bulk) != 2 || bulk[all[0].ID].Name != "alice" {
		t.Fatalf("in_bulk = %v, %v", bulk, err)
	}
	empty, err := Objects[helperItem]().InBulk(ctx, nil)
	if err != nil || len(empty) != 0 {
		t.Errorf("empty in_bulk = %v, %v", empty, err)
	}

	latest, err := Objects[helperItem]().Latest(ctx, "Age")
	if err != nil || latest.Name != "alice" {
		t.Fatalf("latest = %+v, %v", latest, err)
	}
	earliest, err := Objects[helperItem]().Earliest(ctx, "Age")
	if err != nil || earliest.Name != "bob" {
		t.Fatalf("earliest = %+v, %v", earliest, err)
	}
	if _, err := Objects[helperItem]().Filter("Name", "nobody").Latest(ctx, "Age"); !errors.Is(err, errs.ErrDoesNotExist) {
		t.Errorf("empty latest error = %v", err)
	}
}

func TestBulkUpdate(t *testing.T) {
	helperDB(t)
	ctx := context.Background()
	first := helperItem{Name: "alice", Age: 20}
	second := helperItem{Name: "bob", Age: 30}
	if err := BulkCreate(ctx, []helperItem{first, second}); err != nil {
		t.Fatal(err)
	}
	items, err := Objects[helperItem]().OrderBy("id").All(ctx)
	if err != nil {
		t.Fatal(err)
	}
	items[0].Age = 21
	items[1].Age = 31
	if err := BulkUpdate(ctx, items, "Age"); err != nil {
		t.Fatalf("bulk update: %v", err)
	}
	reloaded, err := Objects[helperItem]().OrderBy("id").All(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if reloaded[0].Age != 21 || reloaded[1].Age != 31 {
		t.Fatalf("reloaded = %+v", reloaded)
	}

	items[1].Name = items[0].Name
	if err := BulkUpdate(ctx, items, "Name"); !errors.Is(err, errs.ErrIntegrity) {
		t.Fatalf("duplicate bulk update error = %v", err)
	}
	unchanged, _ := Objects[helperItem]().Filter("ID", items[1].ID).First(ctx)
	if unchanged.Name != "bob" {
		t.Errorf("failed bulk update was partially applied: %+v", unchanged)
	}

	unsaved := helperItem{Name: "ghost"}
	if err := Objects[helperItem]().BulkUpdate(ctx, []helperItem{unsaved}, "Age"); !errors.Is(err, errs.ErrDoesNotExist) {
		t.Errorf("unsaved error = %v", err)
	}
}

func TestPackageLevelHelpers(t *testing.T) {
	helperDB(t)
	ctx := context.Background()
	item, created, err := GetOrCreate[helperItem](ctx, map[string]any{"Age": 10}, "Name", "pkg")
	if err != nil || !created {
		t.Fatalf("GetOrCreate = %v, %v, %v", item, created, err)
	}
	if _, created, err := UpdateOrCreate[helperItem](ctx, map[string]any{"Age": 11}, "Name", "pkg"); err != nil || created {
		t.Errorf("UpdateOrCreate = %v, %v", created, err)
	}
	if _, err := InBulk[helperItem](ctx, []int64{item.ID}); err != nil {
		t.Error(err)
	}
	if err := BulkUpdate[helperItem](ctx, []helperItem{*item}, "Age"); err != nil {
		t.Error(err)
	}
}
