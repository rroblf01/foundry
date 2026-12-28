package orm

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v3/db"
	"github.com/rroblf01/foundry/v3/db/postgres"
	"github.com/rroblf01/foundry/v3/errs"
	"github.com/rroblf01/foundry/v3/internal/testenv"
)

type itUser struct {
	Model
	Name    string         `foundry:"CharField,max_length=100,unique"`
	Email   string         `foundry:"EmailField,unique"`
	Age     *int           `foundry:"IntegerField,null"`
	Active  bool           `foundry:"BooleanField,default=true"`
	Score   *float64       `foundry:"FloatField,null"`
	Bio     string         `foundry:"TextField,blank"`
	Profile map[string]any `foundry:"JSONField,null"`
	Created time.Time      `foundry:"DateTimeField,auto_now_add"`
	Updated time.Time      `foundry:"DateTimeField,auto_now"`
}

func (itUser) Meta() Meta {
	return Meta{TableName: "it_users", Ordering: []string{"id"}}
}

var _ = itUser{}

func init() {
	Register[itUser]()
}

func integrationPool(t *testing.T) *postgres.Pool {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		testenv.Skip(t, "TEST_DATABASE_URL", "set TEST_DATABASE_URL to run ORM integration tests")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	pool, err := postgres.OpenDSN(ctx, dsn)
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	previous := dbOverride
	dbOverride = pool
	t.Cleanup(func() {
		dbOverride = previous
		pool.Close()
	})
	return pool
}

