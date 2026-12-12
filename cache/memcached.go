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

// MemcachedCache stores gob-encoded values in one or more memcached servers
// using the text protocol. Increment/decrement is a read-modify-write and
// resets the entry lifetime to the default timeout; Clear flushes the whole
// server.
type MemcachedCache struct {
	Servers        []string
	Prefix         string
	Version        int
	DefaultTimeout time.Duration

	// Dial overrides the network dialer in tests.
	Dial func(ctx context.Context, network, address string) (net.Conn, error)
}

// NewMemcachedCache returns a cache for servers such as "127.0.0.1:11211".
func NewMemcachedCache(servers ...string) *MemcachedCache {
	return &MemcachedCache{
		Servers: append([]string(nil), servers...),
		Version: 1, DefaultTimeout: 5 * time.Minute,
	}
}

// MakeKey returns the versioned cache key.
func (c *MemcachedCache) MakeKey(key string) string {
	return versionedKey(c.Prefix, c.Version, key)
}

func (c *MemcachedCache) server(key string) string {
	if len(c.Servers) == 0 {
		return "127.0.0.1:11211"
	}
	hash := fnv.New32a()
	_, _ = hash.Write([]byte(key))
	return c.Servers[int(hash.Sum32())%len(c.Servers)]
}

func (c *MemcachedCache) dial(ctx context.Context, key string) (net.Conn, error) {
	return c.dialAddress(ctx, c.server(key))
}

