// Package redis is a small RESP2 client implemented with the Go standard
// library. It provides connection pooling, authentication, TLS, database
// selection, pipelining, Pub/Sub, Lua scripts and simple distributed locks.
package redis

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha1"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// ErrClosed is returned when a command runs on a closed client or Pub/Sub
// connection.
var ErrClosed = errors.New("redis: client is closed")

// Error is a Redis protocol error reply.
type Error struct {
	Message string
}

func (e *Error) Error() string {
	if e == nil {
		return "<nil>"
	}
	return "redis: " + e.Message
}

// Options configures a Client.
type Options struct {
	// Addr is the Redis/TCP endpoint. It defaults to 127.0.0.1:6379.
	Addr string
	// Username and Password authenticate with ACLs. With an empty username,
	// Password uses the legacy AUTH password form.
	Username string
	Password string
	// DB selects a logical database after authentication.
	DB int
	// ClientName, when set, is sent with CLIENT SETNAME.
	ClientName string
	// TLSConfig enables TLS when non-nil. ServerName defaults to the host in
	// Addr.
	TLSConfig *tls.Config
	// DialTimeout bounds dialing, TLS handshake and authentication. Zero
	// defaults to 5 seconds; a negative value disables the timeout.
	DialTimeout time.Duration
	// ReadTimeout and WriteTimeout bound normal commands. Zero defaults to 5
	// seconds; a negative value disables the timeout. Pub/Sub Receive uses the
	// context deadline instead.
	ReadTimeout  time.Duration
	WriteTimeout time.Duration
	// PoolSize bounds concurrent pooled connections. Zero defaults to 10.
	PoolSize int
	// Dial overrides the network dialer, primarily for tests.
	Dial func(ctx context.Context, network, address string) (net.Conn, error)
}

// Defaults used by Normalize.
const (
	DefaultAddr        = "127.0.0.1:6379"
	DefaultDialTimeout = 5 * time.Second
	DefaultTimeout     = 5 * time.Second
	DefaultPoolSize    = 10
)

// Normalize validates options and fills defaults.
func (o *Options) Normalize() error {
	if strings.TrimSpace(o.Addr) == "" {
		o.Addr = DefaultAddr
	}
	if _, _, err := net.SplitHostPort(o.Addr); err != nil {
		return fmt.Errorf("redis: invalid address %q: %w", o.Addr, err)
	}
	if o.DB < 0 {
		return fmt.Errorf("redis: invalid database %d", o.DB)
	}
	if o.DialTimeout == 0 {
		o.DialTimeout = DefaultDialTimeout
	}
	if o.ReadTimeout == 0 {
		o.ReadTimeout = DefaultTimeout
	}
	if o.WriteTimeout == 0 {
		o.WriteTimeout = DefaultTimeout
	}
	if o.PoolSize == 0 {
		o.PoolSize = DefaultPoolSize
	}
	if o.PoolSize < 0 {
		return fmt.Errorf("redis: invalid pool size %d", o.PoolSize)
	}
	return nil
}

// ParseURL parses redis:// and rediss:// URLs into Options. The database is
// the numeric path component (/0, /1, ...); query parameters dial_timeout,
// read_timeout, write_timeout and pool_size are accepted as durations/numbers.
func ParseURL(raw string) (Options, error) {
	var options Options
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return options, fmt.Errorf("redis: invalid URL: %w", err)
	}
	switch strings.ToLower(u.Scheme) {
	case "redis":
	case "rediss":
		options.TLSConfig = &tls.Config{MinVersion: tls.VersionTLS12}
	default:
		return options, fmt.Errorf("redis: unsupported URL scheme %q", u.Scheme)
	}
	host := u.Hostname()
	if host == "" {
		host = "127.0.0.1"
	}
	port := u.Port()
	if port == "" {
		port = "6379"
	}
	options.Addr = net.JoinHostPort(host, port)
	if u.User != nil {
		options.Username = u.User.Username()
		options.Password, _ = u.User.Password()
	}
	path := strings.TrimPrefix(u.Path, "/")
	if path != "" {
		db, err := strconv.Atoi(path)
		if err != nil || db < 0 {
			return options, fmt.Errorf("redis: invalid database %q", path)
		}
		options.DB = db
	}
	query := u.Query()
	if raw := query.Get("db"); raw != "" {
		db, err := strconv.Atoi(raw)
		if err != nil || db < 0 {
			return options, fmt.Errorf("redis: invalid db %q", raw)
		}
		options.DB = db
	}
	for name, target := range map[string]*time.Duration{
		"dial_timeout":  &options.DialTimeout,
		"read_timeout":  &options.ReadTimeout,
		"write_timeout": &options.WriteTimeout,
	} {
		if raw := query.Get(name); raw != "" {
			parsed, err := parseDuration(raw)
			if err != nil {
				return options, fmt.Errorf("redis: invalid %s %q: %w", name, raw, err)
			}
			*target = parsed
		}
	}
	if raw := query.Get("pool_size"); raw != "" {
		size, err := strconv.Atoi(raw)
		if err != nil || size < 0 {
			return options, fmt.Errorf("redis: invalid pool_size %q", raw)
		}
		options.PoolSize = size
	}
	if options.TLSConfig != nil {
		options.TLSConfig.ServerName = host
	}
	return options, nil
}

