# Observability guide

Foundry exposes middleware hooks and an OTLP/HTTP JSON exporter for
OpenTelemetry-compatible traces and metrics, with no external dependencies.

## 1. Middleware order

```go
handler := foundry.Patterns(...)
handler = middleware.RequestID{}.Process(handler)
handler = middleware.AccessLog{Logger: slog.Default()}.Process(handler)
handler = exporter.Tracing().Process(handler)
handler = exporter.Metrics().Process(handler)
handler = middleware.Recoverer{}.Process(handler)
settings.RootHandler = handler
```

Order matters: request IDs should exist before logging, tracing should wrap the
whole request, and recovery should be outermost.

## 2. OTLP exporter

```go
exporter := observability.NewExporter()
exporter.Endpoint = os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT") // default :4318
exporter.ServiceName = "blog"
exporter.Headers = map[string]string{"X-Scope-OrgID": "tenant-a"}

handler = exporter.Tracing().Process(handler)
handler = exporter.Metrics().Process(handler)

go func() {
    ticker := time.NewTicker(10 * time.Second)
    defer ticker.Stop()
    for range ticker.C {
        if err := exporter.Flush(context.Background()); err != nil {
            slog.Error("otlp flush", "error", err)
        }
    }
}()
```

- Traces are exported to `/v1/traces`; metrics to `/v1/metrics`, both
  `application/json` OTLP payloads.
- `foundry.http.server.requests` is a monotonic sum with method, route and
  status attributes.
- `foundry.http.server.duration` is a histogram in seconds with fixed buckets.
- A failed flush keeps the buffer, so the next tick retries.
- The exporter is safe for concurrent requests. One exporter per process is
  normally enough.
- Set `exporter.Databases` and `exporter.Caches` to the same `Stats()` providers
  used by `StatsHandler` to export cache and pool gauges alongside request
  metrics. See *Internal metrics* below.

## 3. Trace context

`Tracing` parses the W3C `traceparent` header, preserves the incoming trace ID,
creates a server span and exposes the outbound header:

```go
request, _ := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
if traceparent := observability.TraceparentFromContext(ctx); traceparent != "" {
    request.Header.Set("Traceparent", traceparent)
}
```

Invalid or all-zero trace IDs are replaced with a new random trace. Spans carry
`http.method`, `http.target`, `http.status_code` and an OTel status of OK/error.

## 4. Prometheus and health

```go
registry := middleware.NewMetricsRegistry()
handler = middleware.Metrics{Observe: registry.Observe}.Process(handler)
root := foundry.Patterns(
    foundry.Path("metrics", web.Adapt(registry.Handler())),
    foundry.Path("healthz", web.Adapt(foundry.LivenessHandler())),
    foundry.Path("readyz", web.Adapt(foundry.ReadinessHandler(checks))),
)
```

`/metrics` exposes Prometheus text; `/healthz` is liveness; `/readyz` runs
named dependency checks with a two-second timeout and returns 503 on failure.

### JSON diagnostics endpoint

`observability.StatsHandler` exposes a protected JSON snapshot with Go heap/GC
counters, database pool stats, cache hit rates, metrics counters and custom
providers:

```go
registry := middleware.NewMetricsRegistry()
handler := observability.StatsHandler(observability.StatsOptions{
    Databases: map[string]any{"default": pool},       // anything with Stats()
    Caches:    map[string]any{"default": locMemCache}, // entries, hits, misses, hitRate
    Metrics:   map[string]any{"http": registry},
    Authorize: func(r *http.Request) bool {
        return isStaff(r)
    },
})
root := foundry.Patterns(foundry.Path("debug/foundry-stats/", web.Adapt(handler)))
```

The handler is `GET`/`HEAD` only, responds with `Cache-Control: no-store`, and
never exposes secrets; supply an `Authorize` callback when mounted outside
localhost. `Stats()` is available on `*db/postgres.Pool`, `*db/mysql.Pool`,
`*cache.LocMemCache`, `*cache.RedisCache`, `*cache.TieredCache`, `*redis.Client`,
`*middleware.MetricsRegistry` and project providers.