func (c *MemcachedCache) dialAddress(ctx context.Context, address string) (net.Conn, error) {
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

func memcachedExpiration(timeout time.Duration) int64 {
	if timeout <= 0 {
		return 0
	}
	seconds := int64((timeout + time.Second - 1) / time.Second)
	if seconds < 1 {
		seconds = 1
	}
	return seconds
}

func (c *MemcachedCache) timeout(value time.Duration) time.Duration {
	if value == 0 {
		return c.DefaultTimeout
	}
	return value
}

// Get implements Cache.
func (c *MemcachedCache) Get(ctx context.Context, key string) (any, bool) {
	data, ok, err := c.get(ctx, c.MakeKey(key))
	if err != nil || !ok {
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

func (c *MemcachedCache) get(ctx context.Context, key string) ([]byte, bool, error) {
	conn, err := c.dial(ctx, key)
	if err != nil {
		return nil, false, err
	}
	defer conn.Close()
	reader := bufio.NewReader(conn)
	if _, err := fmt.Fprintf(conn, "get %s\r\n", key); err != nil {
		return nil, false, err
	}
	line, err := reader.ReadString('\n')
	if err != nil {
		return nil, false, err
	}
	line = strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r")
	if line == "END" {
		return nil, false, nil
	}
	fields := strings.Fields(line)
	if len(fields) < 4 || fields[0] != "VALUE" {
		return nil, false, fmt.Errorf("cache: unexpected memcached response %q", line)
	}
	size, err := strconv.Atoi(fields[3])
	if err != nil || size < 0 {
		return nil, false, fmt.Errorf("cache: invalid memcached size %q", fields[3])
	}
	data := make([]byte, size+2)
	if _, err := io.ReadFull(reader, data); err != nil {
		return nil, false, err
	}
	end, err := reader.ReadString('\n')
	if err != nil {
		return nil, false, err
	}
	if strings.TrimSpace(end) != "END" {
		return nil, false, fmt.Errorf("cache: missing memcached END")
	}
	return data[:size], true, nil
}

func (c *MemcachedCache) store(ctx context.Context, command, key string, value any, timeout time.Duration) (string, error) {
	data, err := encodeValue(value)
	if err != nil {
		return "", err
	}
	conn, err := c.dial(ctx, key)
	if err != nil {
		return "", err
	}
	defer conn.Close()
	expiration := memcachedExpiration(c.timeout(timeout))
	if _, err := fmt.Fprintf(conn, "%s %s 0 %d %d\r\n", command, key, expiration, len(data)); err != nil {
		return "", err
	}
	if _, err := conn.Write(append(data, '\r', '\n')); err != nil {
		return "", err
	}
	line, err := bufio.NewReader(conn).ReadString('\n')
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(line), nil
}

// Set implements Cache.
func (c *MemcachedCache) Set(ctx context.Context, key string, value any, timeout time.Duration) error {
	response, err := c.store(ctx, "set", c.MakeKey(key), value, timeout)
	if err != nil {
		return err
	}
	if response != "STORED" {
		return fmt.Errorf("cache: memcached set returned %q", response)
	}
	return nil
}

// Add implements Cache.
func (c *MemcachedCache) Add(ctx context.Context, key string, value any, timeout time.Duration) (bool, error) {
	response, err := c.store(ctx, "add", c.MakeKey(key), value, timeout)
	if err != nil {
		return false, err
	}
	switch response {
	case "STORED":
		return true, nil
	case "NOT_STORED":
		return false, nil
	default:
		return false, fmt.Errorf("cache: memcached add returned %q", response)
	}
}

// Delete implements Cache.
func (c *MemcachedCache) Delete(ctx context.Context, key string) error {
	response, err := c.simple(ctx, key, "delete "+c.MakeKey(key))
	if err != nil {
		return err
	}
	if response != "DELETED" && response != "NOT_FOUND" {
		return fmt.Errorf("cache: memcached delete returned %q", response)
	}
	return nil
}

func (c *MemcachedCache) simple(ctx context.Context, key, command string) (string, error) {
	conn, err := c.dial(ctx, key)
	if err != nil {
		return "", err
	}
	defer conn.Close()
	if _, err := fmt.Fprintf(conn, "%s\r\n", command); err != nil {
		return "", err
	}
	line, err := bufio.NewReader(conn).ReadString('\n')
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(line), nil
}

// GetMany implements Cache.
func (c *MemcachedCache) GetMany(ctx context.Context, keys []string) (map[string]any, error) {
	out := make(map[string]any, len(keys))
	for _, key := range keys {
		if value, ok := c.Get(ctx, key); ok {
			out[key] = value
		}
	}
	return out, nil
}

// SetMany implements Cache.
func (c *MemcachedCache) SetMany(ctx context.Context, values map[string]any, timeout time.Duration) error {
	for key, value := range values {
		if err := c.Set(ctx, key, value, timeout); err != nil {
			return err
		}
	}
	return nil
}

// DeleteMany implements Cache.
func (c *MemcachedCache) DeleteMany(ctx context.Context, keys []string) error {
	for _, key := range keys {
		if err := c.Delete(ctx, key); err != nil {
			return err
		}
	}
	return nil
}

// Has implements Cache.
func (c *MemcachedCache) Has(ctx context.Context, key string) bool {
	_, ok, err := c.get(ctx, c.MakeKey(key))
	return err == nil && ok
}

// Touch implements Cache.
func (c *MemcachedCache) Touch(ctx context.Context, key string, timeout time.Duration) bool {
	expiration := memcachedExpiration(c.timeout(timeout))
	response, err := c.simple(ctx, key, "touch "+c.MakeKey(key)+" "+strconv.FormatInt(expiration, 10))
	return err == nil && response == "TOUCHED"
}

// Incr implements Cache.
func (c *MemcachedCache) Incr(ctx context.Context, key string, delta int64) (int64, error) {
	return c.increment(ctx, key, delta)
}

// Decr implements Cache.
func (c *MemcachedCache) Decr(ctx context.Context, key string, delta int64) (int64, error) {
	return c.increment(ctx, key, -delta)
}

func (c *MemcachedCache) increment(ctx context.Context, key string, delta int64) (int64, error) {
	command := "incr"
	amount := delta
	if delta < 0 {
		command = "decr"
		amount = -delta
	}
	response, err := c.counter(ctx, c.MakeKey(key), command, amount)
	if err != nil {
		return 0, err
	}
	if response == "NOT_FOUND" {
		added, err := c.addRaw(ctx, c.MakeKey(key), delta)
		if err != nil {
			return 0, err
		}
		if added {
			return delta, nil
		}
		response, err = c.counter(ctx, c.MakeKey(key), command, amount)
		if err != nil {
			return 0, err
		}
	}
	if strings.HasPrefix(response, "CLIENT_ERROR") || strings.HasPrefix(response, "ERROR") {
		return 0, ErrNotInteger
	}
	value, err := strconv.ParseInt(strings.TrimSpace(response), 10, 64)
	if err != nil {
		return 0, fmt.Errorf("cache: unexpected memcached increment response %q", response)
	}
	return value, nil
}

func (c *MemcachedCache) counter(ctx context.Context, key, command string, delta int64) (string, error) {
	conn, err := c.dial(ctx, key)
	if err != nil {
		return "", err
	}
	defer conn.Close()
	if _, err := fmt.Fprintf(conn, "%s %s %d\r\n", command, key, delta); err != nil {
		return "", err
	}
	line, err := bufio.NewReader(conn).ReadString('\n')
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(line), nil
}

func (c *MemcachedCache) addRaw(ctx context.Context, key string, value int64) (bool, error) {
	data := []byte(strconv.FormatInt(value, 10))
	conn, err := c.dial(ctx, key)
	if err != nil {
		return false, err
	}
	defer conn.Close()
	if _, err := fmt.Fprintf(conn, "add %s 0 0 %d\r\n", key, len(data)); err != nil {
		return false, err
	}
	if _, err := conn.Write(append(data, '\r', '\n')); err != nil {
		return false, err
	}
	line, err := bufio.NewReader(conn).ReadString('\n')
	if err != nil {
		return false, err
	}
	switch strings.TrimSpace(line) {
	case "STORED":
		return true, nil
	case "NOT_STORED":
		return false, nil
	default:
		return false, fmt.Errorf("cache: memcached add returned %q", strings.TrimSpace(line))
	}
}

// Clear implements Cache.
func (c *MemcachedCache) Clear(ctx context.Context) error {
	for _, server := range c.Servers {
		conn, err := c.dialAddress(ctx, server)
		if err != nil {
			return err
		}
		if _, err := fmt.Fprint(conn, "flush_all\r\n"); err != nil {
			_ = conn.Close()
			return err
		}
		line, err := bufio.NewReader(conn).ReadString('\n')
		_ = conn.Close()
		if err != nil {
			return err
		}
		if strings.TrimSpace(line) != "OK" {
			return fmt.Errorf("cache: memcached flush_all returned %q", line)
		}
	}
	return nil
}
