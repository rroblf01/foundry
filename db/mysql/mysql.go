// Package mysql implements a small MySQL/MariaDB wire-protocol client that
// satisfies db.DB. It supports the text protocol, mysql_native_password and
// connection pooling, with no external dependencies.
package mysql

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/binary"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/rroblf01/foundry/v3/db"
	"github.com/rroblf01/foundry/v3/errs"
)

// Config describes a MySQL/MariaDB connection.
type Config struct {
	Host            string
	Port            int
	User            string
	Password        string
	Database        string
	Charset         string
	DialTimeout     time.Duration
	ReadTimeout     time.Duration
	WriteTimeout    time.Duration
	MaxOpenConns    int
	MaxIdleConns    int
	ConnMaxLifetime time.Duration

	// TLSMode controls transport encryption: "disable" (default), "prefer",
	// "require"/"skip-verify", "verify-ca" or "verify-full"/"true". A custom
	// TLSConfig overrides TLSMode and enables TLS.
	TLSMode string
	// TLSConfig overrides the generated TLS configuration.
	TLSConfig *tls.Config
	// ServerName overrides the hostname used for certificate verification.
	ServerName string
	// PublicKey skips requesting the server RSA key for caching_sha2_password
	// full authentication. It is ignored for mysql_native_password.
	PublicKey *rsa.PublicKey
}

// Dialect implements db.Dialect for MySQL.
type Dialect struct{}

func (Dialect) Name() string                  { return "mysql" }
func (Dialect) Placeholder(int) string        { return "?" }
func (Dialect) QuoteIdent(name string) string { return "`" + strings.ReplaceAll(name, "`", "``") + "`" }
func (Dialect) SupportsReturning() bool       { return false }
func (Dialect) LikeOperator(insensitive bool) string {
	if insensitive {
		return "LIKE"
	}
	return "LIKE BINARY"
}

// Pool is a concurrency-safe connection pool.
type Pool struct {
	cfg     Config
	mu      sync.Mutex
	cond    *sync.Cond
	idle    []*conn
	open    int
	closed  bool
	dialect Dialect
}

// Stats is a snapshot of MySQL pool usage.
type Stats struct {
	MaxOpenConns int `json:"maxOpen"`
	Open         int `json:"open"`
	Idle         int `json:"idle"`
	InUse        int `json:"inUse"`
}

// Stats returns a snapshot of pool usage.
func (p *Pool) Stats() Stats {
	p.mu.Lock()
	defer p.mu.Unlock()
	idle := len(p.idle)
	inUse := p.open - idle
	if inUse < 0 {
		inUse = 0
	}
	return Stats{MaxOpenConns: p.cfg.MaxOpenConns, Open: p.open, Idle: idle, InUse: inUse}
}

// Open connects to a MySQL server and returns a pool.
func Open(ctx context.Context, cfg Config) (*Pool, error) {
	if cfg.Host == "" {
		cfg.Host = "127.0.0.1"
	}
	if cfg.Port == 0 {
		cfg.Port = 3306
	}
	if cfg.User == "" {
		return nil, errs.ImproperlyConfigured("mysql: User is required")
	}
	if cfg.MaxOpenConns == 0 {
		cfg.MaxOpenConns = 10
	}
	if cfg.MaxIdleConns == 0 {
		cfg.MaxIdleConns = 5
	}
	if cfg.MaxIdleConns > cfg.MaxOpenConns {
		cfg.MaxIdleConns = cfg.MaxOpenConns
	}
	pool := &Pool{cfg: cfg}
	pool.cond = sync.NewCond(&pool.mu)
	connection, err := pool.dial(ctx)
	if err != nil {
		return nil, err
	}
	pool.mu.Lock()
	pool.idle = append(pool.idle, connection)
	pool.open = 1
	pool.mu.Unlock()
	return pool, nil
}

// OpenDSN opens a pool from mysql://user:password@host:port/database.
func OpenDSN(ctx context.Context, dsn string) (*Pool, error) {
	parsed, err := url.Parse(dsn)
	if err != nil {
		return nil, fmt.Errorf("mysql: invalid DSN: %w", err)
	}
	if parsed.Scheme != "mysql" && parsed.Scheme != "mariadb" {
		return nil, fmt.Errorf("mysql: unsupported DSN scheme %q", parsed.Scheme)
	}
	cfg := Config{Host: parsed.Hostname(), Database: strings.TrimPrefix(parsed.Path, "/")}
	if parsed.Port() != "" {
		cfg.Port, err = strconv.Atoi(parsed.Port())
		if err != nil {
			return nil, fmt.Errorf("mysql: invalid port: %w", err)
		}
	}
	if parsed.User != nil {
		cfg.User = parsed.User.Username()
		cfg.Password, _ = parsed.User.Password()
	}
	query := parsed.Query()
	if query.Get("charset") != "" {
		cfg.Charset = query.Get("charset")
	}
	if tlsMode := query.Get("tls"); tlsMode != "" {
		cfg.TLSMode = tlsMode
	}
	if serverName := query.Get("servername"); serverName != "" {
		cfg.ServerName = serverName
	}
	return Open(ctx, cfg)
}

