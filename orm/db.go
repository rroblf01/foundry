package orm

import (
	"context"
	"sync"

	"github.com/rroblf01/foundry/conf"
	"github.com/rroblf01/foundry/db"
	"github.com/rroblf01/foundry/db/postgres"
	"github.com/rroblf01/foundry/errs"
)

var (
	dbMu       sync.Mutex
	dbCache    = make(map[string]db.DB)
	dbOverride db.DB // set by tests
)

// database resolves the connection pool for a database alias, opening it on
// first use. Tests can inject a pool by setting dbOverride.
func database(ctx context.Context, alias string) (db.DB, error) {
	if dbOverride != nil {
		return dbOverride, nil
	}
	if alias == "" {
		alias = "default"
	}
	dbMu.Lock()
	defer dbMu.Unlock()
	if cached, ok := dbCache[alias]; ok {
		return cached, nil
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
		p, err := postgres.Open(ctx, postgres.Config{
			Host:            cfg.Host,
			Port:            cfg.Port,
			User:            cfg.User,
			Password:        cfg.Password,
			Database:        cfg.Name,
			SSLMode:         cfg.Options["sslmode"],
			ApplicationName: conApplicationName(alias),
			Options:         cfg.Options,
			MaxOpenConns:    cfg.MaxOpenConns,
			MaxIdleConns:    cfg.MaxIdleConns,
			ConnMaxLifetime: cfg.ConnMaxLifetime,
		})
		if err != nil {
			return nil, err
		}
		pool = p
	case conf.EngineSQLite:
		return nil, errs.ImproperlyConfigured("foundry: the SQLite engine is not implemented yet")
	default:
		return nil, errs.ImproperlyConfigured("foundry: unsupported database engine %q", cfg.Engine)
	}
	dbCache[alias] = pool
	return pool, nil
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
