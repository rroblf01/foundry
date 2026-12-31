package orm

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3/db"
	"github.com/rroblf01/foundry/v3/errs"
)

func TestAggregateSQLAndValues(t *testing.T) {
	fake := &fakeDB{rows: &fakeRows{
		columns: []string{"sum_age", "avg_age", "min_age", "max_age", "count"},
		data:    [][]any{{"60", "20.0", int64(10), int64(30), int64(3)}},
	}}
	useFake(t, fake)

	result, err := Objects[testAuthor]().Filter("active", true).Aggregate(context.Background(),
		Sum("Age").As("sum_age"),
		Avg("Age"),
		Min("Age"),
		Max("Age"),
		CountAgg(""),
	)
	if err != nil {
		t.Fatalf("Aggregate: %v", err)
	}
	if result["sum_age"] != "60" || result["avg_age"] != "20.0" {
		t.Errorf("nested aggregates = %v", result)
	}
	if result["min_age"] != int64(10) || result["max_age"] != int64(30) {
		t.Errorf("min/max = %v", result)
	}
	if result["count"] != int64(3) {
		t.Errorf("count = %v", result["count"])
	}

	sql := fake.queries[0]
	for _, want := range []string{
		`SUM("test_authors"."age") AS "sum_age"`,
		`AVG("test_authors"."age") AS "avg_age"`,
		`MIN("test_authors"."age") AS "min_age"`,
		`MAX("test_authors"."age") AS "max_age"`,
		`COUNT(*) AS "count"`,
		`WHERE ("test_authors"."active" = $1)`,
	} {
		if !strings.Contains(sql, want) {
			t.Errorf("sql missing %q:\n%s", want, sql)
		}
	}
	if strings.Contains(sql, "ORDER BY") || strings.Contains(sql, "LIMIT") {
		t.Errorf("aggregate sql should not order or limit:\n%s", sql)
	}
}

func TestAggregateErrors(t *testing.T) {
	fake := &fakeDB{}
	useFake(t, fake)
	ctx := context.Background()

	if _, err := Objects[testAuthor]().Aggregate(ctx, Sum("Missing")); err == nil {
		t.Error("Aggregate accepted an unknown field")
	}
	if _, _, err := lookupMetaOrFail(t).aggregateExpr(Agg{}, nil); err == nil {
		t.Error("empty aggregate was accepted")
	}
	if _, err := Objects[testAuthor]().Aggregate(ctx); !errors.Is(err, errs.ErrImproperlyConfigured) {
		t.Errorf("empty Aggregate error = %v", err)
	}
	if _, _, err := lookupMetaOrFail(t).aggregateExpr(Agg{Func: "SUM"}, nil); err == nil {
		t.Error("SUM without a field was accepted")
	}
}

func lookupMetaOrFail(t *testing.T) *ModelMeta {
	t.Helper()
	meta, ok := lookupMeta(reflect.TypeOf(testAuthor{}))
	if !ok {
		t.Fatal("testAuthor is not registered")
	}
	return meta
}

func TestBulkCreate(t *testing.T) {
	allocated := &fakeRows{
		columns: []string{"id"},
		data:    [][]any{{int64(10)}, {int64(11)}},
	}
	fake := &fakeDB{rows: allocated, emptyExists: true}
	useFake(t, fake)

	models := []testAuthor{{Name: "first"}, {Name: "second"}}
	if err := BulkCreate(context.Background(), models); err != nil {
		t.Fatalf("BulkCreate: %v", err)
	}
	if models[0].ID != 10 || models[1].ID != 11 {
		t.Fatalf("ids = %d, %d", models[0].ID, models[1].ID)
	}
	sql := fake.queries[len(fake.queries)-1]
	if !strings.Contains(sql, `VALUES ($1, $2, $3, $4, $5, $6), ($7, $8, $9, $10, $11, $12)`) {
		t.Errorf("sql = %q", sql)
	}
	if !strings.Contains(sql, `RETURNING "id"`) {
		t.Errorf("sql = %q", sql)
	}
	if len(fake.queried[len(fake.queried)-1]) != 12 {
		t.Errorf("args = %d", len(fake.queried[len(fake.queried)-1]))
	}
	if !models[0].Active {
		t.Error("defaults were not applied to bulk rows")
	}
}

func TestBulkCreateEmpty(t *testing.T) {
	fake := &fakeDB{}
	useFake(t, fake)
	if err := BulkCreate(context.Background(), []testAuthor{}); err != nil {
		t.Fatalf("BulkCreate(empty): %v", err)
	}
	if len(fake.queries) != 0 {
		t.Error("BulkCreate(empty) reached the database")
	}
}

