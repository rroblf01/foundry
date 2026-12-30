package cache

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/gob"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type fileEntry struct {
	Expires int64
	Value   []byte
	// Scope and Key let Clear tell the owner of a file, whose name is a hash.
	Scope string
	Key   string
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

// lock serialises access within the process and, through an advisory lock on
// the cache directory, between processes. Without create a missing directory is
// left alone.
func (c *FileBasedCache) lock(create bool) (func(), error) {
	c.mu.Lock()
	if create {
		if err := os.MkdirAll(c.Location, 0o755); err != nil {
			c.mu.Unlock()
			return nil, err
		}
	}
	dir, err := os.Open(c.Location)
	if errors.Is(err, fs.ErrNotExist) && !create {
		return c.mu.Unlock, nil
	}
	if err != nil {
		c.mu.Unlock()
		return nil, err
	}
	if err := lockFD(dir.Fd()); err != nil {
		_ = dir.Close()
		c.mu.Unlock()
		return nil, err
	}
	return func() {
		_ = unlockFD(dir.Fd())
		_ = dir.Close()
		c.mu.Unlock()
	}, nil
}

func readEntry(path string) (fileEntry, error) {
	var stored fileEntry
	data, err := os.ReadFile(path)
	if err != nil {
		return stored, err
	}
	if err := gob.NewDecoder(bytes.NewReader(data)).Decode(&stored); err != nil {
		return stored, fmt.Errorf("%w: %v", errCorruptEntry, err)
	}
	return stored, nil
}

var errCorruptEntry = errors.New("cache: corrupt cache file")

// loadLocked returns the live entry for key, removing a dead or corrupt file.
func (c *FileBasedCache) loadLocked(key string) (fileEntry, bool) {
	path := c.path(key)
	stored, err := readEntry(path)
	if errors.Is(err, errCorruptEntry) {
		_ = os.Remove(path)
	}
	if err != nil {
		return fileEntry{}, false
	}
	if stored.Expires != 0 && c.time().UnixNano() >= stored.Expires {
		_ = os.Remove(path)
		return fileEntry{}, false
	}
	return stored, true
}

// writeLocked replaces the file for key atomically.
func (c *FileBasedCache) writeLocked(key string, stored fileEntry) error {
	var buffer bytes.Buffer
	if err := gob.NewEncoder(&buffer).Encode(stored); err != nil {
		return err
	}
	target := c.path(key)
	temp, err := os.CreateTemp(c.Location, filepath.Base(target)+".*.tmp")
	if err != nil {
		return err
	}
	_, err = temp.Write(buffer.Bytes())
	err = errors.Join(err, temp.Close())
	if err == nil {
		err = os.Rename(temp.Name(), target)
	}
	if err != nil {
		_ = os.Remove(temp.Name())
	}
	return err
}

func (c *FileBasedCache) expiresAt(timeout time.Duration) int64 {
	if timeout == 0 {
		timeout = c.DefaultTimeout
	}
	if timeout > 0 {
		return c.time().Add(timeout).UnixNano()
	}
	return 0
}

// Get implements Cache.
func (c *FileBasedCache) Get(ctx context.Context, key string) (any, bool) {
	unlock, err := c.lock(false)
	if err != nil {
		return nil, false
	}
	defer unlock()
	return c.getLocked(key)
}

