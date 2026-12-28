package orm

import (
	"context"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/rroblf01/foundry/v3/conf"
	"github.com/rroblf01/foundry/v3/db"
	"github.com/rroblf01/foundry/v3/db/mysql"
	"github.com/rroblf01/foundry/v3/db/postgres"
	"github.com/rroblf01/foundry/v3/db/sqlite"
	"github.com/rroblf01/foundry/v3/errs"
	"github.com/rroblf01/foundry/v3/internal/query"
)

var (
	dbMu             sync.Mutex
	dbCache          = make(map[string]db.DB)
	dbOverride       db.DB // set by tests
	dbAliasOverrides = make(map[string]db.DB)
)

type txContextKey struct{}

type databaseContextKey struct{}

// conn is the slice of db.DB that the ORM needs: queries plus a dialect.
// Transactions are wrapped in txConn so they satisfy the same interface.
type conn interface {
	db.Querier
	Dialect() db.Dialect
}

type txConn struct {
	db.Tx
	dialect db.Dialect
}

func (t txConn) Dialect() db.Dialect { return t.dialect }

// ExecSelect forwards IR execution to SQLite transactions; Postgres reports
// ErrNotSupported so runSelect falls back to compiled SQL.
func (t txConn) ExecSelect(ctx context.Context, stmt *query.Select) (db.Rows, error) {
	if executor, ok := t.Tx.(query.Executor); ok {
		return executor.ExecSelect(ctx, stmt)
	}
	return nil, errs.ErrNotSupported
}

func txFromContext(ctx context.Context) (conn, bool) {
	tx, ok := ctx.Value(txContextKey{}).(conn)
	return tx, ok
}

func contextWithTx(ctx context.Context, tx conn) context.Context {
	return context.WithValue(ctx, txContextKey{}, tx)
}

// DatabaseHandle is the minimal connection surface the ORM needs: query
// execution plus a dialect. Both db.DB pools and transactions satisfy it.
type DatabaseHandle interface {
	db.Querier
	Dialect() db.Dialect
}

// WithDatabase binds a database handle to ctx. ORM calls using the derived
// context run against that handle unless a transaction is also attached. It
// allows tests and multi-tenant code to use several connections without
// changing the process-wide default.
func WithDatabase(ctx context.Context, handle DatabaseHandle) context.Context {
	return context.WithValue(ctx, databaseContextKey{}, handle)
}

func databaseFromContext(ctx context.Context) (conn, bool) {
	handle, ok := ctx.Value(databaseContextKey{}).(conn)
	return handle, ok
}

// database resolves the connection pool for a database alias, opening it on
// first use. Queries running inside Atomic are routed to the transaction held
// in the context. Tests can inject a pool by setting dbOverride.
func database(ctx context.Context, alias string) (conn, error) {
	if alias == "" {
		alias = "default"
	}
	if tx, ok := txFromContext(ctx); ok {
		return wrapObservedConn(ctx, tx, alias), nil
	}
	if handle, ok := databaseFromContext(ctx); ok {
		return wrapObservedConn(ctx, handle, alias), nil
	}
	dbMu.Lock()
	if handle, ok := dbAliasOverrides[alias]; ok {
		dbMu.Unlock()
		return wrapObservedConn(ctx, handle, alias), nil
	}
	dbMu.Unlock()
	if dbOverride != nil {
		return wrapObservedConn(ctx, dbOverride, alias), nil
	}
	dbMu.Lock()
	defer dbMu.Unlock()
	if cached, ok := dbCache[alias]; ok {
		return wrapObservedConn(ctx, cached, alias), nil
	}
	settings, ok := conf.Lookup()
	if !ok {
		return nil, errs.ImproperlyConfigured("foundry: settings are not configured")
	}
	cfg, ok := settings.Databases[alias]
	if !ok {
		return nil, errs.ImproperlyConfigured("foundry: database %q is not configured", alias)
	}
	var pool db.DB
	switch cfg.Engine {
	case conf.EnginePostgres:
		p, err := postgres.Open(ctx, postgresConfig(alias, cfg))
		if err != nil {
			return nil, err
		}
		pool = p
	case conf.EngineMySQL:
		p, err := mysql.Open(ctx, mysqlConfig(cfg))
		if err != nil {
			return nil, err
		}
		pool = p
	case conf.EngineSQLite:
		file, err := sqlite.Open(cfg.Path)
		if err != nil {
			return nil, err
		}
		pool = file
	default:
		return nil, errs.ImproperlyConfigured("foundry: unsupported database engine %q", cfg.Engine)
	}
	dbCache[alias] = pool
	return wrapObservedConn(ctx, pool, alias), nil
}