func parseDuration(raw string) (time.Duration, error) {
	if raw == "" {
		return 0, nil
	}
	if duration, err := time.ParseDuration(raw); err == nil {
		return duration, nil
	}
	seconds, err := strconv.ParseFloat(raw, 64)
	if err != nil {
		return 0, err
	}
	return time.Duration(seconds * float64(time.Second)), nil
}

// Stats is a snapshot of client connection-pool and command counters.
type Stats struct {
	Addr          string        `json:"addr"`
	PoolSize      int           `json:"poolSize"`
	Open          int           `json:"open"`
	Idle          int           `json:"idle"`
	InUse         int           `json:"inUse"`
	AcquireCount  int64         `json:"acquireCount"`
	WaitCount     int64         `json:"waitCount"`
	WaitDuration  time.Duration `json:"waitDuration"`
	DialCount     int64         `json:"dialCount"`
	CommandCount  int64         `json:"commandCount"`
	PipelineCount int64         `json:"pipelineCount"`
	ErrorCount    int64         `json:"errorCount"`
}

// Client is a concurrency-safe Redis connection pool.
type Client struct {
	opts     Options
	idle     chan *redisConn
	slots    chan struct{}
	closed   atomic.Bool
	closedCh chan struct{}

	acquireCount  atomic.Int64
	waitCount     atomic.Int64
	waitNanos     atomic.Int64
	dialCount     atomic.Int64
	commandCount  atomic.Int64
	pipelineCount atomic.Int64
	errorCount    atomic.Int64
}

// NewClient validates options and returns a lazy client. Connections are
// opened on first use.
func NewClient(options Options) (*Client, error) {
	if err := options.Normalize(); err != nil {
		return nil, err
	}
	if options.TLSConfig != nil {
		cloned := options.TLSConfig.Clone()
		if cloned.ServerName == "" {
			host, _, _ := net.SplitHostPort(options.Addr)
			cloned.ServerName = host
		}
		if cloned.MinVersion == 0 {
			cloned.MinVersion = tls.VersionTLS12
		}
		options.TLSConfig = cloned
	}
	return &Client{
		opts:     options,
		idle:     make(chan *redisConn, options.PoolSize),
		slots:    make(chan struct{}, options.PoolSize),
		closedCh: make(chan struct{}),
	}, nil
}

// Options returns a copy of the normalized options.
func (c *Client) Options() Options {
	if c == nil {
		return Options{}
	}
	return c.opts
}

// Close closes all idle pooled connections. Future commands return ErrClosed.
func (c *Client) Close() error {
	if c == nil {
		return nil
	}
	if c.closed.Swap(true) {
		return nil
	}
	close(c.closedCh)
	c.drain()
	return nil
}

func (c *Client) drain() {
	for {
		select {
		case connection := <-c.idle:
			if connection != nil {
				_ = connection.close()
				<-c.slots
			}
		default:
			return
		}
	}
}

// Stats returns a snapshot of pool usage.
func (c *Client) Stats() Stats {
	if c == nil {
		return Stats{}
	}
	idle := len(c.idle)
	open := len(c.slots)
	inUse := open - idle
	if inUse < 0 {
		inUse = 0
	}
	return Stats{
		Addr:          c.opts.Addr,
		PoolSize:      cap(c.slots),
		Open:          open,
		Idle:          idle,
		InUse:         inUse,
		AcquireCount:  c.acquireCount.Load(),
		WaitCount:     c.waitCount.Load(),
		WaitDuration:  time.Duration(c.waitNanos.Load()),
		DialCount:     c.dialCount.Load(),
		CommandCount:  c.commandCount.Load(),
		PipelineCount: c.pipelineCount.Load(),
		ErrorCount:    c.errorCount.Load(),
	}
}

