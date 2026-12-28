package postgres

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"time"

	"github.com/rroblf01/foundry/v3/db"
)

// ErrClosed is returned when a query is attempted on a closed pool.
var ErrClosed = errors.New("postgres: pool is closed")

// Pool is a concurrency-safe pool of PostgreSQL connections. Result sets are
// fully buffered, so a connection is returned to the pool as soon as a query
// completes.
type Pool struct {
	cfg     Config
	idle    chan *conn
	slots   chan struct{}
	closed  atomic.Bool
	catalog *typeCatalog

	acquireCount atomic.Int64
	waitCount    atomic.Int64
	waitNanos    atomic.Int64
}

// Stats is a snapshot of pool usage.
type Stats struct {
	// MaxOpenConns is the configured connection limit.
	MaxOpenConns int `json:"maxOpen"`
	// Open is the number of live connections, both idle and in use.
	Open int `json:"open"`
	// Idle is the number of connections waiting for reuse.
	Idle int `json:"idle"`
	// InUse is the number of connections currently checked out.
	InUse int `json:"inUse"`
	// AcquireCount is the number of successful acquires.
	AcquireCount int64 `json:"acquireCount"`
	// WaitCount is the number of acquires that had to wait for capacity.
	WaitCount int64 `json:"waitCount"`
	// WaitDuration is the total time spent waiting for capacity.
	WaitDuration time.Duration `json:"waitDuration"`
}

// Stats returns a snapshot of pool usage.
func (p *Pool) Stats() Stats {
	idle := len(p.idle)
	open := len(p.slots)
	inUse := open - idle
	if inUse < 0 {
		inUse = 0
	}
	return Stats{
		MaxOpenConns: cap(p.slots),
		Open:         open,
		Idle:         idle,
		InUse:        inUse,
		AcquireCount: p.acquireCount.Load(),
		WaitCount:    p.waitCount.Load(),
		WaitDuration: time.Duration(p.waitNanos.Load()),
	}
}

func newPool(cfg Config) *Pool {
	maxIdle := cfg.MaxIdleConns
	if maxIdle < 1 {
		maxIdle = 1
	}
	maxOpen := cfg.MaxOpenConns
	if maxOpen < 1 {
		maxOpen = 1
	}
	return &Pool{
		cfg:     cfg,
		idle:    make(chan *conn, maxIdle),
		slots:   make(chan struct{}, maxOpen),
		catalog: &typeCatalog{},
	}
}

// Open connects to PostgreSQL, validates the connection and returns a pool.
func Open(ctx context.Context, cfg Config) (*Pool, error) {
	if err := cfg.Normalize(); err != nil {
		return nil, err
	}
	pool := newPool(cfg)
	conn, err := pool.acquire(ctx)
	if err != nil {
		return nil, err
	}
	pool.release(conn)
	return pool, nil
}

// OpenDSN parses a connection string and opens a pool.
func OpenDSN(ctx context.Context, dsn string) (*Pool, error) {
	cfg, err := ParseDSN(dsn)
	if err != nil {
		return nil, err
	}
	return Open(ctx, cfg)
}

func (p *Pool) acquire(ctx context.Context) (*conn, error) {
	if p.closed.Load() {
		return nil, ErrClosed
	}
	start := time.Now()
	waited := false
	wait := func() {
		if waited {
			return
		}
		waited = true
		p.waitCount.Add(1)
	}
	acquired := func(c *conn) *conn {
		p.acquireCount.Add(1)
		if waited {
			p.waitNanos.Add(time.Since(start).Nanoseconds())
		}
		return c
	}
	for {
		select {
		case c := <-p.idle:
			if p.closed.Load() {
				c.close()
				<-p.slots
				return nil, ErrClosed
			}
			if c.expired(p.cfg.ConnMaxLifetime) {
				c.close()
				<-p.slots
				continue
			}
			return acquired(c), nil
		default:
		}

		if len(p.slots) == cap(p.slots) {
			wait()
		}
		select {
		case p.slots <- struct{}{}:
			if p.closed.Load() {
				<-p.slots
				return nil, ErrClosed
			}
			c, err := connect(ctx, p.cfg, p.catalog)
			if err != nil {
				<-p.slots
				return nil, err
			}
			return acquired(c), nil
		case c := <-p.idle:
			if p.closed.Load() {
				c.close()
				<-p.slots
				return nil, ErrClosed
			}
			if c.expired(p.cfg.ConnMaxLifetime) {
				c.close()
				<-p.slots
				continue
			}
			return acquired(c), nil
		case <-ctx.Done():
			if waited {
				p.waitNanos.Add(time.Since(start).Nanoseconds())
			}
			return nil, ctx.Err()
		}
	}
}