func resetUsers(t *testing.T, pool *postgres.Pool) {
	t.Helper()
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `DROP TABLE IF EXISTS it_users`); err != nil {
		t.Fatal(err)
	}
	_, err := pool.Exec(ctx, `CREATE TABLE it_users (
		id BIGSERIAL PRIMARY KEY,
		name VARCHAR(100) NOT NULL UNIQUE,
		email VARCHAR(254) NOT NULL UNIQUE,
		age INTEGER,
		active BOOLEAN NOT NULL DEFAULT true,
		score DOUBLE PRECISION,
		bio TEXT NOT NULL DEFAULT '',
		profile JSONB,
		created TIMESTAMPTZ NOT NULL,
		updated TIMESTAMPTZ NOT NULL
	)`)
	if err != nil {
		t.Fatalf("create table: %v", err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DROP TABLE IF EXISTS it_users`)
	})
}

func ptr[T any](v T) *T { return &v }

func TestIntegrationORMCRUD(t *testing.T) {
	pool := integrationPool(t)
	resetUsers(t, pool)
	ctx := context.Background()

	alice := itUser{
		Name:    "Alice",
		Email:   "alice@example.com",
		Age:     ptr(30),
		Score:   ptr(9.5),
		Bio:     "first user",
		Profile: map[string]any{"plan": "pro", "seats": 3},
	}
	if err := Objects[itUser]().Create(ctx, &alice); err != nil {
		t.Fatalf("create alice: %v", err)
	}
	if alice.ID == 0 || alice.Created.IsZero() || alice.Updated.IsZero() {
		t.Fatalf("alice = %+v", alice)
	}
	if !alice.Active {
		t.Error("default Active=true was not applied on insert")
	}

	bob := itUser{Name: "Bob", Email: "bob@example.com"}
	if err := Create(ctx, &bob); err != nil {
		t.Fatalf("create bob: %v", err)
	}
	if bob.Age != nil || bob.Score != nil || bob.Profile != nil {
		t.Errorf("bob null fields = %+v", bob)
	}

	// Get by a unique column.
	found, err := Objects[itUser]().Get(ctx, "Email", "alice@example.com")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if found.Name != "Alice" || found.Age == nil || *found.Age != 30 {
		t.Fatalf("found = %+v", found)
	}
	if found.Score == nil || *found.Score != 9.5 {
		t.Errorf("score = %v", found.Score)
	}
	if found.Profile["plan"] != "pro" {
		t.Errorf("profile = %v", found.Profile)
	}

	// Count and Exists.
	if total, err := Objects[itUser]().Count(ctx); err != nil || total != 2 {
		t.Fatalf("count = %d, %v", total, err)
	}
	if exists, err := Objects[itUser]().Filter("Name", "Nobody").Exists(ctx); err != nil || exists {
		t.Fatalf("exists = %v, %v", exists, err)
	}

	// Lookups.
	ages, err := Objects[itUser]().Filter("Age__gte", 18).All(ctx)
	if err != nil || len(ages) != 1 || ages[0].Name != "Alice" {
		t.Fatalf("age gte = %v, %v", ages, err)
	}
	nullAges, err := Objects[itUser]().Filter("Age__isnull", true).All(ctx)
	if err != nil || len(nullAges) != 1 || nullAges[0].Name != "Bob" {
		t.Fatalf("age isnull = %v, %v", nullAges, err)
	}
	iexact, err := Objects[itUser]().Filter("Name__iexact", "ALICE").All(ctx)
	if err != nil || len(iexact) != 1 {
		t.Fatalf("iexact = %v, %v", iexact, err)
	}
	contains, err := Objects[itUser]().Filter("Bio__icontains", "FIRST").All(ctx)
	if err != nil || len(contains) != 1 {
		t.Fatalf("icontains = %v, %v", contains, err)
	}
	in, err := Objects[itUser]().Filter("Name__in", []string{"Alice", "Nobody"}).All(ctx)
	if err != nil || len(in) != 1 {
		t.Fatalf("in = %v, %v", in, err)
	}
	ranged, err := Objects[itUser]().Filter("Age__range", [2]int{20, 40}).All(ctx)
	if err != nil || len(ranged) != 1 {
		t.Fatalf("range = %v, %v", ranged, err)
	}
	now := time.Now()
	byYear, err := Objects[itUser]().Filter("Created__year", now.Year()).Count(ctx)
	if err != nil || byYear != 2 {
		t.Fatalf("year = %d, %v", byYear, err)
	}
	byDate, err := Objects[itUser]().Filter("Created__date", now).Count(ctx)
	if err != nil || byDate != 2 {
		t.Fatalf("date = %d, %v", byDate, err)
	}
	jsonNull, err := Objects[itUser]().Filter("Profile__isnull", true).All(ctx)
	if err != nil || len(jsonNull) != 1 || jsonNull[0].Name != "Bob" {
		t.Fatalf("profile isnull = %v, %v", jsonNull, err)
	}

	// Ordering, limit and offset.
	ordered, err := Objects[itUser]().OrderBy("-id").Limit(1).All(ctx)
	if err != nil || len(ordered) != 1 || ordered[0].Name != "Bob" {
		t.Fatalf("ordered = %v, %v", ordered, err)
	}
	offset, err := Objects[itUser]().OrderBy("id").Offset(1).All(ctx)
	if err != nil || len(offset) != 1 || offset[0].Name != "Bob" {
		t.Fatalf("offset = %v, %v", offset, err)
	}

	// Q objects.
	q, err := Objects[itUser]().FilterQ(Q("Name", "Alice").Or(Q("Name", "Bob"))).Count(ctx)
	if err != nil || q != 2 {
		t.Fatalf("Q = %d, %v", q, err)
	}
	notQ, err := Objects[itUser]().FilterQ(Q("Name", "Alice").Not()).All(ctx)
	if err != nil || len(notQ) != 1 || notQ[0].Name != "Bob" {
		t.Fatalf("Q not = %v, %v", notQ, err)
	}

	// Values and ValuesList.
	values, err := Objects[itUser]().OrderBy("id").Values(ctx, "Name", "Active")
	if err != nil || len(values) != 2 || values[0]["name"] != "Alice" {
		t.Fatalf("values = %v, %v", values, err)
	}
	list, err := Objects[itUser]().OrderBy("id").ValuesList(ctx, "Name")
	if err != nil || len(list) != 2 || list[1][0] != "Bob" {
		t.Fatalf("values list = %v, %v", list, err)
	}

	// Save on a hydrated instance.
	found.Bio = "changed in memory"
	if err := found.Save(ctx); err != nil {
		t.Fatalf("save: %v", err)
	}
	reloaded, err := Objects[itUser]().Get(ctx, "id", found.ID)
	if err != nil || reloaded.Bio != "changed in memory" {
		t.Fatalf("reloaded = %+v, %v", reloaded, err)
	}

	// Mass update with an F expression.
	reloaded.Age = ptr(10)
	if err := reloaded.Save(ctx); err != nil {
		t.Fatal(err)
	}
	if affected, err := Objects[itUser]().Filter("id", reloaded.ID).
		Update(ctx, "Age", F("Age").Add(5)); err != nil || affected != 1 {
		t.Fatalf("update = %d, %v", affected, err)
	}
	if err := reloaded.RefreshFromDB(ctx); err != nil {
		t.Fatalf("refresh: %v", err)
	}
	if reloaded.Age == nil || *reloaded.Age != 15 {
		t.Fatalf("age after update = %v", reloaded.Age)
	}

	// Only loads a subset of columns, keeping the primary key.
	partial, err := Objects[itUser]().Only("Name").Get(ctx, "id", reloaded.ID)
	if err != nil {
		t.Fatalf("only: %v", err)
	}
	if partial.Name != "Alice" || partial.ID != reloaded.ID {
		t.Fatalf("partial = %+v", partial)
	}

	// Delete through the model method clears the primary key.
	if err := bob.Delete(ctx); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if bob.ID != 0 {
		t.Errorf("deleted object kept ID %d", bob.ID)
	}
	if total, err := Objects[itUser]().Count(ctx); err != nil || total != 1 {
		t.Fatalf("count after delete = %d, %v", total, err)
	}
}

func TestIntegrationORMErrors(t *testing.T) {
	pool := integrationPool(t)
	resetUsers(t, pool)
	ctx := context.Background()

	user := itUser{Name: "Dup", Email: "dup@example.com"}
	if err := Create(ctx, &user); err != nil {
		t.Fatal(err)
	}

	if _, err := Objects[itUser]().Get(ctx, "id", 999999); !errors.Is(err, errs.ErrDoesNotExist) {
		t.Fatalf("missing get error = %v, want ErrDoesNotExist", err)
	}
	if err := Create(ctx, &itUser{Name: "Dup", Email: "other@example.com"}); !errors.Is(err, errs.ErrIntegrity) {
		t.Fatalf("duplicate error = %v, want ErrIntegrity", err)
	}
	if err := Create(ctx, &itUser{Name: strings.Repeat("x", 101), Email: "long@example.com"}); err == nil {
		t.Fatal("long name was accepted")
	} else {
		var validation *errs.ValidationError
		if !errors.As(err, &validation) {
			t.Fatalf("error = %v, want ValidationError", err)
		}
	}

	second := itUser{Name: "Second", Email: "second@example.com"}
	if err := Create(ctx, &second); err != nil {
		t.Fatal(err)
	}
	if _, err := Objects[itUser]().Get(ctx, "Active", true); !errors.Is(err, errs.ErrMultipleObjects) {
		t.Fatalf("multiple get error = %v, want ErrMultipleObjects", err)
	}

	missing := itUser{Name: "Gone", Email: "gone@example.com"}
	missing.ID = 424242
	if err := Save(ctx, &missing); !errors.Is(err, errs.ErrDoesNotExist) {
		t.Fatalf("save missing error = %v, want ErrDoesNotExist", err)
	}
	if affected, err := Objects[itUser]().Filter("Name", "Second").Delete(ctx); err != nil || affected != 1 {
		t.Fatalf("mass delete = %d, %v", affected, err)
	}
}

func TestIntegrationORMTransactionParticipation(t *testing.T) {
	pool := integrationPool(t)
	resetUsers(t, pool)
	ctx := context.Background()

	// The ORM uses the injected pool directly; this test documents that a
	// transaction created outside the ORM is not automatically joined. It
	// guards the pool wiring, not nested transaction semantics.
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO it_users (name, email, created, updated) VALUES ($1, $2, now(), now())`, "Tx", "tx@example.com"); err != nil {
		t.Fatal(err)
	}
	if err := tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	total, err := Objects[itUser]().Count(ctx)
	if err != nil || total != 0 {
		t.Fatalf("count = %d, %v", total, err)
	}
}