// ---- transactions ----

type fakeTxDB struct {
	*fakeDB
	committed  bool
	rolledBack bool
}

func (f *fakeTxDB) Begin(context.Context) (db.Tx, error) {
	return &fakeTx{fakeDB: f.fakeDB, parent: f}, nil
}

type fakeTx struct {
	*fakeDB
	parent *fakeTxDB
}

func (t *fakeTx) Commit(context.Context) error {
	t.parent.committed = true
	return nil
}

func (t *fakeTx) Rollback(context.Context) error {
	t.parent.rolledBack = true
	return nil
}

func TestAtomicCommit(t *testing.T) {
	txdb := &fakeTxDB{fakeDB: &fakeDB{}}
	useFake(t, txdb)

	committedInside := false
	err := Atomic(context.Background(), func(ctx context.Context) error {
		if !InAtomic(ctx) {
			t.Error("InAtomic(ctx) = false inside Atomic")
		}
		committedInside = true
		_, err := RawExec(ctx, "UPDATE x")
		return err
	})
	if err != nil {
		t.Fatalf("Atomic: %v", err)
	}
	if !txdb.committed || txdb.rolledBack {
		t.Errorf("committed=%v rolledBack=%v", txdb.committed, txdb.rolledBack)
	}
	if !committedInside {
		t.Error("callback did not run")
	}
	if len(txdb.execs) != 1 || txdb.execs[0] != "UPDATE x" {
		t.Errorf("execs = %v", txdb.execs)
	}
}

func TestAtomicRollback(t *testing.T) {
	txdb := &fakeTxDB{fakeDB: &fakeDB{}}
	useFake(t, txdb)
	boom := errors.New("boom")

	err := Atomic(context.Background(), func(ctx context.Context) error {
		if _, execErr := RawExec(ctx, "UPDATE x"); execErr != nil {
			return execErr
		}
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("Atomic error = %v", err)
	}
	if !txdb.rolledBack || txdb.committed {
		t.Errorf("committed=%v rolledBack=%v", txdb.committed, txdb.rolledBack)
	}
}

func TestAtomicNestedSavepoint(t *testing.T) {
	txdb := &fakeTxDB{fakeDB: &fakeDB{}}
	useFake(t, txdb)
	inner := errors.New("inner")

	err := Atomic(context.Background(), func(ctx context.Context) error {
		if _, err := RawExec(ctx, "A"); err != nil {
			return err
		}
		if err := Atomic(ctx, func(ctx context.Context) error {
			return inner
		}); !errors.Is(err, inner) {
			t.Fatalf("inner error = %v", err)
		}
		_, err := RawExec(ctx, "B")
		return err
	})
	if err != nil {
		t.Fatalf("outer Atomic: %v", err)
	}
	if !txdb.committed {
		t.Error("outer transaction did not commit")
	}
	joined := strings.Join(txdb.execs, "|")
	for _, want := range []string{"A", "SAVEPOINT", "ROLLBACK TO SAVEPOINT", "B"} {
		if !strings.Contains(joined, want) {
			t.Errorf("execs missing %q: %s", want, joined)
		}
	}
}

func TestAtomicPanicRollsBack(t *testing.T) {
	txdb := &fakeTxDB{fakeDB: &fakeDB{}}
	useFake(t, txdb)

	defer func() {
		if recover() == nil {
			t.Fatal("panic did not propagate")
		}
		if !txdb.rolledBack {
			t.Error("panic did not roll back")
		}
	}()
	_ = Atomic(context.Background(), func(context.Context) error {
		panic("kaboom")
	})
}

func TestRaw(t *testing.T) {
	fake := &fakeDB{rows: &fakeRows{
		columns: []string{"name", "age", "unknown"},
		data:    [][]any{{"alice", int64(30), "ignored"}},
	}}
	useFake(t, fake)

	authors, err := Raw[testAuthor](context.Background(), "SELECT name, age, 'x' FROM test_authors")
	if err != nil {
		t.Fatalf("Raw: %v", err)
	}
	if len(authors) != 1 || authors[0].Name != "alice" || authors[0].Age == nil || *authors[0].Age != 30 {
		t.Fatalf("authors = %+v", authors)
	}
	if authors[0].ID != 0 {
		t.Errorf("missing columns should stay zero, ID = %d", authors[0].ID)
	}
}

func TestRawExec(t *testing.T) {
	fake := &fakeDB{result: db.Result{RowsAffected: 1}}
	useFake(t, fake)
	result, err := RawExec(context.Background(), "DELETE FROM test_authors")
	if err != nil || result.RowsAffected != 1 {
		t.Fatalf("RawExec = %+v, %v", result, err)
	}
}