func (p *Pool) release(c *conn) {
	if c == nil {
		return
	}
	if c.broken || p.closed.Load() {
		c.close()
		<-p.slots
		return
	}
	select {
	case p.idle <- c:
	default:
		c.close()
		<-p.slots
	}
}

// Query implements db.Querier.
func (p *Pool) Query(ctx context.Context, query string, args ...any) (db.Rows, error) {
	c, err := p.acquire(ctx)
	if err != nil {
		return nil, err
	}
	result, err := c.query(ctx, query, args...)
	p.release(c)
	if err != nil {
		return nil, err
	}
	return result, nil
}

// Exec implements db.Querier.
func (p *Pool) Exec(ctx context.Context, query string, args ...any) (db.Result, error) {
	c, err := p.acquire(ctx)
	if err != nil {
		return db.Result{}, err
	}
	result, err := c.exec(ctx, query, args...)
	p.release(c)
	return result, err
}

// Begin implements db.DB.
func (p *Pool) Begin(ctx context.Context) (db.Tx, error) {
	c, err := p.acquire(ctx)
	if err != nil {
		return nil, err
	}
	if _, err := c.exec(ctx, "BEGIN"); err != nil {
		p.release(c)
		return nil, err
	}
	return &tx{pool: p, conn: c}, nil
}

// Ping implements db.DB.
func (p *Pool) Ping(ctx context.Context) error {
	c, err := p.acquire(ctx)
	if err != nil {
		return err
	}
	defer p.release(c)
	_, err = c.exec(ctx, "SELECT 1")
	if err != nil {
		return fmt.Errorf("postgres: ping: %w", err)
	}
	return nil
}

// Close implements db.DB. Active transactions keep their connections until
// they finish; idle connections are closed immediately.
func (p *Pool) Close() error {
	if !p.closed.CompareAndSwap(false, true) {
		return nil
	}
	for {
		select {
		case c := <-p.idle:
			c.close()
			<-p.slots
		default:
			return nil
		}
	}
}

// Dialect implements db.DB.
func (p *Pool) Dialect() db.Dialect { return dialect{} }

func (c *conn) expired(lifetime time.Duration) bool {
	return lifetime > 0 && time.Since(c.created) > lifetime
}

type tx struct {
	pool *Pool
	conn *conn
	done bool
}

func (t *tx) Dialect() db.Dialect { return dialect{} }

func (t *tx) Query(ctx context.Context, query string, args ...any) (db.Rows, error) {
	if t.done {
		return nil, errors.New("postgres: transaction already finished")
	}
	return t.conn.query(ctx, query, args...)
}

func (t *tx) Exec(ctx context.Context, query string, args ...any) (db.Result, error) {
	if t.done {
		return db.Result{}, errors.New("postgres: transaction already finished")
	}
	return t.conn.exec(ctx, query, args...)
}

func (t *tx) Commit(ctx context.Context) error {
	return t.finish(ctx, "COMMIT")
}

func (t *tx) Rollback(ctx context.Context) error {
	return t.finish(ctx, "ROLLBACK")
}

func (t *tx) finish(ctx context.Context, statement string) error {
	if t.done {
		return errors.New("postgres: transaction already finished")
	}
	t.done = true
	_, err := t.conn.exec(ctx, statement)
	t.pool.release(t.conn)
	t.conn = nil
	return err
}
