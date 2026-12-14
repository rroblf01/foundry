package cache

import (
	"context"
	"encoding/base64"
	"fmt"
	"strings"
	"time"

	"github.com/rroblf01/foundry/v2/db"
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

func (c *DatabaseCache) createTable(ctx context.Context) error {
	table := c.Conn.Dialect().QuoteIdent(c.Table)
	statement := fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %s (
		cache_key TEXT PRIMARY KEY,
		expires BIGINT NOT NULL,
		value TEXT NOT NULL
	)`, table)
	_, err := c.Conn.Exec(ctx, statement)
	if err != nil {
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
		_ = c.Delete(ctx, key)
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

// tableScanner is implemented by the native SQLite engine. It lets the cache
// read one table without depending on the SQL driver's SELECT support.
type tableScanner interface {
	ScanTable(name string, fn func(rowid int64, values []any) error) error
}

func (c *DatabaseCache) loadEntry(ctx context.Context, key string) (int64, string, bool) {
	cacheKey := c.MakeKey(key)
	if scanner, ok := c.Conn.(tableScanner); ok {
		var expires int64
		var encoded string
		found := false
		err := scanner.ScanTable(c.Table, func(_ int64, values []any) error {
			if len(values) < 3 {
				return nil
			}
			if fmt.Sprint(values[0]) != cacheKey {
				return nil
			}
			found = true
			switch value := values[1].(type) {
			case int64:
				expires = value
			case int:
				expires = int64(value)
			}
			encoded, _ = values[2].(string)
			return nil
		})
		if err != nil || !found {
			return 0, "", false
		}
		return expires, encoded, true
	}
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
	if err := c.Delete(ctx, key); err != nil {
		return err
	}
	_, err = c.Conn.Exec(ctx, fmt.Sprintf("INSERT INTO %s (cache_key, expires, value) VALUES (%s, %s, %s)",
		c.Conn.Dialect().QuoteIdent(c.Table), c.Conn.Dialect().Placeholder(1),
		c.Conn.Dialect().Placeholder(2), c.Conn.Dialect().Placeholder(3)),
		c.MakeKey(key), expires, base64.StdEncoding.EncodeToString(encoded))
	return err
}

// Add implements Cache.
func (c *DatabaseCache) Add(ctx context.Context, key string, value any, timeout time.Duration) (bool, error) {
	if _, ok := c.Get(ctx, key); ok {
		return false, nil
	}
	if err := c.Set(ctx, key, value, timeout); err != nil {
		return false, err
	}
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

func (c *DatabaseCache) increment(ctx context.Context, key string, delta int64) (int64, error) {
	expires, encoded, ok := c.loadEntry(ctx, key)
	if !ok || (expires != 0 && c.time().UnixNano() >= expires) {
		if ok {
			_ = c.Delete(ctx, key)
		}
		if err := c.Set(ctx, key, delta, 0); err != nil {
			return 0, err
		}
		return delta, nil
	}
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return 0, err
	}
	current, err := decodeValue(data)
	if err != nil {
		return 0, err
	}
	number, err := integerValue(current)
	if err != nil {
		return 0, err
	}
	value := number + delta
	updated, err := encodeValue(value)
	if err != nil {
		return 0, err
	}
	_, err = c.Conn.Exec(ctx, fmt.Sprintf("UPDATE %s SET value = %s WHERE cache_key = %s",
		c.Conn.Dialect().QuoteIdent(c.Table), c.Conn.Dialect().Placeholder(1),
		c.Conn.Dialect().Placeholder(2)), base64.StdEncoding.EncodeToString(updated), c.MakeKey(key))
	if err != nil {
		return 0, err
	}
	return value, nil
}

// Clear implements Cache.
func (c *DatabaseCache) Clear(ctx context.Context) error {
	_, err := c.Conn.Exec(ctx, "DELETE FROM "+c.Conn.Dialect().QuoteIdent(c.Table))
	return err
}

func (c *DatabaseCache) time() time.Time {
	if c.now == nil {
		return time.Now()
	}
	return c.now()
}
