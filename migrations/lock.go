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
	DB  db.DB
	TTL time.Duration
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
	now := time.Now().UTC()
	cutoff := now.Add(-ttl).Format(time.RFC3339Nano)
	dialect := l.DB.Dialect()
	table := dialect.QuoteIdent("foundry_migration_lock")
	if _, err := l.DB.Exec(ctx, fmt.Sprintf(`DELETE FROM %s WHERE id = 1 AND acquired_at < %s`,
		table, dialect.Placeholder(1)), cutoff); err != nil {
		return nil, err
	}
	insert := fmt.Sprintf(`INSERT INTO %s (id, owner, acquired_at) VALUES (1, %s, %s)`,
		table, dialect.Placeholder(1), dialect.Placeholder(2))
	if _, err := l.DB.Exec(ctx, insert, owner, now.Format(time.RFC3339Nano)); err != nil {
		// Another process may have released the lock between the delete and
		// insert; one retry handles that race.
		if _, retryErr := l.DB.Exec(ctx, insert, owner, now.Format(time.RFC3339Nano)); retryErr != nil {
			return nil, ErrLocked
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
