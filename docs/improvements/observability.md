# Observability improvements

Implemented in Foundry v3.18.0. Existing `observability.StatsHandler` (JSON)
and OTLP/HTTP JSON exporter are extended with database/cache internals and
query-level diagnostics.

## Database query observer

`db.Observer` and `orm.SetQueryObserver` (plus `foundry.SetQueryObserver`)
receive `db.QueryEvent` records for every database operation:

- kinds: `query`, `exec`, `select`, `begin`, `commit`, `rollback`, `connect`,
  `close`;
- database alias, optional model/table, redacted SQL shape, argument count and
  fingerprint (never raw values);
- duration, rows returned/affected, pool wait time, in-transaction flag and
  connection ID;
- error text without bound arguments.

Observation is nil by default and checks `ObserverActive` before expensive
metadata work, so disabled observation adds no per-query allocations. A
context-scoped observer (`db.WithObserver`) is used by middleware and can be
combined with a process-wide observer.

## Slow query log, EXPLAIN and N+1 detector

`middleware.SlowQuery`:

- wraps requests with a per-request query tracker;
- logs structured records for queries exceeding `Threshold` (default 500ms,
  negative disables);
- warns when the same query shape repeats more than `NPlusOneThreshold`
  times on distinct argument fingerprints (default 10, negative disables);
- optionally calls `Explain(ctx, event)` at most once per `ExplainInterval`
  (default one minute) to capture `EXPLAIN`/`EXPLAIN ANALYZE` plans;
- bounds tracked shapes per request (`MaxTrackedShapes`, default 256);
- skips in production unless `AllowInProduction` is set (intended for
  development/staging).

## Cache and pool metrics

`observability.StatsOptions` and `Exporter` accept `Databases` and `Caches`
providers:

- JSON stats include runtime heap/GC, per-database pool stats and per-cache
  bytes/entries/evictions/hits/misses;
- OTLP exporter exports gauges for cache bytes/entries/evictions and pool
  wait count/duration, in-use/idle/max/open, acquire count, pool timeouts and
  saturated rejections;
- `TieredCache`, `LocMemCache`, `RedisCache` and PostgreSQL/MySQL pools expose
  `Stats()` providers automatically.

`StatsHandler` remains protected by the application's route middleware;
`/debug/stats` in Btrady uses it with staff authorization.

## Template render stats

`templates.Engine.EnableTemplateStats(true)` records per-template render count,
total duration and allocations (`TemplateStats`, read with `Engine.Stats()` and
reset with `ResetTemplateStats()`). It is disabled by default because enabled
renders read `runtime.MemStats`; pass a provider via `StatsOptions.Extra`
when profiling template cost:

```go
options.Extra = map[string]func() any{
    "templates": func() any { return engine.Stats() },
}
```

## Verification

- `db/observer_test.go`, `middleware/query_test.go`: event fields, SQL
  redaction, slow threshold, N+1 detection and EXPLAIN rate limiting.
- `observability/stats_test.go` and `otel_test.go`: JSON and OTLP payloads
  including cache/pool gauges.
- `templates` tests cover stats enable/disable and reset.
