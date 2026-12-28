package orm

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v3/db"
)

func TestIsRetryable(t *testing.T) {
	for _, err := range []error{
		&db.Error{Code: "40001"},
		&db.Error{Code: "40P01"},
		&db.Error{Code: "1213"},
		errors.New("ERROR: deadlock detected"),
		errors.New("database is locked"),
	} {
		if !IsRetryable(err) {
			t.Errorf("IsRetryable(%v) = false", err)
		}
	}
	for _, err := range []error{
		nil,
		errors.New("boom"),
		&db.Error{Code: "23505"},
		errors.New("syntax error"),
	} {
		if IsRetryable(err) {
			t.Errorf("IsRetryable(%v) = true", err)
		}
	}
}

func TestAtomicRetryRetriesSerializationFailures(t *testing.T) {
	txdb := &fakeTxDB{fakeDB: &fakeDB{}}
	useFake(t, txdb)
	attempts := 0
	err := AtomicRetryPolicy(context.Background(), RetryPolicy{
		MaxAttempts: 4,
		BaseDelay:   time.Millisecond,
		MaxDelay:    4 * time.Millisecond,
	}, func(ctx context.Context) error {
		attempts++
		if !InAtomic(ctx) {
			t.Fatal("callback ran outside transaction")
		}
		if attempts < 3 {
			return &db.Error{Code: "40001", Message: "could not serialize access"}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if attempts != 3 {
		t.Fatalf("attempts = %d, want 3", attempts)
	}
	if !txdb.committed {
		t.Fatal("final transaction was not committed")
	}
}

func TestAtomicRetryStopsOnPermanentError(t *testing.T) {
	txdb := &fakeTxDB{fakeDB: &fakeDB{}}
	useFake(t, txdb)
	permanent := &db.Error{Code: "23505", Message: "duplicate"}
	attempts := 0
	err := AtomicRetry(context.Background(), func(ctx context.Context) error {
		attempts++
		return permanent
	})
	if !errors.Is(err, permanent) {
		t.Fatalf("error = %v", err)
	}
	if attempts != 1 {
		t.Fatalf("attempts = %d, want 1", attempts)
	}
}

func TestAtomicRetryHonorsContextCancellation(t *testing.T) {
	txdb := &fakeTxDB{fakeDB: &fakeDB{}}
	useFake(t, txdb)
	ctx, cancel := context.WithCancel(context.Background())
	attempts := 0
	err := AtomicRetryPolicy(ctx, RetryPolicy{MaxAttempts: 10, BaseDelay: time.Second}, func(ctx context.Context) error {
		attempts++
		cancel()
		return &db.Error{Code: "40P01"}
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context.Canceled", err)
	}
	if attempts != 1 {
		t.Fatalf("attempts = %d, want 1", attempts)
	}
	if err := AtomicRetry(context.Background(), nil); err == nil {
		t.Fatal("nil callback accepted")
	}
}
