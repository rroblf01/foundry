package orm

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"testing"
)

func TestIntegrationORMAggregatesBulkRaw(t *testing.T) {
	pool := integrationPool(t)
	resetUsers(t, pool)
	ctx := context.Background()

	ages := []int{10, 20, 30}
	users := []itUser{
		{Name: "Alice", Email: "alice@example.com", Age: &ages[0]},
		{Name: "Bob", Email: "bob@example.com", Age: &ages[1]},
		{Name: "Carol", Email: "carol@example.com", Age: &ages[2]},
	}
	if err := BulkCreate(ctx, users); err != nil {
		t.Fatalf("BulkCreate: %v", err)
	}
	seen := map[int64]bool{}
	for i, user := range users {
		if user.ID == 0 {
			t.Fatalf("user %d has no id", i)
		}
		if seen[user.ID] {
			t.Fatalf("duplicate id %d", user.ID)
		}
		seen[user.ID] = true
	}

	total, err := Objects[itUser]().Count(ctx)
	if err != nil || total != 3 {
		t.Fatalf("count = %d, %v", total, err)
	}

	result, err := Objects[itUser]().Aggregate(ctx,
		Sum("Age").As("total_age"),
		Avg("Age"),
		Min("Age"),
		Max("Age"),
		CountAgg(""),
	)
	if err != nil {
		t.Fatalf("Aggregate: %v", err)
	}
	if got := numeric(t, result["total_age"]); got != 60 {
		t.Errorf("sum = %v (%T)", result["total_age"], result["total_age"])
	}
	if got := numeric(t, result["avg_age"]); got != 20 {
		t.Errorf("avg = %v (%T)", result["avg_age"], result["avg_age"])
	}
	if got, ok := result["min_age"].(int64); !ok || got != 10 {
		t.Errorf("min = %v (%T)", result["min_age"], result["min_age"])
	}
	if got, ok := result["max_age"].(int64); !ok || got != 30 {
		t.Errorf("max = %v (%T)", result["max_age"], result["max_age"])
	}
	if got, ok := result["count"].(int64); !ok || got != 3 {
		t.Errorf("count = %v (%T)", result["count"], result["count"])
	}

	raw, err := Raw[itUser](ctx, `SELECT id, name, age FROM it_users ORDER BY age`)
	if err != nil {
		t.Fatalf("Raw: %v", err)
	}
	if len(raw) != 3 || raw[0].Name != "Alice" || raw[2].Name != "Carol" {
		t.Fatalf("raw = %+v", raw)
	}
	if raw[1].Age == nil || *raw[1].Age != 20 {
		t.Errorf("raw age = %v", raw[1].Age)
	}

	if _, err := RawExec(ctx, `UPDATE it_users SET bio = $1 WHERE name = $2`, "raw update", "Bob"); err != nil {
		t.Fatalf("RawExec: %v", err)
	}
	bob, err := Objects[itUser]().Get(ctx, "Name", "Bob")
	if err != nil || bob.Bio != "raw update" {
		t.Fatalf("bob = %+v, %v", bob, err)
	}
}

func numeric(t *testing.T, value any) float64 {
	t.Helper()
	switch typed := value.(type) {
	case string:
		v, err := strconv.ParseFloat(typed, 64)
		if err != nil {
			t.Fatalf("aggregate %q is not numeric: %v", typed, err)
		}
		return v
	case int64:
		return float64(typed)
	case float64:
		return typed
	default:
		t.Fatalf("aggregate has unexpected type %T: %v", value, value)
		return 0
	}
}

func TestIntegrationORMAtomic(t *testing.T) {
	pool := integrationPool(t)
	resetUsers(t, pool)
	ctx := context.Background()

	if err := Atomic(ctx, func(ctx context.Context) error {
		if !InAtomic(ctx) {
			t.Error("InAtomic(ctx) = false")
		}
		return Create(ctx, &itUser{Name: "Committed", Email: "committed@example.com"})
	}); err != nil {
		t.Fatalf("commit transaction: %v", err)
	}
	if total, err := Objects[itUser]().Count(ctx); err != nil || total != 1 {
		t.Fatalf("count after commit = %d, %v", total, err)
	}

	boom := errors.New("boom")
	err := Atomic(ctx, func(ctx context.Context) error {
		if err := Create(ctx, &itUser{Name: "Rolled", Email: "rolled@example.com"}); err != nil {
			return err
		}
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("rollback error = %v", err)
	}
	if total, err := Objects[itUser]().Count(ctx); err != nil || total != 1 {
		t.Fatalf("count after rollback = %d, %v", total, err)
	}

	// Nested Atomic uses a savepoint: the duplicate insert aborts only the
	// inner block, and the outer transaction can keep going.
	err = Atomic(ctx, func(ctx context.Context) error {
		if err := Create(ctx, &itUser{Name: "OuterOne", Email: "outer1@example.com"}); err != nil {
			return err
		}
		innerErr := Atomic(ctx, func(ctx context.Context) error {
			return Create(ctx, &itUser{Name: "OuterOne", Email: "duplicate@example.com"})
		})
		if innerErr == nil {
			t.Fatal("nested transaction accepted a duplicate name")
		}
		if err := Create(ctx, &itUser{Name: "OuterTwo", Email: "outer2@example.com"}); err != nil {
			return fmt.Errorf("outer insert after savepoint rollback: %w", err)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("nested transaction: %v", err)
	}
	if total, err := Objects[itUser]().Count(ctx); err != nil || total != 3 {
		t.Fatalf("count after nested = %d, %v", total, err)
	}

	// Panics roll back and propagate.
	func() {
		defer func() {
			if recover() == nil {
				t.Fatal("panic did not propagate")
			}
		}()
		_ = Atomic(ctx, func(ctx context.Context) error {
			if err := Create(ctx, &itUser{Name: "Panic", Email: "panic@example.com"}); err != nil {
				t.Error(err)
			}
			panic("kaboom")
		})
	}()
	if total, err := Objects[itUser]().Count(ctx); err != nil || total != 3 {
		t.Fatalf("count after panic = %d, %v", total, err)
	}
}
