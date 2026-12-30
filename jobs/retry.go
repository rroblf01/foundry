package jobs

import (
	"context"
	"time"

	"github.com/rroblf01/foundry/v3/orm"
)

const transientAttempts = 8

// retryTransient runs fn again while it fails with a deadlock or lock timeout.
// Concurrent workers cause them on MySQL and MariaDB, where claiming a job and
// recording a result lock overlapping parts of the index. The database has
// rolled the failed statement back, so running it again is safe.
func retryTransient(ctx context.Context, fn func() error) error {
	delay := 2 * time.Millisecond
	for attempt := 1; ; attempt++ {
		err := fn()
		if err == nil || attempt == transientAttempts || !orm.IsRetryable(err) {
			return err
		}
		select {
		case <-ctx.Done():
			return err
		case <-time.After(delay):
		}
		delay *= 2
	}
}
