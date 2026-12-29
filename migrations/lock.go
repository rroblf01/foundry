package migrations

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/rroblf01/foundry/v3/db"
)

// ErrLocked reports that another migration process holds the lock.
var ErrLocked = errors.New("migrations: another migration is in progress")

// MigrationLock guards a migration run across processes using a database row.
// Locks older than TTL are treated as stale and replaced.
type MigrationLock struct {
	DB   db.DB
	TTL  time.Duration
	Wait time.Duration
}

func newOwner() string {
	raw := make([]byte, 12)
	if _, err := rand.Read(raw); err != nil {
		return fmt.Sprintf("owner-%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(raw)
}

func (l *MigrationLock) ensure(ctx context.Context) error {
	idType := "INTEGER PRIMARY KEY"
	if strings.EqualFold(l.DB.Dialect().Name(), "postgres") {
		idType = "BIGINT PRIMARY KEY"
	} else if strings.EqualFold(l.DB.Dialect().Name(), "mysql") {
		idType = "BIGINT PRIMARY KEY"
	}
	_, err := l.DB.Exec(ctx, fmt.Sprintf(`CREATE TABLE IF NOT EXISTS foundry_migration_lock (
		id %s,
		owner TEXT NOT NULL,
		acquired_at TEXT NOT NULL
	)`, idType))
	return err
}

// Acquire takes the migration lock and returns a release function.
func (l *MigrationLock) Acquire(ctx context.Context) (func(), error) {
	if l == nil || l.DB == nil {
		return nil, errors.New("migrations: MigrationLock needs a DB")
	}
	if err := l.ensure(ctx); err != nil {
		return nil, err
	}
	ttl := l.TTL
	if ttl <= 0 {
		ttl = time.Hour
	}
	owner := newOwner()
	dialect := l.DB.Dialect()
	table := dialect.QuoteIdent("foundry_migration_lock")
	deleteStale := func() error {
		cutoff := time.Now().UTC().Add(-ttl).Format(time.RFC3339Nano)
		_, err := l.DB.Exec(ctx, fmt.Sprintf(`DELETE FROM %s WHERE id = 1 AND acquired_at < %s`,
			table, dialect.Placeholder(1)), cutoff)
		return err
	}
	if err := deleteStale(); err != nil {
		return nil, err
	}
	insert := fmt.Sprintf(`INSERT INTO %s (id, owner, acquired_at) VALUES (1, %s, %s)`,
		table, dialect.Placeholder(1), dialect.Placeholder(2))
	deadline := time.Now().Add(l.Wait)
	for {
		if _, err := l.DB.Exec(ctx, insert, owner, time.Now().UTC().Format(time.RFC3339Nano)); err == nil {
			break
		}
		if l.Wait <= 0 || !time.Now().Before(deadline) {
			return nil, ErrLocked
		}
		// Another process may have released the lock between attempts; retry
		// after deleting a stale row as well as waiting for a live owner.
		sleep := 25 * time.Millisecond
		if remaining := time.Until(deadline); remaining < sleep {
			sleep = remaining
		}
		if sleep > 0 {
			timer := time.NewTimer(sleep)
			select {
			case <-ctx.Done():
				timer.Stop()
				return nil, ctx.Err()
			case <-timer.C:
			}
		}
		if err := deleteStale(); err != nil {
			return nil, err
		}
	}
	release := func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, _ = l.DB.Exec(cleanupCtx, fmt.Sprintf(`DELETE FROM %s WHERE id = 1 AND owner = %s`,
			table, dialect.Placeholder(1)), owner)
	}
	return release, nil
}
