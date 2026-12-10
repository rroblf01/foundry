package cache

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/gob"
	"encoding/hex"
	"os"
	"path/filepath"
	"sync"
	"time"
)

type fileEntry struct {
	Expires int64
	Value   []byte
}

// FileBasedCache stores each value in a file under Location.
type FileBasedCache struct {
	Location       string
	Prefix         string
	Version        int
	DefaultTimeout time.Duration

	mu  sync.Mutex
	now func() time.Time
}

// NewFileBasedCache returns a file cache rooted at location.
func NewFileBasedCache(location string) *FileBasedCache {
	return &FileBasedCache{
		Location: location, Version: 1, DefaultTimeout: 5 * time.Minute,
		now: time.Now,
	}
}

// MakeKey returns the versioned cache key.
func (c *FileBasedCache) MakeKey(key string) string {
	return versionedKey(c.Prefix, c.Version, key)
}

func (c *FileBasedCache) path(key string) string {
	sum := sha256.Sum256([]byte(c.MakeKey(key)))
	return filepath.Join(c.Location, hex.EncodeToString(sum[:])+".cache")
}

// Get implements Cache.
func (c *FileBasedCache) Get(ctx context.Context, key string) (any, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	data, err := os.ReadFile(c.path(key))
	if err != nil {
		return nil, false
	}
	var stored fileEntry
	if err := gob.NewDecoder(bytes.NewReader(data)).Decode(&stored); err != nil {
		_ = os.Remove(c.path(key))
		return nil, false
	}
	if stored.Expires != 0 && c.time().UnixNano() >= stored.Expires {
		_ = os.Remove(c.path(key))
		return nil, false
	}
	value, err := decodeValue(stored.Value)
	if err != nil {
		return nil, false
	}
	return value, true
}

// Set implements Cache.
func (c *FileBasedCache) Set(ctx context.Context, key string, value any, timeout time.Duration) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.setLocked(key, value, timeout)
}

func (c *FileBasedCache) setLocked(key string, value any, timeout time.Duration) error {
	encoded, err := encodeValue(value)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(c.Location, 0o755); err != nil {
		return err
	}
	expires := int64(0)
	if timeout == 0 {
		timeout = c.DefaultTimeout
	}
	if timeout > 0 {
		expires = c.time().Add(timeout).UnixNano()
	}
	var buffer bytes.Buffer
	if err := gob.NewEncoder(&buffer).Encode(fileEntry{Expires: expires, Value: encoded}); err != nil {
		return err
	}
	target := c.path(key)
	temp := target + ".tmp"
	if err := os.WriteFile(temp, buffer.Bytes(), 0o600); err != nil {
		return err
	}
	return os.Rename(temp, target)
}

// Add implements Cache.
func (c *FileBasedCache) Add(ctx context.Context, key string, value any, timeout time.Duration) (bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.getLocked(key); ok {
		return false, nil
	}
	if err := c.setLocked(key, value, timeout); err != nil {
		return false, err
	}
	return true, nil
}

func (c *FileBasedCache) getLocked(key string) (any, bool) {
	data, err := os.ReadFile(c.path(key))
	if err != nil {
		return nil, false
	}
	var stored fileEntry
	if err := gob.NewDecoder(bytes.NewReader(data)).Decode(&stored); err != nil {
		_ = os.Remove(c.path(key))
		return nil, false
	}
	if stored.Expires != 0 && c.time().UnixNano() >= stored.Expires {
		_ = os.Remove(c.path(key))
		return nil, false
	}
	value, err := decodeValue(stored.Value)
	if err != nil {
		return nil, false
	}
	return value, true
}

// Delete implements Cache.
func (c *FileBasedCache) Delete(ctx context.Context, key string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	err := os.Remove(c.path(key))
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

// GetMany implements Cache.
func (c *FileBasedCache) GetMany(ctx context.Context, keys []string) (map[string]any, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make(map[string]any, len(keys))
	for _, key := range keys {
		if value, ok := c.getLocked(key); ok {
			out[key] = value
		}
	}
	return out, nil
}

// SetMany implements Cache.
func (c *FileBasedCache) SetMany(ctx context.Context, values map[string]any, timeout time.Duration) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	for key, value := range values {
		if err := c.setLocked(key, value, timeout); err != nil {
			return err
		}
	}
	return nil
}

// DeleteMany implements Cache.
func (c *FileBasedCache) DeleteMany(ctx context.Context, keys []string) error {
	for _, key := range keys {
		if err := c.Delete(ctx, key); err != nil {
			return err
		}
	}
	return nil
}

// Has implements Cache.
func (c *FileBasedCache) Has(ctx context.Context, key string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	_, ok := c.getLocked(key)
	return ok
}

// Touch implements Cache.
func (c *FileBasedCache) Touch(ctx context.Context, key string, timeout time.Duration) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	data, err := os.ReadFile(c.path(key))
	if err != nil {
		return false
	}
	var stored fileEntry
	if err := gob.NewDecoder(bytes.NewReader(data)).Decode(&stored); err != nil {
		return false
	}
	if stored.Expires != 0 && c.time().UnixNano() >= stored.Expires {
		_ = os.Remove(c.path(key))
		return false
	}
	if timeout == 0 {
		timeout = c.DefaultTimeout
	}
	if timeout > 0 {
		stored.Expires = c.time().Add(timeout).UnixNano()
	} else {
		stored.Expires = 0
	}
	var buffer bytes.Buffer
	if err := gob.NewEncoder(&buffer).Encode(stored); err != nil {
		return false
	}
	return os.WriteFile(c.path(key), buffer.Bytes(), 0o600) == nil
}

// Incr implements Cache.
func (c *FileBasedCache) Incr(ctx context.Context, key string, delta int64) (int64, error) {
	return c.increment(key, delta)
}

// Decr implements Cache.
func (c *FileBasedCache) Decr(ctx context.Context, key string, delta int64) (int64, error) {
	return c.increment(key, -delta)
}

func (c *FileBasedCache) increment(key string, delta int64) (int64, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	data, err := os.ReadFile(c.path(key))
	if err != nil {
		c.setLocked(key, delta, 0)
		return delta, nil
	}
	var stored fileEntry
	if err := gob.NewDecoder(bytes.NewReader(data)).Decode(&stored); err != nil {
		_ = os.Remove(c.path(key))
		c.setLocked(key, delta, 0)
		return delta, nil
	}
	if stored.Expires != 0 && c.time().UnixNano() >= stored.Expires {
		_ = os.Remove(c.path(key))
		c.setLocked(key, delta, 0)
		return delta, nil
	}
	current, err := decodeValue(stored.Value)
	if err != nil {
		return 0, err
	}
	number, err := integerValue(current)
	if err != nil {
		return 0, err
	}
	value := number + delta
	encoded, err := encodeValue(value)
	if err != nil {
		return 0, err
	}
	stored.Value = encoded
	var buffer bytes.Buffer
	if err := gob.NewEncoder(&buffer).Encode(stored); err != nil {
		return 0, err
	}
	if err := os.WriteFile(c.path(key), buffer.Bytes(), 0o600); err != nil {
		return 0, err
	}
	return value, nil
}

// Clear implements Cache.
func (c *FileBasedCache) Clear(ctx context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	entries, err := os.ReadDir(c.Location)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		if err := os.Remove(filepath.Join(c.Location, entry.Name())); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}

func (c *FileBasedCache) time() time.Time {
	if c.now == nil {
		return time.Now()
	}
	return c.now()
}
