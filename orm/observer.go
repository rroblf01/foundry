package orm

import (
	"context"
	"strings"
	"time"

	"github.com/rroblf01/foundry/v3/db"
	"github.com/rroblf01/foundry/v3/errs"
	"github.com/rroblf01/foundry/v3/internal/query"
)

// SetQueryObserver installs a process-wide ORM/database observer and returns a
// restore function. The hook is nil by default and disabled observation adds
// no per-query allocations.
func SetQueryObserver(observer db.Observer) func() {
	return db.SetObserver(observer)
}

func wrapObservedConn(ctx context.Context, connection conn, alias string) conn {
	if connection == nil || !db.ObserverActive(ctx) {
		return connection
	}
	switch typed := connection.(type) {
	case *observedConn:
		if typed.alias == alias {
			return typed
		}
		return &observedConn{conn: typed.conn, alias: alias}
	case txConn:
		if _, ok := typed.Tx.(*observedTx); ok {
			return typed
		}
	}
	return &observedConn{conn: connection, alias: alias}
}

type observerTarget struct {
	querier db.Querier
	dialect db.Dialect
	alias   string
	inTx    bool
}

func (t observerTarget) event(ctx context.Context, kind, sql string, args []any, start time.Time, duration time.Duration, rowsAffected, rows int64, poolWait time.Duration, err error) db.QueryEvent {
	table := db.ExtractTable(sql)
	event := db.QueryEvent{
		Kind:            kind,
		Time:            start.UTC(),
		Database:        t.alias,
		Table:           table,
		Model:           modelNameForTable(table),
		SQL:             db.RedactSQL(sql),
		ArgCount:        len(args),
		ArgsFingerprint: db.FingerprintArgs(args),
		Duration:        duration,
		RowsAffected:    rowsAffected,
		Rows:            rows,
		PoolWait:        poolWait,
		InTx:            t.inTx,
	}
	if err != nil {
		event.Error = err.Error()
	}
	return event
}

func modelNameForTable(table string) string {
	if table == "" {
		return ""
	}
	registryMu.RLock()
	defer registryMu.RUnlock()
	for _, meta := range registry {
		if strings.EqualFold(meta.Table, table) {
			return meta.GoType.Name()
		}
	}
	return ""
}

func (t observerTarget) query(ctx context.Context, sql string, args []any) (db.Rows, error) {
	if !db.ObserverActive(ctx) {
		return t.querier.Query(ctx, sql, args...)
	}
	observeCtx, trace := db.WithQueryTrace(ctx)
	start := time.Now()
	rows, err := t.querier.Query(observeCtx, sql, args...)
	elapsed := time.Since(start)
	if err != nil {
		db.Observe(ctx, t.event(ctx, "query", sql, args, start, elapsed, 0, 0, trace.PoolWait, err))
		return nil, err
	}
	return &observedRows{
		rows:   rows,
		target: t,
		ctx:    ctx,
		sql:    sql,
		args:   args,
		start:  start,
		trace:  trace,
	}, nil
}

func (t observerTarget) exec(ctx context.Context, sql string, args []any) (db.Result, error) {
	if !db.ObserverActive(ctx) {
		return t.querier.Exec(ctx, sql, args...)
	}
	observeCtx, trace := db.WithQueryTrace(ctx)
	start := time.Now()
	result, err := t.querier.Exec(observeCtx, sql, args...)
	elapsed := time.Since(start)
	db.Observe(ctx, t.event(ctx, "exec", sql, args, start, elapsed, result.RowsAffected, 0, trace.PoolWait, err))
	return result, err
}

type observedConn struct {
	conn  conn
	alias string
}

func (o *observedConn) target() observerTarget {
	return observerTarget{querier: o.conn, dialect: o.conn.Dialect(), alias: o.alias}
}

func (o *observedConn) Query(ctx context.Context, sql string, args ...any) (db.Rows, error) {
	return o.target().query(ctx, sql, args)
}

func (o *observedConn) Exec(ctx context.Context, sql string, args ...any) (db.Result, error) {
	return o.target().exec(ctx, sql, args)
}

func (o *observedConn) Dialect() db.Dialect { return o.conn.Dialect() }

func (o *observedConn) ExecSelect(ctx context.Context, statement *query.Select) (db.Rows, error) {
	executor, ok := o.conn.(query.Executor)
	if !ok {
		return nil, errs.ErrNotSupported
	}
	sql, args, err := query.Compile(o.conn.Dialect(), statement)
	if err != nil {
		return nil, err
	}
	if !db.ObserverActive(ctx) {
		return executor.ExecSelect(ctx, statement)
	}
	observeCtx, trace := db.WithQueryTrace(ctx)
	start := time.Now()
	rows, err := executor.ExecSelect(observeCtx, statement)
	elapsed := time.Since(start)
	target := o.target()
	if err != nil {
		db.Observe(ctx, target.event(ctx, "select", sql, args, start, elapsed, 0, 0, trace.PoolWait, err))
		return nil, err
	}
	return &observedRows{
		rows: rows, target: target, ctx: ctx, sql: sql, args: args,
		start: start, trace: trace, kind: "select",
	}, nil
}

