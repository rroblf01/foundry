package cache

import (
	"context"
	"crypto/tls"
	"fmt"
	"hash/fnv"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"

	foundryredis "github.com/rroblf01/foundry/v3/redis"
)

// RedisCache stores gob-encoded values in Redis using RESP2. Commands reuse a
// pooled client per server; IncrementWindow uses an atomic Lua script.
type RedisCache struct {
	Servers        []string
	Prefix         string
	Version        int
	DefaultTimeout time.Duration

	// Username, Password, DB, TLSConfig, ClientName, PoolSize and timeouts
	// configure connections created for plain host:port servers or URL entries
	// such as redis://:pass@127.0.0.1:6379/1. Explicit fields override values
	// parsed from a URL.
	Username     string
	Password     string
	DB           int
	TLSConfig    *tls.Config
	ClientName   string
	PoolSize     int
	DialTimeout  time.Duration
	ReadTimeout  time.Duration
	WriteTimeout time.Duration

	// Dial overrides the network dialer in tests.
	Dial func(ctx context.Context, network, address string) (net.Conn, error)

	mu      sync.Mutex
	clients map[string]*foundryredis.Client
}

// NewRedisCache returns a cache for servers such as "127.0.0.1:6379".
func NewRedisCache(servers ...string) *RedisCache {
	return &RedisCache{
		Servers:        append([]string(nil), servers...),
		Version:        1,
		DefaultTimeout: 5 * time.Minute,
	}
}

// MakeKey returns the versioned cache key.
func (c *RedisCache) MakeKey(key string) string {
	return versionedKey(c.Prefix, c.Version, key)
}

func (c *RedisCache) server(key string) string {
	if len(c.Servers) == 0 {
		return foundryredis.DefaultAddr
	}
	hash := fnv.New32a()
	_, _ = hash.Write([]byte(key))
	return c.Servers[int(hash.Sum32())%len(c.Servers)]
}

func (c *RedisCache) addresses() []string {
	if len(c.Servers) == 0 {
		return []string{foundryredis.DefaultAddr}
	}
	return append([]string(nil), c.Servers...)
}

func (c *RedisCache) clientFor(key string) (*foundryredis.Client, error) {
	return c.clientForAddress(c.server(key))
}

func (c *RedisCache) clientForAddress(address string) (*foundryredis.Client, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.clients == nil {
		c.clients = make(map[string]*foundryredis.Client)
	}
	if client, ok := c.clients[address]; ok {
		return client, nil
	}
	var options foundryredis.Options
	if strings.HasPrefix(address, "redis://") || strings.HasPrefix(address, "rediss://") {
		parsed, err := foundryredis.ParseURL(address)
		if err != nil {
			return nil, err
		}
		options = parsed
	} else {
		options.Addr = address
	}
	if c.Username != "" {
		options.Username = c.Username
	}
	if c.Password != "" {
		options.Password = c.Password
	}
	if c.DB != 0 {
		options.DB = c.DB
	}
	if c.TLSConfig != nil {
		options.TLSConfig = c.TLSConfig.Clone()
	}
	if c.ClientName != "" {
		options.ClientName = c.ClientName
	}
	if c.PoolSize != 0 {
		options.PoolSize = c.PoolSize
	}
	if c.DialTimeout != 0 {
		options.DialTimeout = c.DialTimeout
	}
	if c.ReadTimeout != 0 {
		options.ReadTimeout = c.ReadTimeout
	}
	if c.WriteTimeout != 0 {
		options.WriteTimeout = c.WriteTimeout
	}
	if c.Dial != nil {
		options.Dial = c.Dial
	}
	client, err := foundryredis.NewClient(options)
	if err != nil {
		return nil, err
	}
	c.clients[address] = client
	return client, nil
}

func (c *RedisCache) do(ctx context.Context, key string, args ...any) (any, error) {
	client, err := c.clientFor(key)
	if err != nil {
		return nil, err
	}
	return client.Do(ctx, args...)
}

func (c *RedisCache) timeout(value time.Duration) time.Duration {
	if value == 0 {
		return c.DefaultTimeout
	}
	return value
}