type redisConn struct {
	nc       net.Conn
	br       *bufio.Reader
	bw       *bufio.Writer
	broken   bool
	lastUsed time.Time
}

// idleCheckAfter is how long a pooled connection rests before it is probed
// again for having been closed by the server.
const idleCheckAfter = time.Second

// alive reports whether an idle connection is still usable. A server that
// restarted or timed the client out has closed it, so the probe reads EOF
// instead of timing out.
func (c *redisConn) alive() bool {
	if time.Since(c.lastUsed) < idleCheckAfter {
		return true
	}
	if c.br.Buffered() > 0 {
		return false
	}
	if err := c.nc.SetReadDeadline(time.Now().Add(time.Millisecond)); err != nil {
		return false
	}
	_, err := c.br.Peek(1)
	var timeout net.Error
	return errors.As(err, &timeout) && timeout.Timeout()
}

func (c *redisConn) close() error {
	if c == nil || c.nc == nil {
		return nil
	}
	c.broken = true
	return c.nc.Close()
}

// acquire returns a healthy connection, discarding pooled ones that the server
// has closed.
func (c *Client) acquire(ctx context.Context) (*redisConn, error) {
	for {
		connection, err := c.take(ctx)
		if err != nil || connection.lastUsed.IsZero() || connection.alive() {
			return connection, err
		}
		_ = connection.close()
		<-c.slots
	}
}

func (c *Client) take(ctx context.Context) (*redisConn, error) {
	if c == nil || c.closed.Load() {
		return nil, ErrClosed
	}
	start := time.Now()
	waited := false
	wait := func() {
		if !waited {
			waited = true
			c.waitCount.Add(1)
		}
	}
	finish := func(connection *redisConn, err error) (*redisConn, error) {
		c.acquireCount.Add(1)
		if waited {
			c.waitNanos.Add(time.Since(start).Nanoseconds())
		}
		if err != nil {
			c.errorCount.Add(1)
		}
		return connection, err
	}
	select {
	case connection := <-c.idle:
		if c.closed.Load() {
			_ = connection.close()
			<-c.slots
			return nil, ErrClosed
		}
		return finish(connection, nil)
	default:
	}
	select {
	case c.slots <- struct{}{}:
		if c.closed.Load() {
			<-c.slots
			return nil, ErrClosed
		}
		connection, err := c.dial(ctx)
		if err != nil {
			<-c.slots
			return finish(nil, err)
		}
		return finish(connection, nil)
	default:
	}
	wait()
	select {
	case connection := <-c.idle:
		if c.closed.Load() {
			_ = connection.close()
			<-c.slots
			return nil, ErrClosed
		}
		return finish(connection, nil)
	case c.slots <- struct{}{}:
		if c.closed.Load() {
			<-c.slots
			return nil, ErrClosed
		}
		connection, err := c.dial(ctx)
		if err != nil {
			<-c.slots
			return finish(nil, err)
		}
		return finish(connection, nil)
	case <-c.closedCh:
		return nil, ErrClosed
	case <-ctx.Done():
		c.errorCount.Add(1)
		c.waitNanos.Add(time.Since(start).Nanoseconds())
		return nil, ctx.Err()
	}
}

func (c *Client) release(connection *redisConn) {
	if connection == nil {
		return
	}
	if connection.broken || c.closed.Load() {
		_ = connection.close()
		<-c.slots
		return
	}
	connection.lastUsed = time.Now()
	select {
	case c.idle <- connection:
		// Close may have drained the pool before this connection arrived.
		if c.closed.Load() {
			c.drain()
		}
	default:
		_ = connection.close()
		<-c.slots
	}
}