func (o *observedConn) Begin(ctx context.Context) (db.Tx, error) {
	beginner, ok := o.conn.(interface {
		Begin(context.Context) (db.Tx, error)
	})
	if !ok {
		return nil, errs.ImproperlyConfigured("foundry: this database handle cannot start transactions")
	}
	start := time.Now()
	tx, err := beginner.Begin(ctx)
	if db.ObserverActive(ctx) {
		event := o.target().event(ctx, "begin", "BEGIN", nil, start, time.Since(start), 0, 0, 0, err)
		db.Observe(ctx, event)
	}
	if err != nil {
		return nil, err
	}
	return &observedTx{tx: tx, target: observerTarget{querier: tx, dialect: o.Dialect(), alias: o.alias, inTx: true}}, nil
}

type observedTx struct {
	tx     db.Tx
	target observerTarget
}

func (t *observedTx) Query(ctx context.Context, sql string, args ...any) (db.Rows, error) {
	return t.target.query(ctx, sql, args)
}

func (t *observedTx) Exec(ctx context.Context, sql string, args ...any) (db.Result, error) {
	return t.target.exec(ctx, sql, args)
}

func (t *observedTx) Dialect() db.Dialect { return t.target.dialect }

func (t *observedTx) Commit(ctx context.Context) error {
	start := time.Now()
	err := t.tx.Commit(ctx)
	if db.ObserverActive(ctx) {
		db.Observe(ctx, t.target.event(ctx, "commit", "COMMIT", nil, start, time.Since(start), 0, 0, 0, err))
	}
	return err
}

func (t *observedTx) Rollback(ctx context.Context) error {
	start := time.Now()
	err := t.tx.Rollback(ctx)
	if db.ObserverActive(ctx) {
		db.Observe(ctx, t.target.event(ctx, "rollback", "ROLLBACK", nil, start, time.Since(start), 0, 0, 0, err))
	}
	return err
}

func (t *observedTx) ExecSelect(ctx context.Context, statement *query.Select) (db.Rows, error) {
	executor, ok := t.tx.(query.Executor)
	if !ok {
		return nil, errs.ErrNotSupported
	}
	sql, args, err := query.Compile(t.target.dialect, statement)
	if err != nil {
		return nil, err
	}
	if !db.ObserverActive(ctx) {
		return executor.ExecSelect(ctx, statement)
	}
	observeCtx, trace := db.WithQueryTrace(ctx)
	start := time.Now()
	rows, err := executor.ExecSelect(observeCtx, statement)
	elapsed := time.Since(start)
	if err != nil {
		db.Observe(ctx, t.target.event(ctx, "select", sql, args, start, elapsed, 0, 0, trace.PoolWait, err))
		return nil, err
	}
	return &observedRows{
		rows: rows, target: t.target, ctx: ctx, sql: sql, args: args,
		start: start, trace: trace, kind: "select",
	}, nil
}

type observedRows struct {
	rows   db.Rows
	target observerTarget
	ctx    context.Context
	sql    string
	args   []any
	start  time.Time
	trace  *db.QueryTrace
	kind   string
	count  int64
	closed bool
}

func (r *observedRows) Columns() []string { return r.rows.Columns() }

func (r *observedRows) Next() bool {
	ok := r.rows.Next()
	if ok {
		r.count++
	}
	return ok
}

func (r *observedRows) Scan(dest ...any) error { return r.rows.Scan(dest...) }

func (r *observedRows) Err() error { return r.rows.Err() }

func (r *observedRows) RemainingRows() int {
	if counter, ok := r.rows.(interface{ RemainingRows() int }); ok {
		return counter.RemainingRows()
	}
	return 0
}

func (r *observedRows) ScanValues() ([]any, bool) {
	if raw, ok := r.rows.(interface{ ScanValues() ([]any, bool) }); ok {
		return raw.ScanValues()
	}
	return nil, false
}

func (r *observedRows) Close() error {
	if r.closed {
		return nil
	}
	r.closed = true
	err := r.rows.Close()
	if err == nil {
		err = r.rows.Err()
	}
	kind := r.kind
	if kind == "" {
		kind = "query"
	}
	eventErr := err
	// Pass the query error separately from Close errors when possible.
	db.Observe(r.ctx, r.target.event(r.ctx, kind, r.sql, r.args, r.start, time.Since(r.start), 0, r.count, r.trace.PoolWait, eventErr))
	return err
}