func (c *RedisCache) ttlMillis(value time.Duration) int64 {
	ms := value.Milliseconds()
	if value > 0 && ms < 1 {
		ms = 1
	}
	return ms
}

func decodeRedisValue(data []byte) (any, bool) {
	value, err := decodeValue(data)
	if err == nil {
		return value, true
	}
	if number, parseErr := strconv.ParseInt(strings.TrimSpace(string(data)), 10, 64); parseErr == nil {
		return number, true
	}
	return nil, false
}

// Get implements Cache.
func (c *RedisCache) Get(ctx context.Context, key string) (any, bool) {
	response, err := c.do(ctx, key, "GET", c.MakeKey(key))
	if err != nil || response == nil {
		return nil, false
	}
	data, ok := response.([]byte)
	if !ok {
		if text, ok := response.(string); ok {
			data = []byte(text)
		} else {
			return nil, false
		}
	}
	return decodeRedisValue(data)
}

// Set implements Cache.
func (c *RedisCache) Set(ctx context.Context, key string, value any, timeout time.Duration) error {
	data, err := encodeValue(value)
	if err != nil {
		return err
	}
	args := []any{"SET", c.MakeKey(key), data}
	timeout = c.timeout(timeout)
	if timeout > 0 {
		args = append(args, "PX", c.ttlMillis(timeout))
	}
	_, err = c.do(ctx, key, args...)
	return err
}

// Add implements Cache.
func (c *RedisCache) Add(ctx context.Context, key string, value any, timeout time.Duration) (bool, error) {
	data, err := encodeValue(value)
	if err != nil {
		return false, err
	}
	args := []any{"SET", c.MakeKey(key), data}
	timeout = c.timeout(timeout)
	if timeout > 0 {
		args = append(args, "PX", c.ttlMillis(timeout))
	}
	args = append(args, "NX")
	response, err := c.do(ctx, key, args...)
	if err != nil {
		return false, err
	}
	return response != nil, nil
}

// Delete implements Cache.
func (c *RedisCache) Delete(ctx context.Context, key string) error {
	_, err := c.do(ctx, key, "DEL", c.MakeKey(key))
	return err
}

// GetMany implements Cache using one pipeline.
func (c *RedisCache) GetMany(ctx context.Context, keys []string) (map[string]any, error) {
	out := make(map[string]any, len(keys))
	if len(keys) == 0 {
		return out, nil
	}
	if len(c.Servers) > 1 {
		for _, key := range keys {
			if value, ok := c.Get(ctx, key); ok {
				out[key] = value
			}
		}
		return out, nil
	}
	client, err := c.clientFor(keys[0])
	if err != nil {
		return nil, err
	}
	pipeline := client.Pipeline()
	for _, key := range keys {
		pipeline.Do("GET", c.MakeKey(key))
	}
	replies, err := pipeline.Exec(ctx)
	if err != nil {
		return nil, err
	}
	for i, reply := range replies {
		if reply.Err != nil || reply.Value == nil {
			continue
		}
		var data []byte
		switch value := reply.Value.(type) {
		case []byte:
			data = value
		case string:
			data = []byte(value)
		default:
			continue
		}
		if value, ok := decodeRedisValue(data); ok {
			out[keys[i]] = value
		}
	}
	return out, nil
}

// SetMany implements Cache using one pipeline.
func (c *RedisCache) SetMany(ctx context.Context, values map[string]any, timeout time.Duration) error {
	if len(values) == 0 {
		return nil
	}
	timeout = c.timeout(timeout)
	prepared := make(map[string][]byte, len(values))
	var firstKey string
	for key, value := range values {
		data, err := encodeValue(value)
		if err != nil {
			return err
		}
		prepared[key] = data
		if firstKey == "" {
			firstKey = key
		}
	}
	client, err := c.clientFor(firstKey)
	if err != nil {
		return err
	}
	// Route each key through its own server when multiple servers are
	// configured. With one server everything shares a single pipeline.
	if len(c.Servers) <= 1 {
		pipeline := client.Pipeline()
		for key, data := range prepared {
			args := []any{"SET", c.MakeKey(key), data}
			if timeout > 0 {
				args = append(args, "PX", c.ttlMillis(timeout))
			}
			pipeline.Do(args...)
		}
		replies, err := pipeline.Exec(ctx)
		if err != nil {
			return err
		}
		for _, reply := range replies {
			if reply.Err != nil {
				return reply.Err
			}
		}
		return nil
	}
	for key := range prepared {
		if err := c.Set(ctx, key, values[key], timeout); err != nil {
			return err
		}
	}
	return nil
}

