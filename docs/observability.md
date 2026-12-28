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
root.Handle("/metrics", registry.Handler())
root.Handle("/healthz", foundry.LivenessHandler())
root.Handle("/readyz", foundry.ReadinessHandler(checks))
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
root.Handle("/debug/foundry-stats/", handler)
```

The handler is `GET`/`HEAD` only, responds with `Cache-Control: no-store`, and
never exposes secrets; supply an `Authorize` callback when mounted outside
localhost. `Stats()` is available on `*db/postgres.Pool`, `*db/mysql.Pool`,
`*cache.LocMemCache`, `*cache.RedisCache`, `*redis.Client`,
`*middleware.MetricsRegistry` and project providers.

## 5. Logs and audit

- `middleware.AccessLog` emits structured `slog` lines with request ID,
  method, path, status and duration.
- `audit.Middleware` records mutating requests; ship `audit_log` to append-only
  storage.
- Add request IDs to outbound calls with `middleware.RequestIDFromContext`.
- Keep secrets out of logs; admin `SensitiveFields` and audit masking help.
