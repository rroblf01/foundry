# Performance improvements

This folder tracks the performance work planned from the profiling of Btrady against PostgreSQL 17 and the HTTP benchmark of Foundry. Each page records what was implemented, how it was verified and what remains as future work.

## Implemented in this pass

| Area | Improvement | Main files | Status |
| --- | --- | --- | --- |
| PostgreSQL driver | Reuse one read buffer per connection for protocol messages | `db/postgres/conn.go` | Done |
| PostgreSQL driver | Decode `DataRow` messages in one pass without a temporary `[][]byte` | `db/postgres/protocol.go` | Done |
| PostgreSQL driver | Expose `RemainingRows` and `ScanValues` on result rows | `db/postgres/conn.go` | Done |
| ORM | Preallocate result slices to the exact remaining row count | `orm/queryset.go`, `db/postgres/conn.go` | Done |
| ORM | Fast scalar scanner for integer foreign keys and nullable pointers, including `SelectRelated` joins | `orm/scan.go`, `orm/relations.go` | Done |
| HTTP | Pool `gzip.Writer` instances across compressed responses | `middleware/gzip.go` | Done |
| Templates | Precompute lowercase filter lookup keys, skip empty argument allocations and look up custom filters without re-lowercasing | `templates/parser.go`, `templates/filters.go`, `templates/template.go` | Done |
| PostgreSQL driver | Shared type catalog, binary scalar result decoding and `QueryBatch`/`ExecBatch` pipelining | `db/postgres/conn.go`, `protocol.go`, `batch.go` | Done |
| ORM | Copy-on-write chains, exact preallocation, fast scalar scanner, window pagination, `ForEach` | `orm/queryset.go`, `scan.go`, `paginate.go`, `iterator.go` | Done |
| ORM relations | Bounded parallel prefetching, batched M2M prefetch and `PrefetchReverse` | `orm/relations.go`, `reverse.go` | Done |
| ORM reliability | `AtomicRetry` and `IsRetryable` for serialization/deadlock retries | `orm/retry.go` | Done |
| HTTP | Bounded gzip writer pool, cache singleflight, lazy cookie sessions, bounded throttle windows | `middleware/gzip.go`, `cache.go`, `sessions/sessions.go`, `api/throttle.go` | Done |
| Static files | Precompressed `.gz`/`.br` negotiation and `ReaderFrom`/sendfile preservation | `contrib/staticfiles/staticfiles.go`, `web/static.go` | Done |
| Observability | JSON stats handler with heap/GC, DB pool, cache hit rates and metrics | `observability/stats.go` | Done |
| F1 Templates | Compiled expressions, promoted field plans, pooled loop frames and scalar writes | `templates/expr.go`, `templates/render.go` | Done |
| F2 HTTP/CSRF | Lazy CSRF tokens/cookies, session `Vary` only when needed | `csrf/csrf.go`, `sessions/sessions.go` | Done |
| F3 Middleware | Shared `web.RequestState`, pooled router recorder | `web/requeststate.go`, `web/router.go` | Done |
| F4 ORM scan | Cached scan plans, fast joined-row attach | `orm/scan.go`, `orm/relations.go` | Done |
| F5 ORM batch | `Batch`, `NewBatchQuery`, `Pluck`, PostgreSQL pipelining fallback | `orm/batch.go` | Done |
| F6 Cache | Byte-bounded L1, tiered L1/L2, Pub/Sub invalidation, distributed singleflight | `cache/locmem.go`, `cache/tiered.go` | Done |
| F7 PostgreSQL | PgBouncer modes, pool backpressure/idle reaper, read replicas | `db/postgres/`, `orm/router.go` | Done |
| F8 Real-time/jobs | Presence, SSE replay, singleton leases, graceful drain | `channels/`, `jobs/`, `web/drain.go` | Done |
| F9 Observability | Query observer, slow/N+1 middleware, cache/pool metrics, template stats | `db/observer.go`, `middleware/query.go`, `observability/` | Done |
| F10 Benchmarks | Stable microbenchmarks and allocation budgets | `benchmarks/` | Done |
| Post-v3.18 Templates | `{% cache %}` fragment cache tag with tags/invalidation/singleflight | `templates/cache.go` | Done |
| Post-v3.18 ORM | Keyset cursor pagination `PageByCursor` | `orm/cursor.go` | Done |
| Post-v3.18 ORM | Request-scoped `Loader[T]` identity map and batching | `orm/loader.go` | Done |
| Post-v3.18 Runtime | Automatic cgroup memory limit in `serve` | `internal/runtimeutil/memory.go` | Done |
| Post-v3.18 Auth | Session versioning and revocation helpers | `contrib/auth/session_version.go` | Done |
| Post-v3.18 Migrations | Concurrent indexes, lock wait, statement timeout, batched backfill | `migrations/` | Done |

## Documents

- [Overview and original F1–F10 designs](https://github.com/rroblf01/foundry/blob/main/docs/improvements/README.md)
- [PostgreSQL driver](postgresql-driver.md)
- [PostgreSQL pooling, PgBouncer and read replicas](postgresql-scaling.md)
- [ORM scanning, batching and projections](orm.md)
- [Templates, CSRF and HTTP middleware](templates-and-http.md)
- [Cache: byte budgets, tiered L1/L2 and invalidation](cache.md)
- [Real-time presence, SSE replay, singleton jobs and drain](realtime-jobs.md)
- [Observability: query observer, slow/N+1 and OTLP metrics](observability.md)
- [Scaling an application with Foundry](cluster-scaling.md)
- [Benchmarks and verification](benchmarks.md)
- [Optional next-generation work](future-work.md)
- [Completed backlog checklist](pending.md)

## Principles

1. No third-party dependencies: all changes stay in the standard library and Foundry packages.
2. Keep the existing public API and semantics so no caller-visible change is required.
3. Fall back to the generic reflection scanner when a model uses JSON, custom named types, composite keys or unsupported column shapes.
4. Validate every change with the unit suite, race detector where relevant, SQLite/PostgreSQL tests and benchmarks.