// DeleteMany implements Cache using one pipeline.
func (c *RedisCache) DeleteMany(ctx context.Context, keys []string) error {
	if len(keys) == 0 {
		return nil
	}
	client, err := c.clientFor(keys[0])
	if err != nil {
		return err
	}
	if len(c.Servers) <= 1 {
		pipeline := client.Pipeline()
		for _, key := range keys {
			pipeline.Do("DEL", c.MakeKey(key))
		}
		replies, err := pipeline.Exec(ctx)
		if err != nil {
			return err
		}
		for _, reply := range replies {
			if reply.Err != nil {
				return reply.Err
			}
		}
		return nil
	}
	for _, key := range keys {
		if err := c.Delete(ctx, key); err != nil {
			return err
		}
	}
	return nil
}

// Has implements Cache.
func (c *RedisCache) Has(ctx context.Context, key string) bool {
	response, err := c.do(ctx, key, "EXISTS", c.MakeKey(key))
	if err != nil {
		return false
	}
	count, ok := response.(int64)
	return ok && count > 0
}

// Touch implements Cache.
func (c *RedisCache) Touch(ctx context.Context, key string, timeout time.Duration) bool {
	timeout = c.timeout(timeout)
	var response any
	var err error
	if timeout > 0 {
		response, err = c.do(ctx, key, "PEXPIRE", c.MakeKey(key), c.ttlMillis(timeout))
	} else {
		response, err = c.do(ctx, key, "PERSIST", c.MakeKey(key))
	}
	if err != nil {
		return false
	}
	count, _ := response.(int64)
	if count > 0 {
		return true
	}
	if timeout <= 0 {
		// PERSIST returns 0 when the key exists without an expiry; Touch still
		// succeeded in keeping the key alive.
		return c.Has(ctx, key)
	}
	return false
}

// Incr implements Cache.
func (c *RedisCache) Incr(ctx context.Context, key string, delta int64) (int64, error) {
	return c.increment(ctx, key, delta)
}

// Decr implements Cache.
func (c *RedisCache) Decr(ctx context.Context, key string, delta int64) (int64, error) {
	return c.increment(ctx, key, -delta)
}

// maxCounterAttempts bounds the retries while other clients rewrite a counter.
const maxCounterAttempts = 8

func (c *RedisCache) increment(ctx context.Context, key string, delta int64) (int64, error) {
	for attempt := 0; ; attempt++ {
		response, err := c.do(ctx, key, "INCRBY", c.MakeKey(key), delta)
		if err == nil {
			value, ok := response.(int64)
			if !ok {
				return 0, fmt.Errorf("cache: unexpected redis increment response %v", response)
			}
			return value, nil
		}
		if !isNotIntegerReply(err) {
			return 0, err
		}
		if attempt >= maxCounterAttempts {
			return 0, ErrNotInteger
		}
		if err := c.counterAsText(ctx, key); err != nil {
			return 0, err
		}
	}
}

func isNotIntegerReply(err error) bool {
	return strings.Contains(strings.ToLower(err.Error()), "not an integer")
}

var redisCounterTextScript = foundryredis.NewScript(`if redis.call("GET", KEYS[1]) ~= ARGV[1] then
  return 0
end
local ttl = redis.call("PTTL", KEYS[1])
redis.call("SET", KEYS[1], ARGV[2])
if ttl > 0 then
  redis.call("PEXPIRE", KEYS[1], ttl)
end
return 1`)

