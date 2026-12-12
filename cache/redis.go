package cache

import (
	"bufio"
	"context"
	"fmt"
	"hash/fnv"
	"io"
	"net"
	"strconv"
	"strings"
	"time"
)

// RedisCache stores gob-encoded values in Redis using RESP2. Increment and
// decrement use a read-modify-write and reset the entry lifetime to the
// default timeout; Clear flushes the selected database.
type RedisCache struct {
	Servers        []string
	Prefix         string
	Version        int
	DefaultTimeout time.Duration

	// Dial overrides the network dialer in tests.
	Dial func(ctx context.Context, network, address string) (net.Conn, error)
}

// NewRedisCache returns a cache for servers such as "127.0.0.1:6379".
func NewRedisCache(servers ...string) *RedisCache {
	return &RedisCache{
		Servers: append([]string(nil), servers...),
		Version: 1, DefaultTimeout: 5 * time.Minute,
	}
}

// MakeKey returns the versioned cache key.
func (c *RedisCache) MakeKey(key string) string {
	return versionedKey(c.Prefix, c.Version, key)
}

func (c *RedisCache) server(key string) string {
	if len(c.Servers) == 0 {
		return "127.0.0.1:6379"
	}
	hash := fnv.New32a()
	_, _ = hash.Write([]byte(key))
	return c.Servers[int(hash.Sum32())%len(c.Servers)]
}

func (c *RedisCache) dial(ctx context.Context, key string) (net.Conn, error) {
	return c.dialAddress(ctx, c.server(key))
}

func (c *RedisCache) dialAddress(ctx context.Context, address string) (net.Conn, error) {
	dial := c.Dial
	if dial == nil {
		dialer := &net.Dialer{}
		dial = dialer.DialContext
	}
	conn, err := dial(ctx, "tcp", address)
	if err != nil {
		return nil, err
	}
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	}
	return conn, nil
}

func (c *RedisCache) timeout(value time.Duration) time.Duration {
	if value == 0 {
		return c.DefaultTimeout
	}
	return value
}

func (c *RedisCache) command(ctx context.Context, key string, args ...any) (any, error) {
	conn, err := c.dial(ctx, key)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	writer := bufio.NewWriter(conn)
	if _, err := fmt.Fprintf(writer, "*%d\r\n", len(args)); err != nil {
		return nil, err
	}
	for _, arg := range args {
		var data []byte
		switch value := arg.(type) {
		case string:
			data = []byte(value)
		case []byte:
			data = value
		case int:
			data = []byte(strconv.Itoa(value))
		case int64:
			data = []byte(strconv.FormatInt(value, 10))
		default:
			data = []byte(fmt.Sprint(value))
		}
		if _, err := fmt.Fprintf(writer, "$%d\r\n", len(data)); err != nil {
			return nil, err
		}
		if _, err := writer.Write(data); err != nil {
			return nil, err
		}
		if _, err := writer.WriteString("\r\n"); err != nil {
			return nil, err
		}
	}
	if err := writer.Flush(); err != nil {
		return nil, err
	}
	return readRESP(bufio.NewReader(conn))
}

func readRESP(reader *bufio.Reader) (any, error) {
	prefix, err := reader.ReadByte()
	if err != nil {
		return nil, err
	}
	line, err := reader.ReadString('\n')
	if err != nil {
		return nil, err
	}
	line = strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r")
	switch prefix {
	case '+':
		return line, nil
	case '-':
		return nil, fmt.Errorf("cache: redis error: %s", line)
	case ':':
		return strconv.ParseInt(line, 10, 64)
	case '$':
		length, err := strconv.Atoi(line)
		if err != nil {
			return nil, fmt.Errorf("cache: invalid redis bulk length %q", line)
		}
		if length < 0 {
			return nil, nil
		}
		data := make([]byte, length+2)
		if _, err := io.ReadFull(reader, data); err != nil {
			return nil, err
		}
		return data[:length], nil
	case '*':
		count, err := strconv.Atoi(line)
		if err != nil || count < 0 {
			return nil, fmt.Errorf("cache: invalid redis array length %q", line)
		}
		values := make([]any, count)
		for i := range values {
			values[i], err = readRESP(reader)
			if err != nil {
				return nil, err
			}
		}
		return values, nil
	default:
		return nil, fmt.Errorf("cache: unknown redis response %q", prefix)
	}
}