func (c *Client) dial(ctx context.Context) (*redisConn, error) {
	dialCtx := ctx
	var cancel context.CancelFunc
	if c.opts.DialTimeout > 0 {
		if deadline, ok := ctx.Deadline(); !ok || time.Until(deadline) > c.opts.DialTimeout {
			dialCtx, cancel = context.WithTimeout(ctx, c.opts.DialTimeout)
			defer cancel()
		}
	}
	dial := c.opts.Dial
	if dial == nil {
		timeout := c.opts.DialTimeout
		if timeout < 0 {
			timeout = 0
		}
		dialer := &net.Dialer{Timeout: timeout, KeepAlive: 30 * time.Second}
		dial = dialer.DialContext
	}
	nc, err := dial(dialCtx, "tcp", c.opts.Addr)
	if err != nil {
		return nil, fmt.Errorf("redis: dial %s: %w", c.opts.Addr, err)
	}
	if c.opts.TLSConfig != nil {
		secured := tls.Client(nc, c.opts.TLSConfig.Clone())
		if err := secured.HandshakeContext(dialCtx); err != nil {
			_ = nc.Close()
			return nil, fmt.Errorf("redis: TLS handshake: %w", err)
		}
		nc = secured
	}
	connection := &redisConn{
		nc: nc,
		br: bufio.NewReaderSize(nc, 32*1024),
		bw: bufio.NewWriterSize(nc, 32*1024),
	}
	c.dialCount.Add(1)
	if err := connection.initialize(dialCtx, c.opts); err != nil {
		_ = connection.close()
		return nil, err
	}
	return connection, nil
}

func (rc *redisConn) initialize(ctx context.Context, opts Options) error {
	if opts.Username != "" || opts.Password != "" {
		var args []any
		if opts.Username != "" {
			args = []any{"AUTH", opts.Username, opts.Password}
		} else {
			args = []any{"AUTH", opts.Password}
		}
		if _, err := rc.execute(ctx, opts, args...); err != nil {
			return err
		}
	}
	if opts.DB != 0 {
		if _, err := rc.execute(ctx, opts, "SELECT", opts.DB); err != nil {
			return err
		}
	}
	if opts.ClientName != "" {
		if _, err := rc.execute(ctx, opts, "CLIENT", "SETNAME", opts.ClientName); err != nil {
			return err
		}
	}
	return nil
}

func commandDeadline(ctx context.Context, timeout time.Duration) time.Time {
	var deadline time.Time
	if value, ok := ctx.Deadline(); ok {
		deadline = value
	}
	if timeout > 0 {
		value := time.Now().Add(timeout)
		if deadline.IsZero() || value.Before(deadline) {
			deadline = value
		}
	}
	return deadline
}

func (rc *redisConn) write(ctx context.Context, opts Options, data []byte) error {
	if err := rc.nc.SetWriteDeadline(commandDeadline(ctx, opts.WriteTimeout)); err != nil {
		rc.broken = true
		return err
	}
	if _, err := rc.bw.Write(data); err != nil {
		rc.broken = true
		return err
	}
	if err := rc.bw.Flush(); err != nil {
		rc.broken = true
		return err
	}
	return nil
}

func (rc *redisConn) read(ctx context.Context, opts Options) (any, error) {
	if err := rc.nc.SetReadDeadline(commandDeadline(ctx, opts.ReadTimeout)); err != nil {
		rc.broken = true
		return nil, err
	}
	value, err := readValue(rc.br)
	if err != nil {
		rc.broken = true
		return nil, err
	}
	return value, nil
}

func (rc *redisConn) execute(ctx context.Context, opts Options, args ...any) (any, error) {
	var buffer bytes.Buffer
	if err := appendCommand(&buffer, args); err != nil {
		return nil, err
	}
	if err := rc.write(ctx, opts, buffer.Bytes()); err != nil {
		return nil, err
	}
	value, err := rc.read(ctx, opts)
	if err != nil {
		return nil, err
	}
	if protocolError, ok := value.(*Error); ok {
		return nil, protocolError
	}
	return value, nil
}

// Do sends one command and returns its decoded reply. Bulk strings are
// returned as []byte, simple strings as string, integers as int64, nil bulk
// values as nil and arrays as []any.
func (c *Client) Do(ctx context.Context, args ...any) (any, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if len(args) == 0 {
		return nil, errors.New("redis: empty command")
	}
	connection, err := c.acquire(ctx)
	if err != nil {
		return nil, err
	}
	c.commandCount.Add(1)
	value, err := connection.execute(ctx, c.opts, args...)
	if err != nil {
		_, isRedisError := err.(*Error)
		if !isRedisError {
			c.errorCount.Add(1)
		}
		c.release(connection)
		return nil, err
	}
	c.release(connection)
	return value, nil
}

// Ping verifies connectivity.
func (c *Client) Ping(ctx context.Context) error {
	reply, err := c.Do(ctx, "PING")
	if err != nil {
		return err
	}
	text, ok := reply.(string)
	if !ok || !strings.EqualFold(text, "PONG") {
		return fmt.Errorf("redis: unexpected PING reply %v", reply)
	}
	return nil
}