func postgresConfig(alias string, cfg conf.Database) postgres.Config {
	pgCfg := postgres.Config{
		Host:            cfg.Host,
		Port:            cfg.Port,
		User:            cfg.User,
		Password:        cfg.Password,
		Database:        cfg.Name,
		SSLMode:         cfg.Options["sslmode"],
		ApplicationName: conApplicationName(alias),
		MaxOpenConns:    cfg.MaxOpenConns,
		MaxIdleConns:    cfg.MaxIdleConns,
		ConnMaxLifetime: cfg.ConnMaxLifetime,
	}
	if application := cfg.Options["application_name"]; application != "" {
		pgCfg.ApplicationName = application
	}
	if value := cfg.Options["prepared_statements"]; value != "" {
		pgCfg.PreparedStatements = value
	}
	if value := cfg.Options["acquire_timeout"]; value != "" {
		if parsed, err := time.ParseDuration(value); err == nil {
			pgCfg.AcquireTimeout = parsed
		} else if seconds, err := strconv.ParseFloat(value, 64); err == nil {
			pgCfg.AcquireTimeout = time.Duration(seconds * float64(time.Second))
		}
	}
	if value := cfg.Options["idle_timeout"]; value != "" {
		if parsed, err := time.ParseDuration(value); err == nil {
			pgCfg.IdleTimeout = parsed
		} else if seconds, err := strconv.ParseFloat(value, 64); err == nil {
			pgCfg.IdleTimeout = time.Duration(seconds * float64(time.Second))
		}
	}
	if value := cfg.Options["max_waiting"]; value != "" {
		if parsed, err := strconv.Atoi(value); err == nil {
			pgCfg.MaxWaiting = parsed
		}
	}
	if value := cfg.Options["statement_cache_size"]; value != "" {
		if parsed, err := strconv.Atoi(value); err == nil {
			if parsed == 0 {
				parsed = -1
			}
			pgCfg.StatementCacheSize = parsed
		}
	}
	if len(cfg.Options) > 0 {
		pgCfg.Options = make(map[string]string)
		for key, value := range cfg.Options {
			switch strings.ToLower(key) {
			case "sslmode", "application_name", "connect_timeout",
				"pool_max_conns", "pool_max_idle", "statement_cache_size",
				"prepared_statements", "acquire_timeout", "max_waiting", "idle_timeout":
				// Handled by dedicated Config fields or ignored rather than
				// sent as unrecognized PostgreSQL startup parameters.
			default:
				pgCfg.Options[key] = value
			}
		}
	}
	return pgCfg
}

func mysqlConfig(cfg conf.Database) mysql.Config {
	return mysql.Config{
		Host:            cfg.Host,
		Port:            cfg.Port,
		User:            cfg.User,
		Password:        cfg.Password,
		Database:        cfg.Name,
		Charset:         cfg.Options["charset"],
		TLSMode:         cfg.Options["tls"],
		ServerName:      cfg.Options["servername"],
		MaxOpenConns:    cfg.MaxOpenConns,
		MaxIdleConns:    cfg.MaxIdleConns,
		ConnMaxLifetime: cfg.ConnMaxLifetime,
	}
}

func conApplicationName(alias string) string {
	if alias == "default" {
		return "foundry"
	}
	return "foundry-" + alias
}

// closeDatabases closes every pool opened by the ORM. It is used by tests and
// by long-running commands that reload settings.
func closeDatabases() {
	dbMu.Lock()
	defer dbMu.Unlock()
	for alias, pool := range dbCache {
		_ = pool.Close()
		delete(dbCache, alias)
	}
}