var _ db.DB = (*postgres.Pool)(nil)

func TestIntegrationSelectForUpdatePostgres(t *testing.T) {
	pool := integrationPool(t)
	resetUsers(t, pool)
	ctx := context.Background()
	user, err := CreateUser(ctx, "locked", "locked@example.com")
	if err != nil {
		t.Fatal(err)
	}
	tx1, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx1.Rollback(context.Background())
	ctx1 := WithTx(ctx, tx1)
	locked, err := Objects[itUser]().SelectForUpdate().Get(ctx1, "ID", user.ID)
	if err != nil || locked.Name != "locked" {
		t.Fatalf("lock = %+v, %v", locked, err)
	}

	tx2, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx2.Rollback(context.Background())
	ctx2 := WithTx(ctx, tx2)
	lockCtx, cancel := context.WithTimeout(ctx2, 2*time.Second)
	defer cancel()
	if _, err := Objects[itUser]().SelectForUpdateNowait().Get(lockCtx, "ID", user.ID); err == nil {
		t.Fatal("NOWAIT acquired a row locked by another transaction")
	}

	tx3, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx3.Rollback(context.Background())
	skipCtx := WithTx(ctx, tx3)
	items, err := Objects[itUser]().SelectForUpdateSkipLocked().All(skipCtx)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 0 {
		t.Fatalf("SKIP LOCKED returned locked rows: %+v", items)
	}
}