// Scan performs one SCAN iteration. cursor starts at 0 and returns the next
// cursor; callers loop until it is 0 again.
func (c *Client) Scan(ctx context.Context, cursor uint64, match string, count int) (uint64, []string, error) {
	args := []any{"SCAN", strconv.FormatUint(cursor, 10)}
	if match != "" {
		args = append(args, "MATCH", match)
	}
	if count > 0 {
		args = append(args, "COUNT", count)
	}
	reply, err := c.Do(ctx, args...)
	if err != nil {
		return 0, nil, err
	}
	parts, ok := reply.([]any)
	if !ok || len(parts) != 2 {
		return 0, nil, fmt.Errorf("redis: unexpected SCAN reply %T", reply)
	}
	nextText, err := replyText(parts[0])
	if err != nil {
		return 0, nil, err
	}
	next, err := strconv.ParseUint(nextText, 10, 64)
	if err != nil {
		return 0, nil, fmt.Errorf("redis: invalid SCAN cursor %q", nextText)
	}
	rawKeys, ok := parts[1].([]any)
	if !ok {
		return 0, nil, fmt.Errorf("redis: unexpected SCAN keys reply %T", parts[1])
	}
	keys := make([]string, 0, len(rawKeys))
	for _, raw := range rawKeys {
		key, err := replyText(raw)
		if err != nil {
			return 0, nil, err
		}
		keys = append(keys, key)
	}
	return next, keys, nil
}

func replyText(value any) (string, error) {
	switch typed := value.(type) {
	case string:
		return typed, nil
	case []byte:
		return string(typed), nil
	case nil:
		return "", nil
	default:
		return "", fmt.Errorf("redis: expected string reply, got %T", value)
	}
}

// Reply is one pipeline reply. Err is set for Redis error replies; transport
// failures are returned by Pipeline.Exec as the second return value.
type Reply struct {
	Value any
	Err   error
}

// Pipeline batches commands into one network write/read round trip.
type Pipeline struct {
	client *Client
	buffer bytes.Buffer
	count  int
	err    error
}

// Pipeline creates an empty pipeline.
func (c *Client) Pipeline() *Pipeline {
	return &Pipeline{client: c}
}

// Do queues a command. Errors are deferred to Exec.
func (p *Pipeline) Do(args ...any) *Pipeline {
	if p.err != nil {
		return p
	}
	if len(args) == 0 {
		p.err = errors.New("redis: empty command")
		return p
	}
	if err := appendCommand(&p.buffer, args); err != nil {
		p.err = err
		return p
	}
	p.count++
	return p
}

// Exec writes queued commands and reads their replies in order.
func (p *Pipeline) Exec(ctx context.Context) ([]Reply, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if p.client == nil {
		return nil, ErrClosed
	}
	if p.err != nil {
		return nil, p.err
	}
	if p.count == 0 {
		return nil, nil
	}
	connection, err := p.client.acquire(ctx)
	if err != nil {
		return nil, err
	}
	p.client.pipelineCount.Add(1)
	if err := connection.write(ctx, p.client.opts, p.buffer.Bytes()); err != nil {
		p.client.errorCount.Add(1)
		p.client.release(connection)
		return nil, err
	}
	replies := make([]Reply, p.count)
	for i := range replies {
		value, err := connection.read(ctx, p.client.opts)
		if err != nil {
			p.client.errorCount.Add(1)
			p.client.release(connection)
			return nil, err
		}
		if protocolError, ok := value.(*Error); ok {
			replies[i] = Reply{Err: protocolError}
		} else {
			replies[i] = Reply{Value: value}
		}
	}
	p.client.commandCount.Add(int64(p.count))
	p.client.release(connection)
	p.count = 0
	p.buffer.Reset()
	return replies, nil
}

// Script is a Redis Lua script cached by SHA1 with EVALSHA/EVAL fallback.
type Script struct {
	Source string
	sha    string
}

// NewScript hashes source and returns a reusable script.
func NewScript(source string) *Script {
	sum := sha1.Sum([]byte(source))
	return &Script{Source: source, sha: hex.EncodeToString(sum[:])}
}