// Dialect implements db.DB.
func (p *Pool) Dialect() db.Dialect { return p.dialect }

// Ping checks the connection.
func (p *Pool) Ping(ctx context.Context) error {
	connection, err := p.get(ctx)
	if err != nil {
		return err
	}
	err = connection.ping()
	p.put(connection, err)
	return err
}

// Close closes idle connections and marks the pool closed.
func (p *Pool) Close() error {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return nil
	}
	p.closed = true
	idle := p.idle
	p.idle = nil
	p.open -= len(idle)
	if p.cond != nil {
		p.cond.Broadcast()
	}
	p.mu.Unlock()
	for _, connection := range idle {
		_ = connection.Close()
	}
	return nil
}

// Query runs a statement returning rows. Callers must Close the rows to return
// the connection to the pool.
func (p *Pool) Query(ctx context.Context, statement string, args ...any) (db.Rows, error) {
	connection, err := p.get(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := connection.query(ctx, interpolate(statement, args...))
	if err != nil {
		p.put(connection, err)
		return nil, err
	}
	rows.pool = p
	return rows, nil
}

// Exec runs a statement without rows.
func (p *Pool) Exec(ctx context.Context, statement string, args ...any) (db.Result, error) {
	connection, err := p.get(ctx)
	if err != nil {
		return db.Result{}, err
	}
	result, err := connection.exec(ctx, interpolate(statement, args...))
	p.put(connection, err)
	return result, err
}

// Begin starts a transaction.
func (p *Pool) Begin(ctx context.Context) (db.Tx, error) {
	connection, err := p.get(ctx)
	if err != nil {
		return nil, err
	}
	if _, err := connection.exec(ctx, "BEGIN"); err != nil {
		p.put(connection, err)
		return nil, err
	}
	return &Tx{pool: p, conn: connection}, nil
}

func (p *Pool) get(ctx context.Context) (*conn, error) {
	p.mu.Lock()
	if p.cond == nil {
		p.cond = sync.NewCond(&p.mu)
	}
	for !p.closed && len(p.idle) == 0 && p.open >= p.cfg.MaxOpenConns {
		if err := ctx.Err(); err != nil {
			p.mu.Unlock()
			return nil, err
		}
		p.cond.Wait()
	}
	if p.closed {
		p.mu.Unlock()
		return nil, errors.New("mysql: pool is closed")
	}
	if len(p.idle) > 0 {
		connection := p.idle[len(p.idle)-1]
		p.idle = p.idle[:len(p.idle)-1]
		expired := p.cfg.ConnMaxLifetime > 0 && time.Since(connection.created) > p.cfg.ConnMaxLifetime
		if expired {
			p.open--
			p.mu.Unlock()
			_ = connection.Close()
			return p.get(ctx)
		}
		p.mu.Unlock()
		return connection, nil
	}
	p.open++
	p.mu.Unlock()
	connection, err := p.dial(ctx)
	if err != nil {
		p.mu.Lock()
		p.open--
		p.mu.Unlock()
		return nil, err
	}
	return connection, nil
}

func (p *Pool) put(connection *conn, err error) {
	if connection == nil {
		return
	}
	p.mu.Lock()
	if err != nil || p.closed || len(p.idle) >= p.cfg.MaxIdleConns {
		p.open--
		p.mu.Unlock()
		_ = connection.Close()
		return
	}
	p.idle = append(p.idle, connection)
	if p.cond != nil {
		p.cond.Signal()
	}
	p.mu.Unlock()
}

func (p *Pool) dial(ctx context.Context) (*conn, error) {
	dialer := net.Dialer{Timeout: p.cfg.DialTimeout}
	if dialer.Timeout == 0 {
		dialer.Timeout = 5 * time.Second
	}
	address := net.JoinHostPort(p.cfg.Host, strconv.Itoa(p.cfg.Port))
	raw, err := dialer.DialContext(ctx, "tcp", address)
	if err != nil {
		return nil, err
	}
	if p.cfg.ReadTimeout > 0 {
		_ = raw.SetReadDeadline(time.Now().Add(p.cfg.ReadTimeout))
	}
	if p.cfg.WriteTimeout > 0 {
		_ = raw.SetWriteDeadline(time.Now().Add(p.cfg.WriteTimeout))
	}
	connection := &conn{Conn: raw, br: bufio.NewReader(raw), cfg: p.cfg, created: time.Now()}
	if err := connection.handshake(ctx); err != nil {
		raw.Close()
		return nil, err
	}
	return connection, nil
}

// Tx is a MySQL transaction.
type Tx struct {
	pool *Pool
	conn *conn
	done bool
}

func (t *Tx) Query(ctx context.Context, statement string, args ...any) (db.Rows, error) {
	if t.done {
		return nil, errors.New("mysql: transaction already finished")
	}
	return t.conn.query(ctx, interpolate(statement, args...))
}

func (t *Tx) Exec(ctx context.Context, statement string, args ...any) (db.Result, error) {
	if t.done {
		return db.Result{}, errors.New("mysql: transaction already finished")
	}
	return t.conn.exec(ctx, interpolate(statement, args...))
}

func (t *Tx) Commit(ctx context.Context) error {
	if t.done {
		return errors.New("mysql: transaction already finished")
	}
	t.done = true
	_, err := t.conn.exec(ctx, "COMMIT")
	t.pool.put(t.conn, err)
	return err
}

func (t *Tx) Rollback(ctx context.Context) error {
	if t.done {
		return nil
	}
	t.done = true
	_, err := t.conn.exec(ctx, "ROLLBACK")
	t.pool.put(t.conn, err)
	return err
}

func (t *Tx) Dialect() db.Dialect { return t.pool.dialect }

type conn struct {
	net.Conn
	br      *bufio.Reader
	cfg     Config
	seq     uint8
	created time.Time
	secure  bool
}

const (
	clientLongPassword     = 0x00000001
	clientFoundRows        = 0x00000002
	clientSSL              = 0x00000800
	clientLongFlag         = 0x00000004
	clientConnectWithDB    = 0x00000008
	clientProtocol41       = 0x00000200
	clientTransactions     = 0x00002000
	clientSecureConnection = 0x00008000
	clientMultiResults     = 0x00020000
	clientPluginAuth       = 0x00080000
)

func (c *conn) handshake(ctx context.Context) error {
	payload, _, err := c.readPacket()
	if err != nil {
		return err
	}
	if len(payload) == 0 {
		return errors.New("mysql: empty handshake")
	}
	if payload[0] == 0xff {
		return parseError(payload)
	}
	handshake, err := parseHandshake(payload)
	if err != nil {
		return err
	}
	tlsConfig, useTLS, err := c.resolveTLS(handshake.capabilities)
	if err != nil {
		return err
	}
	// Report matched rather than changed rows, as PostgreSQL and SQLite do (and
	// Django asks MySQL to): saving an unchanged object is not a missing one.
	capabilities := uint32(clientLongPassword | clientFoundRows | clientLongFlag | clientProtocol41 | clientTransactions |
		clientSecureConnection | clientMultiResults | clientPluginAuth)
	if c.cfg.Database != "" {
		capabilities |= clientConnectWithDB
	}
	if useTLS {
		capabilities |= clientSSL
	}
	capabilities &= handshake.capabilities | clientProtocol41
	if useTLS && capabilities&clientSSL == 0 {
		return errors.New("mysql: server does not support the requested TLS mode")
	}
	plugin := handshake.plugin
	if plugin == "" {
		plugin = "mysql_native_password"
	}
	salt := handshake.salt
	auth, err := authResponse(plugin, c.cfg.Password, salt)
	if err != nil {
		return err
	}
	charset := byte(45)
	if useTLS {
		ssl := make([]byte, 0, 32)
		ssl = appendUint32(ssl, capabilities)
		ssl = append(ssl, 0, 0, 0, 0)
		ssl = append(ssl, charset)
		ssl = append(ssl, make([]byte, 23)...)
		if err := c.writePacket(ssl); err != nil {
			return err
		}
		tlsConn := tls.Client(c.Conn, tlsConfig)
		if err := tlsConn.HandshakeContext(ctx); err != nil {
			return fmt.Errorf("mysql: TLS handshake: %w", err)
		}
		c.Conn = tlsConn
		c.br = bufio.NewReader(tlsConn)
		c.secure = true
	}
	response := make([]byte, 0, 128)
	response = appendUint32(response, capabilities)
	response = append(response, 0, 0, 0, 0) // max packet size
	response = append(response, charset)
	response = append(response, make([]byte, 23)...)
	response = append(response, c.cfg.User...)
	response = append(response, 0)
	response = append(response, byte(len(auth)))
	response = append(response, auth...)
	if c.cfg.Database != "" {
		response = append(response, c.cfg.Database...)
		response = append(response, 0)
	}
	response = append(response, plugin...)
	response = append(response, 0)
	if err := c.writePacket(response); err != nil {
		return err
	}
	for {
		reply, _, err := c.readPacket()
		if err != nil {
			return err
		}
		if len(reply) == 0 {
			return errors.New("mysql: empty authentication response")
		}
		switch reply[0] {
		case 0x00:
			return nil
		case 0xff:
			return parseError(reply)
		case 0xfe:
			// AuthSwitchRequest: plugin name NUL, plugin data.
			rest := reply[1:]
			index := strings.IndexByte(string(rest), 0)
			if index < 0 {
				return errors.New("mysql: malformed auth switch request")
			}
			plugin = string(rest[:index])
			salt = trimAuthSalt(rest[index+1:])
			auth, err = authResponse(plugin, c.cfg.Password, salt)
			if err != nil {
				return err
			}
			if err := c.writePacket(auth); err != nil {
				return err
			}
		case 0x01:
			if len(reply) < 2 {
				return errors.New("mysql: malformed authentication continuation")
			}
			if !strings.EqualFold(plugin, "caching_sha2_password") {
				return fmt.Errorf("mysql: unexpected authentication continuation for %s", plugin)
			}
			switch reply[1] {
			case 3: // fast authentication succeeded
				continue
			case 4: // full authentication required
				if err := c.sendCachingSha2Password(salt); err != nil {
					return err
				}
				continue
			default:
				return fmt.Errorf("mysql: unsupported caching_sha2_password state 0x%02x", reply[1])
			}
		default:
			return fmt.Errorf("mysql: unexpected authentication packet 0x%02x", reply[0])
		}
	}
}

type handshakePacket struct {
	capabilities uint32
	salt         []byte
	plugin       string
}

func parseHandshake(payload []byte) (handshakePacket, error) {
	if len(payload) < 1+1+4+8+1+2+1+2+2+1+10 {
		return handshakePacket{}, errors.New("mysql: short handshake packet")
	}
	index := 0
	index++ // protocol version
	end := strings.IndexByte(string(payload[index:]), 0)
	if end < 0 {
		return handshakePacket{}, errors.New("mysql: malformed handshake version")
	}
	index += end + 1
	index += 4 // connection id
	salt := append([]byte(nil), payload[index:index+8]...)
	index += 8
	index++ // filler
	capabilities := uint32(binary.LittleEndian.Uint16(payload[index : index+2]))
	index += 2
	index++    // charset
	index += 2 // status
	capabilities |= uint32(binary.LittleEndian.Uint16(payload[index:index+2])) << 16
	index += 2
	authLength := 0
	if index < len(payload) {
		authLength = int(payload[index])
	}
	index++
	index += 10 // reserved
	if index >= len(payload) {
		return handshakePacket{capabilities: capabilities, salt: salt}, nil
	}
	second := authLength - 8
	if second < 13 {
		second = 13
	}
	if index+second > len(payload) {
		second = len(payload) - index
	}
	salt = append(salt, payload[index:index+second]...)
	index += second
	plugin := ""
	if index < len(payload) {
		if end := strings.IndexByte(string(payload[index:]), 0); end >= 0 {
			plugin = string(payload[index : index+end])
		} else {
			plugin = string(payload[index:])
		}
	}
	return handshakePacket{capabilities: capabilities, salt: trimAuthSalt(salt), plugin: plugin}, nil
}

func trimAuthSalt(salt []byte) []byte {
	for len(salt) > 0 && (salt[len(salt)-1] == 0 || salt[len(salt)-1] == ' ') {
		salt = salt[:len(salt)-1]
	}
	return salt
}

func authResponse(plugin, password string, salt []byte) ([]byte, error) {
	switch strings.ToLower(plugin) {
	case "", "mysql_native_password":
		if password == "" {
			return nil, nil
		}
		first := sha1.Sum([]byte(password))
		second := sha1.Sum(first[:])
		hash := sha1.New()
		_, _ = hash.Write(salt)
		_, _ = hash.Write(second[:])
		third := hash.Sum(nil)
		response := make([]byte, len(first))
		for i := range first {
			response[i] = first[i] ^ third[i]
		}
		return response, nil
	case "caching_sha2_password":
		if password == "" {
			return nil, nil
		}
		first := sha256.Sum256([]byte(password))
		second := sha256.Sum256(first[:])
		hash := sha256.New()
		_, _ = hash.Write(second[:])
		_, _ = hash.Write(salt)
		third := hash.Sum(nil)
		response := make([]byte, len(first))
		for i := range first {
			response[i] = first[i] ^ third[i]
		}
		return response, nil
	default:
		return nil, fmt.Errorf("mysql: unsupported authentication plugin %q", plugin)
	}
}

func (c *conn) ping() error {
	if err := c.sendCommand(0x0e, nil); err != nil {
		return err
	}
	reply, _, err := c.readPacket()
	if err != nil {
		return err
	}
	if len(reply) > 0 && reply[0] == 0xff {
		return parseError(reply)
	}
	return nil
}

func (c *conn) query(ctx context.Context, statement string) (*rows, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := c.sendCommand(0x03, []byte(statement)); err != nil {
		return nil, err
	}
	first, _, err := c.readPacket()
	if err != nil {
		return nil, err
	}
	if len(first) == 0 {
		return nil, errors.New("mysql: empty query response")
	}
	if first[0] == 0xff {
		return nil, parseError(first)
	}
	if first[0] == 0x00 {
		return &rows{conn: c, columns: nil}, nil
	}
	count, _, err := readLengthEncoded(first, 0)
	if err != nil {
		return nil, err
	}
	columnCount := int(count)
	columns := make([]string, columnCount)
	kinds := make([]columnKind, columnCount)
	for i := 0; i < columnCount; i++ {
		packet, _, err := c.readPacket()
		if err != nil {
			return nil, err
		}
		name, err := parseColumnName(packet)
		if err != nil {
			return nil, err
		}
		columns[i] = name
		kinds[i] = parseColumnKind(packet)
	}
	if packet, _, err := c.readPacket(); err != nil {
		return nil, err
	} else if len(packet) > 0 && packet[0] == 0xff {
		return nil, parseError(packet)
	}
	return &rows{conn: c, columns: columns, kinds: kinds, columnCount: columnCount}, nil
}

func (c *conn) exec(ctx context.Context, statement string) (db.Result, error) {
	if err := ctx.Err(); err != nil {
		return db.Result{}, err
	}
	if err := c.sendCommand(0x03, []byte(statement)); err != nil {
		return db.Result{}, err
	}
	reply, _, err := c.readPacket()
	if err != nil {
		return db.Result{}, err
	}
	if len(reply) == 0 {
		return db.Result{}, errors.New("mysql: empty exec response")
	}
	if reply[0] == 0xff {
		return db.Result{}, parseError(reply)
	}
	if reply[0] == 0x00 {
		return parseOK(reply)
	}
	// A result set returned by the statement: drain it.
	columnCount := 0
	if count, _, err := readLengthEncoded(reply, 0); err == nil {
		columnCount = int(count)
	}
	for i := 0; i < columnCount; i++ {
		if _, _, err := c.readPacket(); err != nil {
			return db.Result{}, err
		}
	}
	if _, _, err := c.readPacket(); err != nil {
		return db.Result{}, err
	}
	for {
		packet, _, err := c.readPacket()
		if err != nil {
			return db.Result{}, err
		}
		if isEOFPacket(packet) {
			break
		}
	}
	return db.Result{}, nil
}

func (c *conn) sendCommand(command byte, payload []byte) error {
	c.seq = 0
	packet := append([]byte{command}, payload...)
	return c.writePacket(packet)
}

func (c *conn) readPacket() ([]byte, uint8, error) {
	var header [4]byte
	if _, err := io.ReadFull(c.br, header[:]); err != nil {
		return nil, 0, err
	}
	length := int(header[0]) | int(header[1])<<8 | int(header[2])<<16
	sequence := header[3]
	payload := make([]byte, length)
	if _, err := io.ReadFull(c.br, payload); err != nil {
		return nil, 0, err
	}
	c.seq = sequence + 1
	return payload, sequence, nil
}

func (c *conn) writePacket(payload []byte) error {
	header := []byte{byte(len(payload)), byte(len(payload) >> 8), byte(len(payload) >> 16), c.seq}
	if _, err := c.Write(header); err != nil {
		return err
	}
	if _, err := c.Write(payload); err != nil {
		return err
	}
	c.seq++
	return nil
}

type rows struct {
	conn        *conn
	pool        *Pool
	columns     []string
	kinds       []columnKind
	columnCount int
	values      []any
	done        bool
	err         error
}

func (r *rows) Columns() []string { return append([]string(nil), r.columns...) }

func (r *rows) Next() bool {
	if r.done || r.conn == nil || r.columnCount == 0 {
		return false
	}
	packet, _, err := r.conn.readPacket()
	if err != nil {
		r.err = err
		r.done = true
		return false
	}
	if isEOFPacket(packet) {
		r.done = true
		return false
	}
	if len(packet) > 0 && packet[0] == 0xff {
		r.err = parseError(packet)
		r.done = true
		return false
	}
	values := make([]any, 0, r.columnCount)
	index := 0
	for i := 0; i < r.columnCount; i++ {
		if index >= len(packet) {
			r.err = errors.New("mysql: truncated row packet")
			r.done = true
			return false
		}
		if packet[index] == 0xfb {
			values = append(values, nil)
			index++
			continue
		}
		length, next, err := readLengthEncoded(packet, index)
		if err != nil {
			r.err = err
			r.done = true
			return false
		}
		index = next
		if index+int(length) > len(packet) {
			r.err = errors.New("mysql: truncated row value")
			r.done = true
			return false
		}
		value := append([]byte(nil), packet[index:index+int(length)]...)
		var kind columnKind
		if i < len(r.kinds) {
			kind = r.kinds[i]
		}
		values = append(values, kind.decode(value))
		index += int(length)
	}
	r.values = values
	return true
}

func (r *rows) Scan(dest ...any) error {
	if r.values == nil {
		return errors.New("mysql: Scan called without Next")
	}
	return db.Assign(dest, r.values)
}

func (r *rows) Err() error { return r.err }

func (r *rows) Close() error {
	if r.conn != nil {
		if !r.done && r.columnCount > 0 {
			for {
				packet, _, err := r.conn.readPacket()
				if err != nil {
					break
				}
				if isEOFPacket(packet) {
					break
				}
			}
		}
		if r.pool != nil {
			r.pool.put(r.conn, r.err)
		}
		r.conn = nil
	}
	return nil
}

func isEOFPacket(packet []byte) bool {
	return len(packet) > 0 && len(packet) < 9 && packet[0] == 0xfe
}

func readLengthEncoded(packet []byte, index int) (uint64, int, error) {
	if index >= len(packet) {
		return 0, index, errors.New("mysql: truncated length-encoded value")
	}
	first := packet[index]
	index++
	switch first {
	case 0xfb:
		return 0, index, errors.New("mysql: NULL length-encoded value")
	case 0xfc:
		if index+2 > len(packet) {
			return 0, index, errors.New("mysql: truncated length-encoded value")
		}
		return uint64(binary.LittleEndian.Uint16(packet[index:])), index + 2, nil
	case 0xfd:
		if index+3 > len(packet) {
			return 0, index, errors.New("mysql: truncated length-encoded value")
		}
		value := uint64(packet[index]) | uint64(packet[index+1])<<8 | uint64(packet[index+2])<<16
		return value, index + 3, nil
	case 0xfe:
		if index+8 > len(packet) {
			return 0, index, errors.New("mysql: truncated length-encoded value")
		}
		return binary.LittleEndian.Uint64(packet[index:]), index + 8, nil
	default:
		return uint64(first), index, nil
	}
}

// columnKind says which Go type the text of a column stands for, so that
// untyped scans return the same types as the other backends.
type columnKind uint8

const (
	kindBytes columnKind = iota
	kindInt
	kindFloat
	kindTime
	kindString
)

// binaryCharset marks columns that hold bytes rather than text.
const binaryCharset = 63

// parseColumnKind reads the fixed fields that follow the six strings of a
// column definition. A packet it cannot read leaves the value as bytes.
func parseColumnKind(packet []byte) columnKind {
	index := 0
	for i := 0; i < 6; i++ {
		length, next, err := readLengthEncoded(packet, index)
		if err != nil {
			return kindBytes
		}
		index = next + int(length)
	}
	// One length byte, then charset (2), display length (4) and type (1).
	if index+8 > len(packet) {
		return kindBytes
	}
	charset := binary.LittleEndian.Uint16(packet[index+1:])
	switch packet[index+7] {
	case 1, 2, 3, 8, 9, 13: // TINY, SHORT, LONG, LONGLONG, INT24, YEAR
		return kindInt
	case 4, 5: // FLOAT, DOUBLE
		return kindFloat
	case 7, 10, 12: // TIMESTAMP, DATE, DATETIME
		return kindTime
	case 0, 245, 246: // DECIMAL, JSON
		return kindString
	}
	if charset != binaryCharset {
		return kindString
	}
	return kindBytes
}

// decode converts the text of a value, keeping it when it does not parse, as
// with zero dates.
func (k columnKind) decode(value []byte) any {
	switch k {
	case kindInt:
		if number, err := strconv.ParseInt(string(value), 10, 64); err == nil {
			return number
		}
		if number, err := strconv.ParseUint(string(value), 10, 64); err == nil {
			return number
		}
	case kindFloat:
		if number, err := strconv.ParseFloat(string(value), 64); err == nil {
			return number
		}
	case kindTime:
		if moment, err := db.ParseTime(string(value)); err == nil {
			return moment
		}
	case kindString:
	default:
		return value
	}
	return string(value)
}

func parseColumnName(packet []byte) (string, error) {
	index := 0
	var name string
	for i := 0; i < 6; i++ {
		length, next, err := readLengthEncoded(packet, index)
		if err != nil {
			return "", err
		}
		index = next
		if index+int(length) > len(packet) {
			return "", errors.New("mysql: truncated column definition")
		}
		if i == 4 {
			name = string(packet[index : index+int(length)])
		}
		index += int(length)
	}
	return name, nil
}

func parseOK(packet []byte) (db.Result, error) {
	index := 1
	affected, index, err := readLengthEncoded(packet, index)
	if err != nil {
		return db.Result{}, err
	}
	lastID, _, err := readLengthEncoded(packet, index)
	if err != nil {
		return db.Result{}, err
	}
	return db.Result{RowsAffected: int64(affected), LastInsertID: int64(lastID)}, nil
}

func parseError(packet []byte) error {
	if len(packet) < 3 {
		return errors.New("mysql: malformed error packet")
	}
	code := binary.LittleEndian.Uint16(packet[1:3])
	index := 3
	sqlState := ""
	if index < len(packet) && packet[index] == '#' && index+6 <= len(packet) {
		sqlState = string(packet[index+1 : index+6])
		index += 6
	}
	message := strings.TrimSpace(string(packet[index:]))
	return &db.Error{Code: sqlState, Message: fmt.Sprintf("%s (error %d)", message, code)}
}

func appendUint32(buffer []byte, value uint32) []byte {
	return append(buffer, byte(value), byte(value>>8), byte(value>>16), byte(value>>24))
}

func interpolate(statement string, args ...any) string {
	if len(args) == 0 {
		return statement
	}
	var builder strings.Builder
	argIndex := 0
	for i := 0; i < len(statement); i++ {
		if statement[i] != '?' || argIndex >= len(args) {
			builder.WriteByte(statement[i])
			continue
		}
		builder.WriteString(quoteValue(args[argIndex]))
		argIndex++
	}
	return builder.String()
}

func quoteValue(value any) string {
	if spatial, ok := value.(interface{ SQLGeometry() (string, int32) }); ok {
		wkt, srid := spatial.SQLGeometry()
		if srid > 0 {
			return "ST_GeomFromText('" + escapeString(wkt) + "', " + strconv.FormatInt(int64(srid), 10) + ")"
		}
		return "ST_GeomFromText('" + escapeString(wkt) + "')"
	}
	switch typed := value.(type) {
	case nil:
		return "NULL"
	case string:
		return "'" + escapeString(typed) + "'"
	case []byte:
		return "'" + escapeString(string(typed)) + "'"
	case bool:
		if typed {
			return "1"
		}
		return "0"
	case int:
		return strconv.Itoa(typed)
	case int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64:
		return fmt.Sprint(typed)
	case float32:
		return strconv.FormatFloat(float64(typed), 'g', -1, 32)
	case float64:
		return strconv.FormatFloat(typed, 'g', -1, 64)
	case time.Time:
		return "'" + typed.UTC().Format("2006-01-02 15:04:05.999999") + "'"
	default:
		// Defined types such as time.Duration or an enumeration are stored as
		// their underlying value, not as what their String method prints.
		switch kind := reflect.ValueOf(value); kind.Kind() {
		case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
			return strconv.FormatInt(kind.Int(), 10)
		case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
			return strconv.FormatUint(kind.Uint(), 10)
		}
		return "'" + escapeString(fmt.Sprint(value)) + "'"
	}
}

func escapeString(value string) string {
	value = strings.ReplaceAll(value, "\\", "\\\\")
	value = strings.ReplaceAll(value, "'", "\\'")
	value = strings.ReplaceAll(value, "\x00", "\\0")
	value = strings.ReplaceAll(value, "\n", "\\n")
	value = strings.ReplaceAll(value, "\r", "\\r")
	return value
}

// RandomScramble is exported for tests that need a handshake salt.
func RandomScramble() []byte {
	raw := make([]byte, 20)
	_, _ = rand.Read(raw)
	return raw
}

func (c *conn) resolveTLS(serverCapabilities uint32) (*tls.Config, bool, error) {
	mode := strings.ToLower(strings.TrimSpace(c.cfg.TLSMode))
	if c.cfg.TLSConfig != nil {
		return c.cfg.TLSConfig, true, nil
	}
	switch mode {
	case "", "false", "disable", "disabled":
		return nil, false, nil
	case "prefer", "preferred":
		if serverCapabilities&clientSSL == 0 {
			return nil, false, nil
		}
		return c.insecureTLSConfig(), true, nil
	case "require", "required", "skip-verify":
		if serverCapabilities&clientSSL == 0 {
			return nil, true, errors.New("mysql: server does not support TLS")
		}
		return c.insecureTLSConfig(), true, nil
	case "verify-full", "true":
		if serverCapabilities&clientSSL == 0 {
			return nil, true, errors.New("mysql: server does not support TLS")
		}
		return &tls.Config{
			MinVersion: tls.VersionTLS12,
			ServerName: c.serverName(),
		}, true, nil
	case "verify-ca":
		if serverCapabilities&clientSSL == 0 {
			return nil, true, errors.New("mysql: server does not support TLS")
		}
		config := &tls.Config{
			MinVersion:         tls.VersionTLS12,
			InsecureSkipVerify: true,
			ServerName:         c.serverName(),
		}
		config.VerifyPeerCertificate = func(rawCerts [][]byte, _ [][]*x509.Certificate) error {
			if len(rawCerts) == 0 {
				return errors.New("mysql: server presented no certificate")
			}
			leaf, err := x509.ParseCertificate(rawCerts[0])
			if err != nil {
				return err
			}
			roots, err := x509.SystemCertPool()
			if err != nil || roots == nil {
				roots = x509.NewCertPool()
			}
			intermediates := x509.NewCertPool()
			for _, raw := range rawCerts[1:] {
				if cert, err := x509.ParseCertificate(raw); err == nil {
					intermediates.AddCert(cert)
				}
			}
			_, err = leaf.Verify(x509.VerifyOptions{
				Roots: roots, Intermediates: intermediates,
				KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
			})
			return err
		}
		return config, true, nil
	default:
		return nil, false, fmt.Errorf("mysql: unknown TLS mode %q", c.cfg.TLSMode)
	}
}

func (c *conn) serverName() string {
	if c.cfg.ServerName != "" {
		return c.cfg.ServerName
	}
	host := c.cfg.Host
	if strings.HasPrefix(host, "[") && strings.HasSuffix(host, "]") {
		host = strings.TrimPrefix(strings.TrimSuffix(host, "]"), "[")
	}
	return host
}

func (c *conn) insecureTLSConfig() *tls.Config {
	return &tls.Config{
		MinVersion:         tls.VersionTLS12,
		InsecureSkipVerify: true,
		ServerName:         c.serverName(),
	}
}

func (c *conn) sendCachingSha2Password(salt []byte) error {
	if c.secure {
		return c.writePacket(append([]byte(c.cfg.Password), 0))
	}
	key := c.cfg.PublicKey
	if key == nil {
		if err := c.writePacket([]byte{0x02}); err != nil {
			return err
		}
		reply, _, err := c.readPacket()
		if err != nil {
			return err
		}
		if len(reply) == 0 {
			return errors.New("mysql: empty public key response")
		}
		if reply[0] == 0xff {
			return parseError(reply)
		}
		if reply[0] != 0x01 || len(reply) < 2 {
			return fmt.Errorf("mysql: unexpected public key packet 0x%02x", reply[0])
		}
		key, err = ParsePublicKey(reply[1:])
		if err != nil {
			return err
		}
	}
	plain := append([]byte(c.cfg.Password), 0)
	if len(salt) > 0 {
		for i := range plain {
			plain[i] ^= salt[i%len(salt)]
		}
	}
	encrypted, err := rsa.EncryptOAEP(sha1.New(), rand.Reader, key, plain, nil)
	if err != nil {
		return fmt.Errorf("mysql: encrypt password: %w", err)
	}
	return c.writePacket(encrypted)
}

// ParsePublicKey parses a PEM-encoded PKIX or PKCS#1 RSA public key.
func ParsePublicKey(data []byte) (*rsa.PublicKey, error) {
	block, _ := pem.Decode(data)
	if block == nil {
		return nil, errors.New("mysql: invalid server public key")
	}
	if parsed, err := x509.ParsePKIXPublicKey(block.Bytes); err == nil {
		if key, ok := parsed.(*rsa.PublicKey); ok {
			return key, nil
		}
		return nil, errors.New("mysql: server public key is not RSA")
	}
	if key, err := x509.ParsePKCS1PublicKey(block.Bytes); err == nil {
		return key, nil
	}
	return nil, errors.New("mysql: unsupported server public key")
}
