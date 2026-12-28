package foundry_test

import (
	"context"
	"errors"
	"net/http"
	"path/filepath"
	"testing"

	"github.com/rroblf01/foundry/v3"
	"github.com/rroblf01/foundry/v3/db/sqlite"
	"github.com/rroblf01/foundry/v3/orm"
)

type rootWrappedItem struct {
	foundry.Model
	Name  string `foundry:"CharField,max_length=100"`
	Score int    `foundry:"IntegerField,default=0"`
}

func (rootWrappedItem) Meta() foundry.Meta {
	return foundry.Meta{TableName: "root_wrapped_items", Ordering: []string{"ID"}}
}

type rootRegisteredItem struct {
	foundry.Model
	Name string `foundry:"CharField,max_length=50"`
}

func (rootRegisteredItem) Meta() foundry.Meta {
	return foundry.Meta{TableName: "root_registered_items"}
}

func init() { foundry.Register[rootRegisteredItem]() }

func TestRootWrappersAndAliases(t *testing.T) {
	if err := foundry.TryRegister[rootWrappedItem](); err != nil {
		t.Fatal(err)
	}
	if foundry.NewHookResponse() == nil {
		t.Fatal("NewHookResponse returned nil")
	}
	validation := foundry.NewValidationError("bad %s", "value")
	var target *foundry.ValidationError
	if !errors.As(validation, &target) || !errors.Is(validation, foundry.ErrValidationFailed) {
		t.Fatalf("validation error = %v", validation)
	}
	field := foundry.NewFieldError("Name", "required")
	if field == nil || field.Error() == "" {
		t.Fatalf("field error = %v", field)
	}
	if err := foundry.ImproperlyConfigured("bad config"); !errors.Is(err, foundry.ErrImproperlyConfigured) {
		t.Fatalf("ImproperlyConfigured = %v", err)
	}
	if foundry.Path("/items/<int:id>", func(http.ResponseWriter, *foundry.Request) {}, "item") == nil ||
		foundry.Patterns() == nil || foundry.Include("/api/") == nil {
		t.Fatal("router wrappers returned nil")
	}

	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "root.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	restore := orm.SetDatabase(connection)
	defer restore()
	ctx := context.Background()
	if _, err := connection.Exec(ctx, `CREATE TABLE root_wrapped_items (id INTEGER PRIMARY KEY, name TEXT NOT NULL, score INTEGER NOT NULL DEFAULT 0)`); err != nil {
		t.Fatal(err)
	}

	item := rootWrappedItem{Name: "alpha", Score: 3}
	if err := foundry.Create(ctx, &item); err != nil {
		t.Fatal(err)
	}
	foundry.RegisterApp(foundry.AppConfig{Name: "root-alias-test"})
	if count, err := foundry.Objects[rootWrappedItem]().Count(ctx); err != nil || count != 1 {
		t.Fatalf("count = %d, %v", count, err)
	}
	item.Score = 5
	if err := foundry.Save(ctx, &item); err != nil {
		t.Fatal(err)
	}
	bulk := []rootWrappedItem{{Name: "beta", Score: 7}, {Name: "gamma", Score: 11}}
	if err := foundry.BulkCreate(ctx, bulk); err != nil {
		t.Fatal(err)
	}
	for i := range bulk {
		bulk[i].Score += 1
	}
	if err := foundry.BulkUpdate(ctx, bulk, "Score"); err != nil {
		t.Fatal(err)
	}
	got, created, err := foundry.GetOrCreate[rootWrappedItem](ctx, map[string]any{"Score": 2}, "Name", "delta")
	if err != nil || !created || got.ID == 0 {
		t.Fatalf("GetOrCreate = %+v, %v, %v", got, created, err)
	}
	updated, created, err := foundry.UpdateOrCreate[rootWrappedItem](ctx, map[string]any{"Score": 9}, "Name", "delta")
	if err != nil || created || updated.Score != 9 {
		t.Fatalf("UpdateOrCreate = %+v, %v, %v", updated, created, err)
	}
	aggregates, err := foundry.Objects[rootWrappedItem]().Aggregate(ctx,
		foundry.Sum("Score").As("sum"),
		foundry.Avg("Score").As("avg"),
		foundry.Min("Score").As("min"),
		foundry.Max("Score").As("max"),
		foundry.Count("").As("count"),
	)
	if err != nil || aggregates["count"].(int64) != 4 {
		t.Fatalf("aggregates = %+v, %v", aggregates, err)
	}
	raw, err := foundry.Raw[rootWrappedItem](ctx, `SELECT id, name, score FROM root_wrapped_items WHERE name = ?`, "beta")
	if err != nil || len(raw) != 1 || raw[0].Name != "beta" {
		t.Fatalf("Raw = %+v, %v", raw, err)
	}
	if _, err := foundry.RawExec(ctx, `UPDATE root_wrapped_items SET score = score + 1 WHERE name = ?`, "beta"); err != nil {
		t.Fatal(err)
	}
	query := foundry.Objects[rootWrappedItem]().FilterQ(foundry.Q("Score__gte", 10)).OrderBy("Score")
	if matched, err := query.Count(ctx); err != nil || matched != 1 {
		t.Fatalf("Q aggregate count = %d, %v", matched, err)
	}
	if foundry.InAtomic(ctx) {
		t.Fatal("bare context reported atomic")
	}
	if err := foundry.Atomic(ctx, func(txCtx context.Context) error {
		if !foundry.InAtomic(txCtx) {
			t.Error("transaction context is not atomic")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := foundry.AtomicOn(ctx, "default", func(context.Context) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if err := foundry.AtomicWrite(ctx, "root_wrapped_items", func(context.Context) error { return nil }); err != nil {
		t.Fatal(err)
	}
	restoreObserver := foundry.SetQueryObserver(func(foundry.QueryEvent) {})
	restoreObserver()
	drain := foundry.NewDrain()
	if foundry.ReadinessHandlerWithDrain(nil, drain) == nil {
		t.Fatal("ReadinessHandlerWithDrain returned nil")
	}
	if err := foundry.Delete(ctx, &item); err != nil {
		t.Fatal(err)
	}
}
