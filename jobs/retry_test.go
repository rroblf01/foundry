package jobs

import (
	"context"
	"errors"
	"testing"
)

func TestRetryTransient(t *testing.T) {
	ctx := context.Background()
	calls := 0
	err := retryTransient(ctx, func() error {
		if calls++; calls < 3 {
			return errors.New("deadlock detected")
		}
		return nil
	})
	if err != nil || calls != 3 {
		t.Fatalf("err = %v after %d calls", err, calls)
	}
	calls = 0
	broken := errors.New("syntax error")
	if err := retryTransient(ctx, func() error { calls++; return broken }); err != broken || calls != 1 {
		t.Fatalf("err = %v after %d calls", err, calls)
	}
	calls = 0
	if err := retryTransient(ctx, func() error { calls++; return errors.New("database is locked") }); err == nil || calls != transientAttempts {
		t.Fatalf("err = %v after %d calls", err, calls)
	}
}
