package postgres

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"time"

	"github.com/rroblf01/foundry/db"
)

// ErrClosed is returned when a query is attempted on a closed pool.
var ErrClosed = errors.New("postgres: pool is closed")

// Pool is a concurrency-safe pool of PostgreSQL connections. Result sets are
// fully buffered, so a connection is returned to the pool as soon as a query
// completes.
type Pool struct {
	cfg    Config
	idle   chan *conn
	slots  chan struct{}
	closed atomic.Bool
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
		cfg:   cfg,
		idle:  make(chan *conn, maxIdle),
		slots: make(chan struct{}, maxOpen),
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
			return c, nil
		default:
		}

		select {
		case p.slots <- struct{}{}:
			if p.closed.Load() {
				<-p.slots
				return nil, ErrClosed
			}
			c, err := connect(ctx, p.cfg)
			if err != nil {
				<-p.slots
				return nil, err
			}
			return c, nil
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
			return c, nil
		case <-ctx.Done():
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
