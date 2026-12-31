package cache

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/rroblf01/foundry/v3/db"
	"github.com/rroblf01/foundry/v3/errs"
)

// DatabaseCache stores values in a database table.
type DatabaseCache struct {
	Conn           db.DB
	Table          string
	Prefix         string
	Version        int
	DefaultTimeout time.Duration

	now func() time.Time
}

// NewDatabaseCache opens a database cache and creates its table.
func NewDatabaseCache(ctx context.Context, conn db.DB, table string) (*DatabaseCache, error) {
	if conn == nil {
		return nil, fmt.Errorf("cache: database connection is required")
	}
	if strings.TrimSpace(table) == "" {
		table = "foundry_cache"
	}
	cache := &DatabaseCache{
		Conn: conn, Table: table, Version: 1, DefaultTimeout: 5 * time.Minute,
		now: time.Now,
	}
	if err := cache.createTable(ctx); err != nil {
		return nil, err
	}
	return cache, nil
}

// CreateTableSQL returns the statement creating a database cache table, as
// run by NewDatabaseCache.
func CreateTableSQL(dialect db.Dialect, name string) string {
	keyType := "TEXT"
	if strings.EqualFold(dialect.Name(), "mysql") {
		keyType = "VARCHAR(512)"
	}
	return fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %s (
		cache_key %s PRIMARY KEY,
		expires BIGINT NOT NULL,
		value TEXT NOT NULL
	)`, dialect.QuoteIdent(name), keyType)
}

func (c *DatabaseCache) createTable(ctx context.Context) error {
	if _, err := c.Conn.Exec(ctx, CreateTableSQL(c.Conn.Dialect(), c.Table)); err != nil {
		return fmt.Errorf("cache: create table %s: %w", c.Table, err)
	}
	return nil
}

// MakeKey returns the versioned cache key.
func (c *DatabaseCache) MakeKey(key string) string {
	return versionedKey(c.Prefix, c.Version, key)
}

// Get implements Cache.
func (c *DatabaseCache) Get(ctx context.Context, key string) (any, bool) {
	expires, encoded, ok := c.loadEntry(ctx, key)
	if !ok {
		return nil, false
	}
	if expires != 0 && c.time().UnixNano() >= expires {
		// Conditional, so that a value written meanwhile survives.
		_, _ = c.Conn.Exec(ctx, fmt.Sprintf("DELETE FROM %s WHERE cache_key = %s AND expires = %s",
			c.Conn.Dialect().QuoteIdent(c.Table), c.Conn.Dialect().Placeholder(1),
			c.Conn.Dialect().Placeholder(2)), c.MakeKey(key), expires)
		return nil, false
	}
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return nil, false
	}
	value, err := decodeValue(data)
	if err != nil {
		return nil, false
	}
	return value, true
}

func (c *DatabaseCache) loadEntry(ctx context.Context, key string) (int64, string, bool) {
	cacheKey := c.MakeKey(key)
	rows, err := c.Conn.Query(ctx, fmt.Sprintf("SELECT expires, value FROM %s WHERE cache_key = %s",
		c.Conn.Dialect().QuoteIdent(c.Table), c.Conn.Dialect().Placeholder(1)), cacheKey)
	if err != nil {
		return 0, "", false
	}
	defer rows.Close()
	if !rows.Next() {
		return 0, "", false
	}
	var expires int64
	var encoded string
	if err := rows.Scan(&expires, &encoded); err != nil {
		return 0, "", false
	}
	return expires, encoded, true
}

// Set implements Cache.
func (c *DatabaseCache) Set(ctx context.Context, key string, value any, timeout time.Duration) error {
	encoded, err := encodeValue(value)
	if err != nil {
		return err
	}
	if timeout == 0 {
		timeout = c.DefaultTimeout
	}
	expires := int64(0)
	if timeout > 0 {
		expires = c.time().Add(timeout).UnixNano()
	}
	cacheKey, text := c.MakeKey(key), base64.StdEncoding.EncodeToString(encoded)
	for attempt := 0; ; attempt++ {
		err = c.write(ctx, cacheKey, expires, text)
		if err == nil || attempt >= databaseCacheMaxRetries || !retryableDatabaseError(err) {
			return err
		}
		if err := waitDatabaseCacheRetry(ctx, attempt); err != nil {
			return err
		}
	}
}

// write stores one row so that concurrent writers of a key do not collide:
// PostgreSQL and MySQL upsert, SQLite serialises writing transactions.
func (c *DatabaseCache) write(ctx context.Context, cacheKey string, expires int64, value string) error {
	dialect := c.Conn.Dialect()
	table := dialect.QuoteIdent(c.Table)
	insert := fmt.Sprintf("INSERT INTO %s (cache_key, expires, value) VALUES (%s, %s, %s)",
		table, dialect.Placeholder(1), dialect.Placeholder(2), dialect.Placeholder(3))
	switch strings.ToLower(dialect.Name()) {
	case "postgres":
		insert += " ON CONFLICT (cache_key) DO UPDATE SET expires = excluded.expires, value = excluded.value"
	case "mysql":
		insert += " ON DUPLICATE KEY UPDATE expires = VALUES(expires), value = VALUES(value)"
	default:
		tx, err := c.Conn.Begin(ctx)
		if err != nil {
			return err
		}
		defer func() { _ = tx.Rollback(context.Background()) }()
		if _, err := tx.Exec(ctx, fmt.Sprintf("DELETE FROM %s WHERE cache_key = %s",
			table, dialect.Placeholder(1)), cacheKey); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, insert, cacheKey, expires, value); err != nil {
			return err
		}
		return tx.Commit(ctx)
	}
	_, err := c.Conn.Exec(ctx, insert, cacheKey, expires, value)
	return err
}

// Add implements Cache.
func (c *DatabaseCache) Add(ctx context.Context, key string, value any, timeout time.Duration) (bool, error) {
	encoded, err := encodeValue(value)
	if err != nil {
		return false, err
	}
	if timeout == 0 {
		timeout = c.DefaultTimeout
	}
	for attempt := 0; attempt < databaseCacheMaxRetries; attempt++ {
		added, err := c.addOnce(ctx, key, encoded, timeout)
		if err == nil {
			return added, nil
		}
		if !retryableDatabaseError(err) {
			return false, err
		}
		if err := waitDatabaseCacheRetry(ctx, attempt); err != nil {
			return false, err
		}
	}
	return false, errors.New("cache: add contention retry limit exceeded")
}

func (c *DatabaseCache) addOnce(ctx context.Context, key string, encoded []byte, timeout time.Duration) (bool, error) {
	now := c.time()
	expires := int64(0)
	if timeout > 0 {
		expires = now.Add(timeout).UnixNano()
	}
	tx, err := c.Conn.Begin(ctx)
	if err != nil {
		return false, err
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback(context.Background())
		}
	}()
	cacheKey := c.MakeKey(key)
	query := fmt.Sprintf("SELECT expires FROM %s WHERE cache_key = %s",
		c.Conn.Dialect().QuoteIdent(c.Table), c.Conn.Dialect().Placeholder(1))
	if strings.EqualFold(c.Conn.Dialect().Name(), "postgres") {
		query += " FOR UPDATE"
	}
	rows, err := tx.Query(ctx, query, cacheKey)
	if err != nil {
		return false, err
	}
	exists := false
	existingExpires := int64(0)
	if rows.Next() {
		if err := rows.Scan(&existingExpires); err != nil {
			rows.Close()
			return false, err
		}
		exists = true
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return false, err
	}
	rows.Close()
	if exists && (existingExpires == 0 || now.UnixNano() < existingExpires) {
		if err := tx.Rollback(ctx); err != nil {
			return false, err
		}
		committed = true
		return false, nil
	}
	if exists {
		if _, err := tx.Exec(ctx, fmt.Sprintf("DELETE FROM %s WHERE cache_key = %s",
			c.Conn.Dialect().QuoteIdent(c.Table), c.Conn.Dialect().Placeholder(1)), cacheKey); err != nil {
			return false, err
		}
	}
	if _, err := tx.Exec(ctx, fmt.Sprintf("INSERT INTO %s (cache_key, expires, value) VALUES (%s, %s, %s)",
		c.Conn.Dialect().QuoteIdent(c.Table), c.Conn.Dialect().Placeholder(1),
		c.Conn.Dialect().Placeholder(2), c.Conn.Dialect().Placeholder(3)),
		cacheKey, expires, base64.StdEncoding.EncodeToString(encoded)); err != nil {
		if errors.Is(err, errs.ErrIntegrity) {
			return false, nil
		}
		return false, err
	}
	if err := tx.Commit(ctx); err != nil {
		return false, err
	}
	committed = true
	return true, nil
}

// Delete implements Cache.
func (c *DatabaseCache) Delete(ctx context.Context, key string) error {
	_, err := c.Conn.Exec(ctx, fmt.Sprintf("DELETE FROM %s WHERE cache_key = %s",
		c.Conn.Dialect().QuoteIdent(c.Table), c.Conn.Dialect().Placeholder(1)), c.MakeKey(key))
	return err
}

// GetMany implements Cache.
func (c *DatabaseCache) GetMany(ctx context.Context, keys []string) (map[string]any, error) {
	out := make(map[string]any, len(keys))
	for _, key := range keys {
		if value, ok := c.Get(ctx, key); ok {
			out[key] = value
		}
	}
	return out, nil
}

// SetMany implements Cache.
func (c *DatabaseCache) SetMany(ctx context.Context, values map[string]any, timeout time.Duration) error {
	for key, value := range values {
		if err := c.Set(ctx, key, value, timeout); err != nil {
			return err
		}
	}
	return nil
}

// DeleteMany implements Cache.
func (c *DatabaseCache) DeleteMany(ctx context.Context, keys []string) error {
	for _, key := range keys {
		if err := c.Delete(ctx, key); err != nil {
			return err
		}
	}
	return nil
}

// Has implements Cache.
func (c *DatabaseCache) Has(ctx context.Context, key string) bool {
	_, ok := c.Get(ctx, key)
	return ok
}

// Touch implements Cache.
func (c *DatabaseCache) Touch(ctx context.Context, key string, timeout time.Duration) bool {
	if _, ok := c.Get(ctx, key); !ok {
		return false
	}
	if timeout == 0 {
		timeout = c.DefaultTimeout
	}
	expires := int64(0)
	if timeout > 0 {
		expires = c.time().Add(timeout).UnixNano()
	}
	_, err := c.Conn.Exec(ctx, fmt.Sprintf("UPDATE %s SET expires = %s WHERE cache_key = %s",
		c.Conn.Dialect().QuoteIdent(c.Table), c.Conn.Dialect().Placeholder(1),
		c.Conn.Dialect().Placeholder(2)), expires, c.MakeKey(key))
	return err == nil
}

// Incr implements Cache.
func (c *DatabaseCache) Incr(ctx context.Context, key string, delta int64) (int64, error) {
	return c.increment(ctx, key, delta)
}

// Decr implements Cache.
func (c *DatabaseCache) Decr(ctx context.Context, key string, delta int64) (int64, error) {
	return c.increment(ctx, key, -delta)
}

const (
	databaseCacheMaxRetries  = 1000
	databaseCacheMaxBackoff  = 5 * time.Millisecond
	databaseCacheInitialWait = 50 * time.Microsecond
)

func retryableDatabaseError(err error) bool {
	if err == nil {
		return false
	}
	var dbErr *db.Error
	if errors.As(err, &dbErr) && strings.HasPrefix(dbErr.Code, "40") {
		return true
	}
	message := strings.ToLower(err.Error())
	return strings.Contains(message, "deadlock") ||
		strings.Contains(message, "try restarting transaction") ||
		strings.Contains(message, "lock wait timeout")
}

func waitDatabaseCacheRetry(ctx context.Context, attempt int) error {
	pause := time.Duration(attempt+1) * databaseCacheInitialWait
	if pause > databaseCacheMaxBackoff {
		pause = databaseCacheMaxBackoff
	}
	jitter := time.Duration((time.Now().UnixNano() + int64(attempt)*7919) % int64(pause+1))
	timer := time.NewTimer(pause + jitter)
	select {
	case <-ctx.Done():
		timer.Stop()
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func (c *DatabaseCache) increment(ctx context.Context, key string, delta int64) (int64, error) {
	for attempt := 0; attempt < databaseCacheMaxRetries; attempt++ {
		value, retry, err := c.incrementOnce(ctx, key, delta)
		if err != nil {
			if !retryableDatabaseError(err) {
				return 0, err
			}
			retry = true
		} else if !retry {
			return value, nil
		}
		if err := waitDatabaseCacheRetry(ctx, attempt); err != nil {
			return 0, err
		}
	}
	return 0, errors.New("cache: increment contention retry limit exceeded")
}

func (c *DatabaseCache) incrementOnce(ctx context.Context, key string, delta int64) (int64, bool, error) {
	tx, err := c.Conn.Begin(ctx)
	if err != nil {
		return 0, false, err
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback(context.Background())
		}
	}()
	cacheKey := c.MakeKey(key)
	query := fmt.Sprintf("SELECT expires, value FROM %s WHERE cache_key = %s",
		c.Conn.Dialect().QuoteIdent(c.Table), c.Conn.Dialect().Placeholder(1))
	dialectName := strings.ToLower(c.Conn.Dialect().Name())
	if dialectName == "postgres" {
		query += " FOR UPDATE"
	}
	rows, err := tx.Query(ctx, query, cacheKey)
	if err != nil {
		return 0, false, err
	}
	found := false
	var expires int64
	var encoded string
	if rows.Next() {
		if err := rows.Scan(&expires, &encoded); err != nil {
			rows.Close()
			return 0, false, err
		}
		found = true
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return 0, false, err
	}
	rows.Close()
	if found && dialectName == "mysql" {
		// Lock the existing row only after confirming it exists; locking a
		// missing key with FOR UPDATE takes a gap lock and can deadlock with
		// concurrent inserts on the missing-key path.
		lockRows, err := tx.Query(ctx, query+" FOR UPDATE", cacheKey)
		if err != nil {
			return 0, false, err
		}
		if !lockRows.Next() {
			lockRows.Close()
			return 0, true, nil
		}
		if err := lockRows.Scan(&expires, &encoded); err != nil {
			lockRows.Close()
			return 0, false, err
		}
		if err := lockRows.Err(); err != nil {
			lockRows.Close()
			return 0, false, err
		}
		lockRows.Close()
	}
	now := c.time()
	if !found || (expires != 0 && now.UnixNano() >= expires) {
		if found {
			if _, err := tx.Exec(ctx, fmt.Sprintf("DELETE FROM %s WHERE cache_key = %s",
				c.Conn.Dialect().QuoteIdent(c.Table), c.Conn.Dialect().Placeholder(1)), cacheKey); err != nil {
				return 0, false, err
			}
		}
		updated, err := encodeValue(delta)
		if err != nil {
			return 0, false, err
		}
		timeout := c.DefaultTimeout
		expiresValue := int64(0)
		if timeout > 0 {
			expiresValue = now.Add(timeout).UnixNano()
		}
		if _, err := tx.Exec(ctx, fmt.Sprintf("INSERT INTO %s (cache_key, expires, value) VALUES (%s, %s, %s)",
			c.Conn.Dialect().QuoteIdent(c.Table), c.Conn.Dialect().Placeholder(1),
			c.Conn.Dialect().Placeholder(2), c.Conn.Dialect().Placeholder(3)),
			cacheKey, expiresValue, base64.StdEncoding.EncodeToString(updated)); err != nil {
			if errors.Is(err, errs.ErrIntegrity) {
				return 0, true, nil
			}
			return 0, false, err
		}
		if err := tx.Commit(ctx); err != nil {
			return 0, false, err
		}
		committed = true
		return delta, false, nil
	}
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return 0, false, err
	}
	current, err := decodeValue(data)
	if err != nil {
		return 0, false, err
	}
	number, err := integerValue(current)
	if err != nil {
		return 0, false, err
	}
	value := number + delta
	updated, err := encodeValue(value)
	if err != nil {
		return 0, false, err
	}
	if _, err := tx.Exec(ctx, fmt.Sprintf("UPDATE %s SET value = %s WHERE cache_key = %s",
		c.Conn.Dialect().QuoteIdent(c.Table), c.Conn.Dialect().Placeholder(1),
		c.Conn.Dialect().Placeholder(2)), base64.StdEncoding.EncodeToString(updated), cacheKey); err != nil {
		return 0, false, err
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, false, err
	}
	committed = true
	return value, false, nil
}

// Clear removes every row of the table, or only the entries of this prefix and
// version when a Prefix is set.
func (c *DatabaseCache) Clear(ctx context.Context) error {
	if c.Prefix != "" {
		return c.clearPrefix(ctx, "")
	}
	_, err := c.Conn.Exec(ctx, "DELETE FROM "+c.Conn.Dialect().QuoteIdent(c.Table))
	return err
}

func (c *DatabaseCache) clearPrefix(ctx context.Context, prefix string) error {
	start, err := storagePrefix(keyScope(c.Prefix, c.Version), prefix)
	if err != nil {
		return err
	}
	_, err = c.Conn.Exec(ctx, fmt.Sprintf("DELETE FROM %s WHERE SUBSTR(cache_key, 1, %d) = %s",
		c.Conn.Dialect().QuoteIdent(c.Table), utf8.RuneCountInString(start),
		c.Conn.Dialect().Placeholder(1)), start)
	return err
}

func (c *DatabaseCache) remainingTTL(ctx context.Context, key string) (time.Duration, bool) {
	expires, _, ok := c.loadEntry(ctx, key)
	switch {
	case !ok:
		return 0, false
	case expires == 0:
		return -1, true
	}
	return max(time.Duration(expires-c.time().UnixNano()), 0), true
}

func (c *DatabaseCache) time() time.Time {
	if c.now == nil {
		return time.Now()
	}
	return c.now()
}