## 5. Query observer, slow queries and N+1 detection

`orm.SetQueryObserver` (also `foundry.SetQueryObserver`) installs a
process-wide hook for queries, transactions and PostgreSQL connection lifecycle
events. It is `nil` by default and disabled observation adds no per-query
allocations:

```go
restore := foundry.SetQueryObserver(func(event foundry.QueryEvent) {
    if event.Duration > 250*time.Millisecond {
        slog.Warn("query", "kind", event.Kind, "database", event.Database,
            "model", event.Model, "table", event.Table, "sql", event.SQL,
            "duration", event.Duration, "rows", event.Rows,
            "rows_affected", event.RowsAffected, "pool_wait", event.PoolWait)
    }
})
defer restore()
```

`event.SQL` is a normalized shape produced by `db.RedactSQL`: string/numeric
literals and bind placeholders are replaced with `?`; bound arguments are
represented only by `ArgCount` and a non-reversible `ArgsFingerprint`. The hook
also receives `begin`/`commit`/`rollback` and `connect`/`close` events with
`ConnectionID`. Pool acquisition time is recorded in `PoolWait` (PostgreSQL
and ORM transactions). Never log raw bind values or retain `QueryEvent` values
in long-lived metrics.

For development/staging, `middleware.SlowQuery` uses this observer to log slow
queries and detect repeated shapes (N+1):

```go
handler = middleware.SlowQuery{
    Threshold:         250 * time.Millisecond, // zero -> 500ms, negative disables logs
    NPlusOneThreshold: 10,                       // zero -> 10, negative disables warnings
    Logger:            slog.Default(),
    // AllowInProduction: false, // skipped when Settings.Debug is false
    ExplainInterval: time.Minute,
    Explain: func(ctx context.Context, event foundry.QueryEvent) ([]string, error) {
        // Optional: run EXPLAIN (ANALYZE, BUFFERS) yourself for the event shape.
        return nil, nil
    },
}.Process(handler)
```

The middleware logs `duration`, `rows`, `rows_affected`, `pool_wait`, `model`,
`table` and the redacted SQL shape only. `Explain` is called at most once per
`ExplainInterval` and only when explicitly configured; events are tracked per
request with a bounded shape map (default 256 entries).

### Internal metrics and template stats

`observability.StatsHandler` already collects any `Stats()` provider. PostgreSQL
pool stats include `waitCount`, `waitDuration`, `inUse`, `idle`, `maxOpen`,
`waiting`, `poolTimeouts` and `saturatedCount`; `LocMemCache` and `TieredCache`
include `entries`, `bytes`, `evictions`, hits/misses and hit rate. Startup and
empty providers report zero values, and snapshots are concurrency-safe.

`observability.Exporter` can export the same providers as OTLP gauges:

```go
exporter.Databases = map[string]any{"default": pool}
exporter.Caches = map[string]any{"l1": cache}
```

Metric names: `foundry.cache.{entries,bytes,evictions,hits,misses}` and
`foundry.db.pool.{wait_count,wait_duration,in_use,idle,max_open,open,acquire_count,timeouts,saturated}`
(with `cache.name` / `db.name` attributes; wait duration is seconds). Template
render timing/allocations are opt-in because enabled renders read
`runtime.MemStats`:

```go
engine.EnableTemplateStats(true)
_ = engine.Stats() // map[templateName]templates.TemplateStats
engine.ResetTemplateStats()
```

Provide the provider through `StatsOptions.Extra`:

```go
options.Extra = map[string]func() any{
    "templates": func() any { return engine.Stats() },
}
```

## 6. Logs and audit

- `middleware.AccessLog` emits structured `slog` lines with request ID,
  method, path, status and duration.
- `audit.Middleware` records mutating requests; ship `audit_log` to append-only
  storage.
- Add request IDs to outbound calls with `middleware.RequestIDFromContext`.
- Keep secrets out of logs; admin `SensitiveFields` and audit masking help.