// counterAsText rewrites an integer stored by Set in the decimal form INCRBY
// understands, keeping its expiry. It returns ErrNotInteger for other values.
func (c *RedisCache) counterAsText(ctx context.Context, key string) error {
	response, err := c.do(ctx, key, "GET", c.MakeKey(key))
	if err != nil {
		return err
	}
	if response == nil {
		return nil // gone meanwhile; INCRBY will create it
	}
	data, ok := response.([]byte)
	if !ok {
		return ErrNotInteger
	}
	if _, err := strconv.ParseInt(string(data), 10, 64); err == nil {
		return nil // already converted by another client
	}
	value, err := decodeValue(data)
	if err != nil {
		return ErrNotInteger
	}
	number, err := integerValue(value)
	if err != nil {
		return err
	}
	client, err := c.clientFor(key)
	if err != nil {
		return err
	}
	_, err = redisCounterTextScript.Run(ctx, client, []string{c.MakeKey(key)}, data, strconv.FormatInt(number, 10))
	return err
}

// IncrementWindow implements the optional cache.WindowCounter interface using
// one atomic Lua script (INCRBY plus PEXPIRE when the key has no expiry).
func (c *RedisCache) IncrementWindow(ctx context.Context, key string, delta int64, ttl time.Duration) (int64, error) {
	if ttl <= 0 {
		return c.Incr(ctx, key, delta)
	}
	client, err := c.clientFor(key)
	if err != nil {
		return 0, err
	}
	for attempt := 0; ; attempt++ {
		value, err := client.IncrementWindow(ctx, c.MakeKey(key), delta, ttl)
		if err == nil || !isNotIntegerReply(err) {
			return value, err
		}
		if attempt >= maxCounterAttempts {
			return 0, ErrNotInteger
		}
		if err := c.counterAsText(ctx, key); err != nil {
			return 0, err
		}
	}
}

// Clear removes keys under this cache's prefix/version using SCAN and
// pipelined DEL batches. It never runs FLUSHDB, so other applications sharing
// the Redis database are unaffected.
func (c *RedisCache) Clear(ctx context.Context) error {
	return c.clearPrefix(ctx, "")
}

func (c *RedisCache) remainingTTL(ctx context.Context, key string) (time.Duration, bool) {
	response, err := c.do(ctx, key, "PTTL", c.MakeKey(key))
	millis, ok := response.(int64)
	switch {
	case err != nil || !ok:
		return 0, false
	case millis == -1:
		return -1, true
	case millis < 0:
		return 0, true
	}
	return time.Duration(millis) * time.Millisecond, true
}

func (c *RedisCache) clearPrefix(ctx context.Context, prefix string) error {
	start, err := storagePrefix(keyScope(c.Prefix, c.Version), prefix)
	if err != nil {
		return err
	}
	pattern := redisGlobEscape(start) + "*"
	for _, address := range c.addresses() {
		client, err := c.clientForAddress(address)
		if err != nil {
			return err
		}
		var cursor uint64
		for {
			if err := ctx.Err(); err != nil {
				return err
			}
			next, keys, err := client.Scan(ctx, cursor, pattern, 500)
			if err != nil {
				return err
			}
			if len(keys) > 0 {
				pipeline := client.Pipeline()
				for _, key := range keys {
					pipeline.Do("DEL", key)
				}
				replies, err := pipeline.Exec(ctx)
				if err != nil {
					return err
				}
				for _, reply := range replies {
					if reply.Err != nil {
						return reply.Err
					}
				}
			}
			cursor = next
			if cursor == 0 {
				break
			}
		}
	}
	return nil
}

// Stats returns per-server Redis pool statistics.
func (c *RedisCache) Stats() map[string]foundryredis.Stats {
	out := make(map[string]foundryredis.Stats)
	for _, address := range c.addresses() {
		client, err := c.clientForAddress(address)
		if err != nil || client == nil {
			continue
		}
		out[address] = client.Stats()
	}
	return out
}

// Close closes all pooled Redis connections.
func (c *RedisCache) Close() error {
	if c == nil {
		return nil
	}
	c.mu.Lock()
	clients := c.clients
	c.clients = nil
	c.mu.Unlock()
	var firstErr error
	for _, client := range clients {
		if err := client.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

func redisGlobEscape(value string) string {
	var builder strings.Builder
	for _, r := range value {
		switch r {
		case '*', '?', '[', ']', '\\':
			builder.WriteByte('\\')
		}
		builder.WriteRune(r)
	}
	return builder.String()
}
