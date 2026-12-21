package orm

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"testing"

	"github.com/rroblf01/foundry/v3/db/postgres"
	"github.com/rroblf01/foundry/v3/db/sqlite"
	"github.com/rroblf01/foundry/v3/errs"
	"github.com/rroblf01/foundry/v3/internal/testenv"
)

type setItem struct {
	Model
	Name  string `foundry:"CharField,max_length=100"`
	Score int    `foundry:"IntegerField,default=0"`
}

func (setItem) Meta() Meta { return Meta{TableName: "set_items", Ordering: []string{"ID"}} }

func init() { _ = TryRegister[setItem]() }

func setDB(t *testing.T) {
	t.Helper()
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "sets.db"))
	if err != nil {
		t.Fatal(err)
	}
	restore := SetDatabase(connection)
	t.Cleanup(func() {
		_ = connection.Close()
		restore()
	})
	if _, err := connection.Exec(context.Background(), `CREATE TABLE set_items (id INTEGER PRIMARY KEY, name TEXT NOT NULL, score INTEGER NOT NULL DEFAULT 0)`); err != nil {
		t.Fatal(err)
	}
	for _, item := range []*setItem{
		{Name: "alpha", Score: 1}, {Name: "beta", Score: 2}, {Name: "gamma", Score: 3},
		{Name: "alpha", Score: 4}, {Name: "beta", Score: 5},
	} {
		if err := Create(context.Background(), item); err != nil {
			t.Fatal(err)
		}
	}
}

func names(items []setItem) []string {
	out := make([]string, len(items))
	for i := range items {
		out[i] = items[i].Name
	}
	sort.Strings(out)
	return out
}

func TestSetOperations(t *testing.T) {
	setDB(t)
	ctx := context.Background()
	union, err := Objects[setItem]().Filter("Name", "alpha").Union(Objects[setItem]().Filter("Name", "beta"), false).All(ctx)
	if err != nil || len(union) != 4 || len(names(union)) != 4 {
		t.Fatalf("union = %+v, %v", union, err)
	}
	all, err := Objects[setItem]().Filter("Score__gte", 2).Union(Objects[setItem]().Filter("Score__lte", 4), true).All(ctx)
	if err != nil || len(all) != 8 {
		t.Fatalf("union all = %d, %v", len(all), err)
	}
	intersection, err := Objects[setItem]().Filter("Score__gte", 2).Intersection(Objects[setItem]().Filter("Score__lte", 4), false).All(ctx)
	if err != nil || len(intersection) != 3 {
		t.Fatalf("intersection = %+v, %v", intersection, err)
	}
	difference, err := Objects[setItem]().Filter("Score__gte", 2).Difference(Objects[setItem]().Filter("Score__lte", 4), false).All(ctx)
	if err != nil || len(difference) != 1 || difference[0].Score != 5 {
		t.Fatalf("difference = %+v, %v", difference, err)
	}
	if _, err := Objects[setItem]().Union(Objects[setItem](), false).All(ctx); err != nil {
		t.Fatalf("self union = %v", err)
	}
}

func TestNone(t *testing.T) {
	setDB(t)
	ctx := context.Background()
	none := Objects[setItem]().None()
	items, err := none.All(ctx)
	if err != nil || len(items) != 0 {
		t.Fatalf("none = %+v, %v", items, err)
	}
	if count, err := none.Count(ctx); err != nil || count != 0 {
		t.Fatalf("count = %d, %v", count, err)
	}
	if exists, err := none.Exists(ctx); err != nil || exists {
		t.Fatalf("exists = %v, %v", exists, err)
	}
	if _, err := none.First(ctx); !errors.Is(err, errs.ErrDoesNotExist) {
		t.Fatalf("first = %v", err)
	}
}

func TestIteratorChunks(t *testing.T) {
	setDB(t)
	ctx := context.Background()
	iterator, err := Objects[setItem]().Iterator(ctx, 2)
	if err != nil {
		t.Fatal(err)
	}
	defer iterator.Close()
	var ids []int64
	for iterator.Next() {
		ids = append(ids, iterator.Item().ID)
	}
	if err := iterator.Err(); err != nil {
		t.Fatal(err)
	}
	if len(ids) != 5 {
		t.Fatalf("ids = %v", ids)
	}
	for i := 1; i < len(ids); i++ {
		if ids[i] <= ids[i-1] {
			t.Fatalf("ids not ordered: %v", ids)
		}
	}
}

func TestSelectForUpdateOfAndExplainSQLite(t *testing.T) {
	setDB(t)
	ctx := context.Background()
	qs := Objects[setItem]().SelectForUpdateOf("set_items")
	if !qs.forUpdate || len(qs.forUpdateOf) != 1 {
		t.Fatalf("for update = %+v", qs)
	}
	if _, err := qs.All(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := Objects[setItem]().Explain(ctx, false); !errors.Is(err, errs.ErrNotSupported) {
		t.Fatalf("explain = %v", err)
	}
}

func TestSetOperationsPostgres(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		testenv.Skip(t, "TEST_DATABASE_URL", "set TEST_DATABASE_URL to run PostgreSQL set operation tests")
	}
	ctx := context.Background()
	pool, err := postgres.OpenDSN(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	restore := SetDatabase(pool)
	defer restore()
	if _, err := pool.Exec(ctx, `CREATE TABLE IF NOT EXISTS set_items (id BIGSERIAL PRIMARY KEY, name TEXT NOT NULL, score BIGINT NOT NULL DEFAULT 0)`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `DELETE FROM set_items`); err != nil {
		t.Fatal(err)
	}
	for _, item := range []*setItem{{Name: "alpha", Score: 1}, {Name: "beta", Score: 2}, {Name: "gamma", Score: 3}} {
		if err := Create(ctx, item); err != nil {
			t.Fatal(err)
		}
	}
	union, err := Objects[setItem]().Filter("Name", "alpha").Union(Objects[setItem]().Filter("Name", "beta"), false).All(ctx)
	if err != nil || len(union) != 2 {
		t.Fatalf("union = %+v, %v", union, err)
	}
	intersection, err := Objects[setItem]().Filter("Score__gte", 2).Intersection(Objects[setItem]().Filter("Score__lte", 3), false).All(ctx)
	if err != nil || len(intersection) != 2 {
		t.Fatalf("intersection = %+v, %v", intersection, err)
	}
	difference, err := Objects[setItem]().Filter("Score__gte", 2).Difference(Objects[setItem]().Filter("Score__lte", 2), false).All(ctx)
	if err != nil || len(difference) != 1 || difference[0].Score != 3 {
		t.Fatalf("difference = %+v, %v", difference, err)
	}
	lines, err := Objects[setItem]().Filter("Score__gte", 2).Explain(ctx, false)
	if err != nil || len(lines) == 0 {
		t.Fatalf("explain = %v, %v", lines, err)
	}
	if _, err := Objects[setItem]().SelectForUpdateOf("set_items").All(ctx); err != nil {
		t.Fatalf("select for update of = %v", err)
	}
}
