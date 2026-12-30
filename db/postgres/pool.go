package postgres

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/rroblf01/foundry/v3/db"
	"github.com/rroblf01/foundry/v3/errs"
)

// ErrClosed is returned when a query is attempted on a closed pool.
var ErrClosed = errors.New("postgres: pool is closed")

// ErrPoolSaturated is returned when MaxWaiting callers are already queued.
var ErrPoolSaturated = fmt.Errorf("postgres: connection pool saturated: %w", errs.ErrOverloaded)

// ErrPoolTimeout is returned when AcquireTimeout expires waiting for a
// connection.
var ErrPoolTimeout = fmt.Errorf("postgres: connection acquire timed out: %w", errs.ErrOverloaded)

// Pool is a concurrency-safe pool of PostgreSQL connections. Result sets are
// fully buffered, so a connection is returned to the pool as soon as a query
// completes.
type Pool struct {
	cfg      Config
	idle     chan *conn
	slots    chan struct{}
	closed   atomic.Bool
	closedCh chan struct{}
	catalog  *typeCatalog

	connSeq      atomic.Uint64
	acquireCount atomic.Int64
	waitCount    atomic.Int64
	waitNanos    atomic.Int64
	waiting      atomic.Int64
	timeouts     atomic.Int64
	saturated    atomic.Int64

	reaperStop chan struct{}
	reapOnce   sync.Once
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
	// Waiting is the current number of callers queued for a connection.
	Waiting int `json:"waiting"`
	// MaxWaiting is the configured waiting-caller limit (zero unlimited).
	MaxWaiting int `json:"maxWaiting,omitempty"`
	// PoolTimeouts counts acquisitions that exceeded AcquireTimeout.
	PoolTimeouts int64 `json:"poolTimeouts"`
	// SaturatedCount counts rejects caused by MaxWaiting.
	SaturatedCount int64 `json:"saturatedCount"`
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
		MaxOpenConns:   cap(p.slots),
		Open:           open,
		Idle:           idle,
		InUse:          inUse,
		AcquireCount:   p.acquireCount.Load(),
		WaitCount:      p.waitCount.Load(),
		WaitDuration:   time.Duration(p.waitNanos.Load()),
		Waiting:        int(p.waiting.Load()),
		MaxWaiting:     p.cfg.MaxWaiting,
		PoolTimeouts:   p.timeouts.Load(),
		SaturatedCount: p.saturated.Load(),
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
	pool := &Pool{
		cfg:      cfg,
		idle:     make(chan *conn, maxIdle),
		slots:    make(chan struct{}, maxOpen),
		closedCh: make(chan struct{}),
		catalog:  &typeCatalog{},
	}
	if cfg.IdleTimeout > 0 {
		pool.reaperStop = make(chan struct{})
		go pool.reapIdle()
	}
	return pool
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
	acquireCtx := ctx
	var cancel context.CancelFunc
	if p.cfg.AcquireTimeout > 0 {
		if deadline, ok := ctx.Deadline(); !ok || time.Until(deadline) > p.cfg.AcquireTimeout {
			acquireCtx, cancel = context.WithTimeout(ctx, p.cfg.AcquireTimeout)
			defer cancel()
		}
	}
	translateErr := func(err error) error {
		if err == nil {
			return nil
		}
		if acquireCtx.Err() == context.DeadlineExceeded && ctx.Err() == nil {
			p.timeouts.Add(1)
			return ErrPoolTimeout
		}
		return err
	}
	start := time.Now()
	waited := false
	wait := func() {
		if !waited {
			waited = true
			p.waitCount.Add(1)
		}
	}
	acquired := func(c *conn) *conn {
		p.acquireCount.Add(1)
		if waited {
			waitDuration := time.Since(start)
			p.waitNanos.Add(waitDuration.Nanoseconds())
			db.RecordPoolWait(ctx, waitDuration)
		}
		return c
	}
	announceConnect := func(c *conn, started time.Time) *conn {
		c.id = p.connSeq.Add(1)
		if db.ObserverActive(acquireCtx) {
			db.Observe(acquireCtx, db.QueryEvent{
				Kind: "connect", Time: started.UTC(), Duration: time.Since(started),
				ConnectionID: c.id,
			})
		}
		return c
	}
	checkClosed := func(c *conn) bool {
		if p.closed.Load() {
			c.close()
			<-p.slots
			return true
		}
		return false
	}
	for {
		select {
		case c := <-p.idle:
			if checkClosed(c) {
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
			connectStart := time.Now()
			c, err := connect(acquireCtx, p.cfg, p.catalog)
			if err != nil {
				<-p.slots
				return nil, translateErr(err)
			}
			return acquired(announceConnect(c, connectStart)), nil
		case c := <-p.idle:
			if checkClosed(c) {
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

		if p.cfg.MaxWaiting > 0 {
			current := p.waiting.Add(1)
			if current > int64(p.cfg.MaxWaiting) {
				p.waiting.Add(-1)
				p.saturated.Add(1)
				return nil, ErrPoolSaturated
			}
		}
		wait()
		select {
		case p.slots <- struct{}{}:
			if p.cfg.MaxWaiting > 0 {
				p.waiting.Add(-1)
			}
			if p.closed.Load() {
				<-p.slots
				return nil, ErrClosed
			}
			connectStart := time.Now()
			c, err := connect(acquireCtx, p.cfg, p.catalog)
			if err != nil {
				<-p.slots
				return nil, translateErr(err)
			}
			return acquired(announceConnect(c, connectStart)), nil
		case c := <-p.idle:
			if p.cfg.MaxWaiting > 0 {
				p.waiting.Add(-1)
			}
			if checkClosed(c) {
				return nil, ErrClosed
			}
			if c.expired(p.cfg.ConnMaxLifetime) {
				c.close()
				<-p.slots
				continue
			}
			return acquired(c), nil
		case <-p.closedCh:
			if p.cfg.MaxWaiting > 0 {
				p.waiting.Add(-1)
			}
			return nil, ErrClosed
		case <-acquireCtx.Done():
			if p.cfg.MaxWaiting > 0 {
				p.waiting.Add(-1)
			}
			if waited {
				p.waitNanos.Add(time.Since(start).Nanoseconds())
			}
			return nil, translateErr(acquireCtx.Err())
		}
	}
}

func (p *Pool) reapIdle() {
	interval := p.cfg.IdleTimeout / 2
	if interval <= 0 {
		interval = p.cfg.IdleTimeout
	}
	if interval < 10*time.Millisecond {
		interval = 10 * time.Millisecond
	}
	if interval > time.Minute {
		interval = time.Minute
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-p.reaperStop:
			return
		case now := <-ticker.C:
			var keep []*conn
			drained := false
			for !drained {
				select {
				case c := <-p.idle:
					if !c.idleSince.IsZero() && now.Sub(c.idleSince) >= p.cfg.IdleTimeout {
						c.close()
						<-p.slots
					} else {
						keep = append(keep, c)
					}
				default:
					drained = true
				}
			}
			for _, c := range keep {
				select {
				case p.idle <- c:
				default:
					c.close()
					<-p.slots
				}
			}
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
	c.idleSince = time.Now()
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
	close(p.closedCh)
	if p.reaperStop != nil {
		p.reapOnce.Do(func() { close(p.reaperStop) })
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
	// PostgreSQL answers COMMIT of a failed transaction with a silent
	// ROLLBACK; report it instead of claiming the data was saved.
	aborted := statement == "COMMIT" && t.conn.txState == 'E'
	if aborted {
		statement = "ROLLBACK"
	}
	_, err := t.conn.exec(ctx, statement)
	if err == nil && aborted {
		err = errors.New("postgres: transaction rolled back because an earlier statement failed")
	}
	t.pool.release(t.conn)
	t.conn = nil
	return err
}