func CreateUser(ctx context.Context, name, email string) (*itUser, error) {
	user := &itUser{Name: name, Email: email, Bio: "locked"}
	if err := Create(ctx, user); err != nil {
		return nil, err
	}
	return user, nil
}

func TestIntegrationPaginatePostgres(t *testing.T) {
	pool := integrationPool(t)
	resetUsers(t, pool)
	ctx := context.Background()
	for i := 0; i < 15; i++ {
		user := &itUser{
			Name:   fmt.Sprintf("user-%02d", i),
			Email:  fmt.Sprintf("user-%02d@example.com", i),
			Active: i%2 == 0,
		}
		if err := Create(ctx, user); err != nil {
			t.Fatal(err)
		}
	}
	qs := Objects[itUser]().OrderBy("Name")
	items, total, err := qs.Paginate(ctx, 2, 6)
	if err != nil || len(items) != 6 || total != 15 || items[0].Name != "user-06" || items[5].Name != "user-11" {
		t.Fatalf("page 2 len=%d total=%d first=%q err=%v", len(items), total, firstUserName(items), err)
	}
	items, total, err = qs.Paginate(ctx, 3, 6)
	if err != nil || len(items) != 3 || total != 15 || items[0].Name != "user-12" {
		t.Fatalf("page 3 len=%d total=%d err=%v", len(items), total, err)
	}
	items, total, err = qs.Paginate(ctx, 4, 6)
	if err != nil || len(items) != 0 || total != 15 {
		t.Fatalf("past end len=%d total=%d err=%v", len(items), total, err)
	}
	items, total, err = qs.Filter("Name__startswith", "user-0").Paginate(ctx, 1, 4)
	if err != nil || len(items) != 4 || total != 10 {
		t.Fatalf("filtered len=%d total=%d err=%v", len(items), total, err)
	}
	// Distinct uses the two-query fallback.
	items, total, err = qs.Distinct().Paginate(ctx, 1, 5)
	if err != nil || len(items) != 5 || total != 15 {
		t.Fatalf("distinct len=%d total=%d err=%v", len(items), total, err)
	}
}

func firstUserName(items []itUser) string {
	if len(items) == 0 {
		return ""
	}
	return items[0].Name
}

func TestIntegrationBatchPostgres(t *testing.T) {
	pool := integrationPool(t)
	resetUsers(t, pool)
	ctx := context.Background()
	for i := 0; i < 6; i++ {
		if err := Create(ctx, &itUser{Name: fmt.Sprintf("batch-%02d", i), Email: fmt.Sprintf("batch-%02d@example.com", i)}); err != nil {
			t.Fatal(err)
		}
	}
	all := NewBatchQuery(Objects[itUser]().OrderBy("Name"))
	recent := NewBatchQuery(Objects[itUser]().OrderBy("-Name").Limit(2))
	if err := Batch(ctx, all, recent); err != nil {
		t.Fatal(err)
	}
	if len(all.Items) != 6 || len(recent.Items) != 2 || recent.Items[0].Name != "batch-05" {
		t.Fatalf("batch all=%d recent=%+v", len(all.Items), recent.Items)
	}
	ids, err := Pluck[int64](ctx, Objects[itUser]().OrderBy("Name"), "ID")
	if err != nil || len(ids) != 6 || ids[0] == 0 {
		t.Fatalf("Pluck = %v, %v", ids, err)
	}
	if err := Batch(ctx, NewBatchQuery(Objects[itUser]().Filter("MissingField", 1))); err == nil {
		t.Fatal("invalid batch query succeeded")
	}
	if err := pool.Ping(ctx); err != nil {
		t.Fatalf("pool unusable after batch error: %v", err)
	}
}