// Get implements Cache.
func (c *RedisCache) Get(ctx context.Context, key string) (any, bool) {
	response, err := c.command(ctx, key, "GET", c.MakeKey(key))
	if err != nil || response == nil {
		return nil, false
	}
	data, ok := response.([]byte)
	if !ok {
		return nil, false
	}
	value, err := decodeValue(data)
	if err != nil {
		if number, parseErr := strconv.ParseInt(strings.TrimSpace(string(data)), 10, 64); parseErr == nil {
			return number, true
		}
		return nil, false
	}
	return value, true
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
		args = append(args, "PX", timeout.Milliseconds())
	}
	_, err = c.command(ctx, key, args...)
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
		args = append(args, "PX", timeout.Milliseconds())
	}
	args = append(args, "NX")
	response, err := c.command(ctx, key, args...)
	if err != nil {
		return false, err
	}
	if response == nil {
		return false, nil
	}
	return true, nil
}

// Delete implements Cache.
func (c *RedisCache) Delete(ctx context.Context, key string) error {
	_, err := c.command(ctx, key, "DEL", c.MakeKey(key))
	return err
}

// GetMany implements Cache.
func (c *RedisCache) GetMany(ctx context.Context, keys []string) (map[string]any, error) {
	out := make(map[string]any, len(keys))
	for _, key := range keys {
		if value, ok := c.Get(ctx, key); ok {
			out[key] = value
		}
	}
	return out, nil
}

// SetMany implements Cache.
func (c *RedisCache) SetMany(ctx context.Context, values map[string]any, timeout time.Duration) error {
	for key, value := range values {
		if err := c.Set(ctx, key, value, timeout); err != nil {
			return err
		}
	}
	return nil
}

// DeleteMany implements Cache.
func (c *RedisCache) DeleteMany(ctx context.Context, keys []string) error {
	for _, key := range keys {
		if err := c.Delete(ctx, key); err != nil {
			return err
		}
	}
	return nil
}

// Has implements Cache.
func (c *RedisCache) Has(ctx context.Context, key string) bool {
	_, ok := c.Get(ctx, key)
	return ok
}

// Touch implements Cache.
func (c *RedisCache) Touch(ctx context.Context, key string, timeout time.Duration) bool {
	timeout = c.timeout(timeout)
	var response any
	var err error
	if timeout > 0 {
		response, err = c.command(ctx, key, "PEXPIRE", c.MakeKey(key), timeout.Milliseconds())
	} else {
		response, err = c.command(ctx, key, "PERSIST", c.MakeKey(key))
	}
	if err != nil {
		return false
	}
	count, _ := response.(int64)
	return count > 0
}

// Incr implements Cache.
func (c *RedisCache) Incr(ctx context.Context, key string, delta int64) (int64, error) {
	return c.increment(ctx, key, delta)
}

// Decr implements Cache.
func (c *RedisCache) Decr(ctx context.Context, key string, delta int64) (int64, error) {
	return c.increment(ctx, key, -delta)
}

func (c *RedisCache) increment(ctx context.Context, key string, delta int64) (int64, error) {
	response, err := c.command(ctx, key, "INCRBY", c.MakeKey(key), delta)
	if err != nil {
		if strings.Contains(err.Error(), "not an integer") || strings.Contains(err.Error(), "value is not an integer") {
			return 0, ErrNotInteger
		}
		return 0, err
	}
	value, ok := response.(int64)
	if !ok {
		return 0, fmt.Errorf("cache: unexpected redis increment response %v", response)
	}
	return value, nil
}

// Clear implements Cache.
func (c *RedisCache) Clear(ctx context.Context) error {
	for _, server := range c.Servers {
		conn, err := c.dialAddress(ctx, server)
		if err != nil {
			return err
		}
		if _, err := fmt.Fprint(conn, "*1\r\n$7\r\nFLUSHDB\r\n"); err != nil {
			_ = conn.Close()
			return err
		}
		if _, err := readRESP(bufio.NewReader(conn)); err != nil {
			_ = conn.Close()
			return err
		}
		_ = conn.Close()
	}
	return nil
}