func (c *FileBasedCache) getLocked(key string) (any, bool) {
	stored, ok := c.loadLocked(key)
	if !ok {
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
	unlock, err := c.lock(true)
	if err != nil {
		return err
	}
	defer unlock()
	return c.setLocked(key, value, timeout)
}

func (c *FileBasedCache) setLocked(key string, value any, timeout time.Duration) error {
	encoded, err := encodeValue(value)
	if err != nil {
		return err
	}
	return c.writeLocked(key, fileEntry{
		Expires: c.expiresAt(timeout), Value: encoded,
		Scope: keyScope(c.Prefix, c.Version), Key: key,
	})
}

// Add implements Cache.
func (c *FileBasedCache) Add(ctx context.Context, key string, value any, timeout time.Duration) (bool, error) {
	unlock, err := c.lock(true)
	if err != nil {
		return false, err
	}
	defer unlock()
	if _, ok := c.getLocked(key); ok {
		return false, nil
	}
	if err := c.setLocked(key, value, timeout); err != nil {
		return false, err
	}
	return true, nil
}

// Delete implements Cache.
func (c *FileBasedCache) Delete(ctx context.Context, key string) error {
	unlock, err := c.lock(false)
	if err != nil {
		return err
	}
	defer unlock()
	err = os.Remove(c.path(key))
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

// GetMany implements Cache.
func (c *FileBasedCache) GetMany(ctx context.Context, keys []string) (map[string]any, error) {
	unlock, err := c.lock(false)
	if err != nil {
		return nil, err
	}
	defer unlock()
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
	unlock, err := c.lock(true)
	if err != nil {
		return err
	}
	defer unlock()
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
	_, ok := c.Get(ctx, key)
	return ok
}

// Touch implements Cache.
func (c *FileBasedCache) Touch(ctx context.Context, key string, timeout time.Duration) bool {
	unlock, err := c.lock(false)
	if err != nil {
		return false
	}
	defer unlock()
	stored, ok := c.loadLocked(key)
	if !ok {
		return false
	}
	stored.Expires = c.expiresAt(timeout)
	return c.writeLocked(key, stored) == nil
}

func (c *FileBasedCache) remainingTTL(_ context.Context, key string) (time.Duration, bool) {
	unlock, err := c.lock(false)
	if err != nil {
		return 0, false
	}
	defer unlock()
	stored, ok := c.loadLocked(key)
	switch {
	case !ok:
		return 0, true
	case stored.Expires == 0:
		return -1, true
	}
	return max(time.Duration(stored.Expires-c.time().UnixNano()), 0), true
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
	unlock, err := c.lock(true)
	if err != nil {
		return 0, err
	}
	defer unlock()
	stored, ok := c.loadLocked(key)
	if !ok {
		if err := c.setLocked(key, delta, 0); err != nil {
			return 0, err
		}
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
	stored.Value, err = encodeValue(value)
	if err != nil {
		return 0, err
	}
	if err := c.writeLocked(key, stored); err != nil {
		return 0, err
	}
	return value, nil
}

// Clear removes the cache files under Location and leaves any other file alone.
// With a Prefix, only the entries of this prefix and version are removed.
func (c *FileBasedCache) Clear(ctx context.Context) error {
	scope := ""
	if c.Prefix != "" {
		scope = keyScope(c.Prefix, c.Version)
	}
	return c.remove(scope, "")
}

func (c *FileBasedCache) clearPrefix(_ context.Context, prefix string) error {
	return c.remove(keyScope(c.Prefix, c.Version), prefix)
}

// remove deletes the cache files of scope whose key starts with prefix. An empty
// scope matches every cache file. Files that do not record a scope go too.
func (c *FileBasedCache) remove(scope, prefix string) error {
	unlock, err := c.lock(false)
	if err != nil {
		return err
	}
	defer unlock()
	entries, err := os.ReadDir(c.Location)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if entry.IsDir() || !isCacheFile(entry.Name()) {
			continue
		}
		path := filepath.Join(c.Location, entry.Name())
		if scope != "" && strings.HasSuffix(path, ".cache") {
			stored, err := readEntry(path)
			if err == nil && stored.Scope != "" && (stored.Scope != scope || !strings.HasPrefix(stored.Key, prefix)) {
				continue
			}
		}
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}

// isCacheFile recognises the names this cache creates: a SHA-256 followed by
// ".cache", or a temporary file left behind while writing one.
func isCacheFile(name string) bool {
	const digest = 2 * sha256.Size
	if len(name) < digest {
		return false
	}
	if _, err := hex.DecodeString(name[:digest]); err != nil {
		return false
	}
	rest := name[digest:]
	return rest == ".cache" || (strings.HasPrefix(rest, ".cache.") && strings.HasSuffix(rest, "tmp"))
}

func (c *FileBasedCache) time() time.Time {
	if c.now == nil {
		return time.Now()
	}
	return c.now()
}