// Run executes the script with keys and args.
func (s *Script) Run(ctx context.Context, client *Client, keys []string, args ...any) (any, error) {
	if s == nil {
		return nil, errors.New("redis: nil script")
	}
	command := make([]any, 0, 3+len(keys)+len(args))
	command = append(command, "EVALSHA", s.sha, len(keys))
	for _, key := range keys {
		command = append(command, key)
	}
	command = append(command, args...)
	reply, err := client.Do(ctx, command...)
	if err != nil && strings.Contains(err.Error(), "NOSCRIPT") {
		command[0] = "EVAL"
		command[1] = s.Source
		return client.Do(ctx, command...)
	}
	return reply, err
}

var (
	unlockScript = NewScript(`if redis.call("get", KEYS[1]) == ARGV[1] then
  return redis.call("del", KEYS[1])
end
return 0`)
	extendScript = NewScript(`if redis.call("get", KEYS[1]) == ARGV[1] then
  return redis.call("pexpire", KEYS[1], ARGV[2])
end
return 0`)
	windowScript = NewScript(`local current = redis.call("incrby", KEYS[1], ARGV[1])
if redis.call("pttl", KEYS[1]) < 0 then
  redis.call("pexpire", KEYS[1], ARGV[2])
end
return current`)
)

// Lock is a token-owned Redis lock with an expiry.
type Lock struct {
	client *Client
	key    string
	token  string

	mu   sync.Mutex
	ttl  time.Duration
	held bool
}

// TryLock attempts to acquire key with SET NX PX. ttl defaults to 30 seconds.
// Unlock and Extend compare the stored token atomically before changing key.
func (c *Client) TryLock(ctx context.Context, key string, ttl time.Duration) (*Lock, bool, error) {
	if strings.TrimSpace(key) == "" {
		return nil, false, errors.New("redis: lock key is empty")
	}
	if ttl <= 0 {
		ttl = 30 * time.Second
	}
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return nil, false, err
	}
	token := hex.EncodeToString(raw[:])
	reply, err := c.Do(ctx, "SET", key, token, "NX", "PX", ttl.Milliseconds())
	if err != nil {
		return nil, false, err
	}
	if reply == nil {
		return nil, false, nil
	}
	if text, ok := reply.(string); !ok || text != "OK" {
		return nil, false, fmt.Errorf("redis: unexpected SET NX reply %v", reply)
	}
	lock := &Lock{client: c, key: key, token: token, ttl: ttl, held: true}
	return lock, true, nil
}

// Unlock releases the lock only if this instance still owns the token. It is
// idempotent after a successful release and can be retried after an error.
func (l *Lock) Unlock(ctx context.Context) (bool, error) {
	if l == nil || l.client == nil {
		return false, nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.held {
		return false, nil
	}
	reply, err := unlockScript.Run(ctx, l.client, []string{l.key}, l.token)
	if err != nil {
		return false, err
	}
	// A zero count means the lock expired or has a new owner: nothing is left
	// to release either way.
	l.held = false
	count, _ := reply.(int64)
	return count > 0, nil
}

// Extend renews the lock expiry if this instance still owns it.
func (l *Lock) Extend(ctx context.Context, ttl time.Duration) (bool, error) {
	if l == nil || l.client == nil {
		return false, nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if ttl <= 0 {
		ttl = l.ttl
	}
	reply, err := extendScript.Run(ctx, l.client, []string{l.key}, l.token, ttl.Milliseconds())
	if err != nil {
		return false, err
	}
	count, _ := reply.(int64)
	if count > 0 {
		l.ttl = ttl
		return true, nil
	}
	return false, nil
}

// Key returns the Redis key protected by the lock.
func (l *Lock) Key() string {
	if l == nil {
		return ""
	}
	return l.key
}

// IncrementWindow atomically increments key and applies ttl milliseconds when
// the key has no expiry yet. It is used by cache.RedisCache's atomic window
// counter.
func (c *Client) IncrementWindow(ctx context.Context, key string, delta int64, ttl time.Duration) (int64, error) {
	ms := ttl.Milliseconds()
	if ms <= 0 {
		ms = 1
	}
	reply, err := windowScript.Run(ctx, c, []string{key}, delta, ms)
	if err != nil {
		return 0, err
	}
	value, ok := reply.(int64)
	if !ok {
		text, textErr := replyText(reply)
		if textErr != nil {
			return 0, fmt.Errorf("redis: unexpected window counter reply %T", reply)
		}
		parsed, parseErr := strconv.ParseInt(text, 10, 64)
		if parseErr != nil {
			return 0, fmt.Errorf("redis: unexpected window counter reply %q", text)
		}
		value = parsed
	}
	return value, nil
}
