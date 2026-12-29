package orm

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/rroblf01/foundry/v3/signals"
)

func TestOnCommit(t *testing.T) {
	setDB(t)
	ctx := context.Background()
	var ran []string
	record := func(ctx context.Context, name string) { OnCommit(ctx, func() { ran = append(ran, name) }) }

	record(ctx, "immediate")
	failure := errors.New("boom")
	err := Atomic(ctx, func(ctx context.Context) error {
		record(ctx, "outer")
		_ = Atomic(ctx, func(ctx context.Context) error {
			record(ctx, "rolled back savepoint")
			return failure
		})
		if err := Atomic(ctx, func(ctx context.Context) error {
			record(ctx, "inner")
			return nil
		}); err != nil {
			return err
		}
		if len(ran) != 1 {
			t.Errorf("callbacks ran before commit: %v", ran)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	_ = Atomic(ctx, func(ctx context.Context) error {
		record(ctx, "rolled back")
		return failure
	})
	if want := []string{"immediate", "outer", "inner"}; !slices.Equal(ran, want) {
		t.Fatalf("ran = %v, want %v", ran, want)
	}
}

func TestQuerySetDeleteSendsSignals(t *testing.T) {
	setDB(t)
	ctx := context.Background()
	var pre, post []string
	defer signals.PreDelete.Connect(func(sender any, _ map[string]any) error {
		pre = append(pre, sender.(*setItem).Name)
		return nil
	})()
	defer signals.PostDelete.Connect(func(sender any, _ map[string]any) error {
		post = append(post, sender.(*setItem).Name)
		return nil
	})()
	deleted, err := Objects[setItem]().Filter("Name", "alpha").Delete(ctx)
	if err != nil || deleted != 2 || len(pre) != 2 || len(post) != 2 {
		t.Fatalf("deleted %d, pre %v, post %v, %v", deleted, pre, post, err)
	}
	if count, _ := Objects[setItem]().Count(ctx); count != 3 {
		t.Fatalf("count = %d", count)
	}

	veto := errors.New("veto")
	defer signals.PreDelete.Connect(func(any, map[string]any) error { return veto })()
	if _, err := Objects[setItem]().Delete(ctx); !errors.Is(err, veto) {
		t.Fatalf("veto = %v", err)
	}
	if count, _ := Objects[setItem]().Count(ctx); count != 3 {
		t.Fatalf("vetoed delete removed rows: %d", count)
	}
}
