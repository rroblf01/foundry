# Scaling an application with Foundry v3.18.0

This guide connects the framework pieces shipped in v3.18.0 for running more
than one application instance. The framework provides the primitives; the
application must wire configuration and move its own state out of process
memory.

## Application state to externalise

| State | Single instance now | Multi-instance option |
| --- | --- | --- |
| Sessions | signed cookie or locmem store | `sessions.NewManager(sessions.NewCacheStore(redisCache))` |
| Caches | local memory | `cache.NewTieredCache(l1, redisCache)` + Pub/Sub invalidation |
| Rate limits | middleware in-memory / process limiter | atomic Redis/Memcached windows via middleware/API helpers |
| SSE/WebSocket fan-out | in-memory Hub | Hub + `channels.RedisBroker` or `channels.PostgresBroker` |
| Peer/room state | process maps | `channels.RedisPresence` / `DBPresence` |
| SSE reconnect | none | `channels.ReplayBuffer` + SSE `Last-Event-ID` |
| Periodic tasks | one goroutine per process | `jobs.Singleton` with Redis/DB lease store |
| Uploaded media | local filesystem | `files.S3Storage` (S3/MinIO) or shared volume |
| Shutdown | process signal | `web.Drain` + readiness handler + proxy drain |

## Recommended production topology

```
                ┌─────────────┐
 clients ──────▶│ reverse     │──── sticky /ws routes when needed
                │ proxy       │
                └──────┬──────┘
         ┌─────────────┼─────────────┐
         ▼             ▼             ▼
    app replica 1  app replica 2  app replica N
         │  \          │  \          │
         │   └─────────┼───┴─────────┘
         │             │
         ▼             ▼
   PostgreSQL      Redis (cache L2, sessions, broker,
   primary +       presence, limits, singleton leases)
   read replicas
```

- Put PostgreSQL behind **PgBouncer** or a connection proxy if replica count
  multiplies pools; set `prepared_statements=unnamed` (or `pgbouncer`) and
  size `MaxOpenConns` per replica.
- Configure `orm.NewReadReplicaRouter("default", "replica1", ...)` with
  `ReadAfterWrite` and use `orm.WithPrimaryRead(ctx)` after transactions when
  strong consistency is required.
- Enable Redis sessions (or a shared cache session store), tiered cache with
  `SubscribeInvalidation`, Redis/PG broker and presence, and Redis rate-limit
  windows.
- Run the web process (`serve`) separately from `jobs.Worker` processes so
  image processing, emails and cleanup do not steal web CPU.
- Use `jobs.Singleton` + `RedisLeaseStore` for auction settlement and periodic
  maintenance; verify fencing tokens before writes where split-brain matters.
- Serve `/readyz` with `foundry.ReadinessHandlerWithDrain` and configure the
  proxy to stop routing when drain starts. SSE/WebSocket handlers select on
  `web.DrainDone(ctx)`.
- Move media to `files.S3Storage` with path-style endpoints for MinIO; serve
  through signed URLs or a CDN rather than a local directory.

## Observability in a cluster

- Install `orm.SetQueryObserver` or `middleware.SlowQuery` on staging; enable
  `AllowInProduction` only with rate-limited EXPLAIN and a log pipeline.
- Use `observability.Exporter` with OTLP/HTTP, including `Databases` and
  `Caches` providers, so every replica exports route latency plus pool/cache
  gauge metrics.
- Keep `StatsHandler` JSON endpoint staff-only (`/debug/stats`) for quick
  runtime inspection.
- Track readiness, drain state, queue depth, pool wait/saturation, cache hit
  rate, SSE/WS connections and singleton lease ownership.

## Deployment checklist

1. Shared `FOUNDRY_SECRET_KEY` across replicas (cookie signing/CSRF).
2. Shared session store or stateless signed cookies plus explicit rotation.
3. Tiered cache with bounded `MaxBytes` and invalidation subscription.
4. Broker + presence configured and tested across two processes.
5. PgBouncer/prepared-statement mode chosen; pool limits per replica.
6. Read replica router enabled only for read paths; writes/transactions pin
   primary.
7. Media on shared object storage.
8. Workers and singleton lease for background jobs.
9. Drain/readiness wired to the orchestrator; proxy stops routing first.
10. OTLP/metrics collection and load test with real replica count.

This file is an integration guide; the low-level APIs are documented in
[cache.md](cache.md), [postgresql-scaling.md](postgresql-scaling.md),
[realtime-jobs.md](realtime-jobs.md) and [observability.md](observability.md).

## Minimal wiring example

The following helper connects the v3.18 primitives using one Redis client and
one database pool. Keep it in application setup (or a small app package); the
framework intentionally does not hide topology choices in a global singleton.

```go
redisClient, _ := redis.NewClient(redis.Options{Addr: "127.0.0.1:6379"})
redisCache := cache.NewRedisCache("127.0.0.1:6379")
defer redisCache.Close()

l1 := cache.NewLocMemCache("app")
l1.MaxBytes = 64 << 20
tiered := cache.NewTieredCache(l1, redisCache)
tiered.InvalidationClient = redisClient
tiered.InvalidationChannel = "myapp:cache:invalidate"
stopInvalidation, _ := tiered.SubscribeInvalidation(ctx)
defer stopInvalidation()

cacheStore := sessions.NewCacheStore(tiered)
sessionManager := sessions.NewManager(cacheStore)
auth.SessionStore = cacheStore
defer auth.SetSessionVersioning(auth.NewCacheSessionVersionStore(tiered))()
auth.SessionVersioning = auth.NewCacheSessionVersionStore(tiered)

hub := channels.NewHub()
defer hub.Close()
detachBroker, _ := hub.Connect(ctx, channels.NewRedisBroker(redisClient), "myapp")
defer detachBroker()
presence := channels.NewRedisPresence(redisClient)
_ = presence // pass to handlers that manage peer rooms

drain := foundry.NewDrain()
drain.OnStart(func() {
    hub.Close()
    // release rooms, stop background producers and flush OTLP buffers here
})
root.Handle("/readyz", web.Adapt(foundry.ReadinessHandlerWithDrain(checks, drain)))
settings.Drain = drain
```

Add `settings.Middleware` with your normal security/session/CSRF/auth chain and
mount `observability.Exporter` as usual. The `OnStart` hook runs before
`server.Shutdown`; do not block it waiting for requests to finish.
