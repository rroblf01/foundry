package orm

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/rroblf01/foundry/v3/db"
	"github.com/rroblf01/foundry/v3/errs"
)

// RetryPolicy controls AtomicRetry backoff.
type RetryPolicy struct {
	// MaxAttempts includes the first attempt. Zero or negative selects 5.
	MaxAttempts int
	// BaseDelay is the first backoff delay. Zero selects 10ms.
	BaseDelay time.Duration
	// MaxDelay caps the exponential backoff. Zero selects one second.
	MaxDelay time.Duration
}

func (p RetryPolicy) withDefaults() RetryPolicy {
	if p.MaxAttempts <= 0 {
		p.MaxAttempts = 5
	}
	if p.BaseDelay <= 0 {
		p.BaseDelay = 10 * time.Millisecond
	}
	if p.MaxDelay <= 0 {
		p.MaxDelay = time.Second
	}
	if p.MaxDelay < p.BaseDelay {
		p.MaxDelay = p.BaseDelay
	}
	return p
}

// AtomicRetry runs Atomic and retries the whole transaction when it fails
// with a transient concurrency error such as serialization failure or a
// deadlock. The callback must be safe to run more than once and must not keep
// mutations from an aborted attempt.
func AtomicRetry(ctx context.Context, fn func(ctx context.Context) error) error {
	return AtomicRetryPolicy(ctx, RetryPolicy{}, fn)
}

// AtomicRetryPolicy is AtomicRetry with an explicit retry policy.
func AtomicRetryPolicy(ctx context.Context, policy RetryPolicy, fn func(ctx context.Context) error) error {
	if fn == nil {
		return errs.ImproperlyConfigured("foundry: AtomicRetry needs a callback")
	}
	if InAtomic(ctx) {
		// Retrying a nested savepoint cannot roll back the outer transaction;
		// preserve the caller's transaction by running once.
		return Atomic(ctx, fn)
	}
	policy = policy.withDefaults()
	delay := policy.BaseDelay
	var lastErr error
	for attempt := 1; attempt <= policy.MaxAttempts; attempt++ {
		err := Atomic(ctx, fn)
		if err == nil {
			return nil
		}
		lastErr = err
		if !IsRetryable(err) || attempt == policy.MaxAttempts {
			return err
		}
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
		if delay < policy.MaxDelay {
			delay *= 2
			if delay > policy.MaxDelay {
				delay = policy.MaxDelay
			}
		}
	}
	return lastErr
}

// IsRetryable reports whether err is a transient PostgreSQL/MySQL concurrency
// error that is safe to retry with a fresh transaction.
func IsRetryable(err error) bool {
	if err == nil {
		return false
	}
	var dbErr *db.Error
	if errors.As(err, &dbErr) {
		switch dbErr.Code {
		case "40001", "40P01", "55P03", // PostgreSQL serialization, deadlock, lock_not_available
			"1213", "1205": // MySQL/MariaDB deadlock and lock wait timeout
			return true
		}
	}
	message := strings.ToLower(err.Error())
	return strings.Contains(message, "database is locked") ||
		strings.Contains(message, "deadlock detected") ||
		strings.Contains(message, "could not serialize access")
}
