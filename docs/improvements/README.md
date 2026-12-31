# Foundry performance improvements

The F1–F10 performance work tracked in this directory is implemented in
**Foundry v3.18.0**, tested and covered by benchmarks. Post-v3.18 follow-ups
selected after reviewing [future-work.md](future-work.md) are implemented in
**v3.20.0**
(fragment cache, cursor pagination, request loader, cgroup memory budget,
session versioning and online migration helpers). The original F1–F10 designs
are kept below as implementation history. Detailed implementation notes live
in the area documents:

- [Compiled templates, lazy CSRF and low-allocation HTTP](templates-and-http.md)
- [ORM scan plans, batching and projections](orm.md)
- [PostgreSQL driver, pooling, PgBouncer and read replicas](postgresql-driver.md) / [scaling notes](postgresql-scaling.md)
- [Byte-bounded L1/L2 cache and distributed invalidation](cache.md)
- [Presence, SSE replay, singleton jobs and graceful drain](realtime-jobs.md)
- [Query observer, slow queries, N+1 and OTLP metrics](observability.md)
- [Benchmarks and verification](benchmarks.md)
- [Scaling an application with Foundry](cluster-scaling.md)
- [Optional next-generation work](future-work.md)
- [Original completed backlog](pending.md)

The items below are ordered by expected impact for applications like Btrady
(server-rendered HTML, PostgreSQL 17, high read traffic, later horizontal
scaling). Each item lists the current limitation, a proposed design, the
relevant Foundry files, and acceptance criteria.

Security and correctness constraints for every item:

- keep Foundry dependency-free (standard library only);
- keep existing public APIs source-compatible;
- preserve SQLite and PostgreSQL behaviour and pass both suites;
- add focused tests, `go test -race`, and a benchmark or allocation check;
- keep memory bounded and document any new configuration defaults.

---

## Summary

All items F1–F10 are implemented in v3.18.0 (see `CHANGELOG.md` and the
`v3.18.0` release checklist).

| ID | Priority | Area | Item | Main files |
| --- | --- | --- | --- | --- |
| F1 | High | Templates | Compiled template closures or cached field-access plans | `templates/expr.go`, `templates/render.go`, `templates/template.go` |
| F2 | High | HTTP / CSRF | Lazy, cache-aware CSRF tokens | `csrf/csrf.go`, `middleware/middleware.go`, `middleware/cache.go` |
| F3 | High | Middleware | Lower-allocation request pipeline and response proxy | `foundry.go`, `sessions/sessions.go`, `messages/`, `contrib/auth/` |
| F4 | High | ORM / PostgreSQL | Direct binary row-to-struct scanning with cached scan plans | `orm/scan.go`, `orm/meta.go`, `db/postgres/protocol.go` |
| F5 | Medium | ORM | ORM-level query batching and projection helpers | `orm/queryset.go`, `orm/relations.go`, `db/postgres/batch.go` |
| F6 | Medium | Cache | L1/L2 tiered cache, byte budgets, distributed singleflight | `cache/locmem.go`, `cache/redis.go`, `cache/cache.go` |
| F7 | Medium | PostgreSQL | PgBouncer-safe mode, adaptive pool/backpressure, read-replica consistency | `db/postgres/pool.go`, `db/postgres/conn.go`, `orm/router.go` |
| F8 | Medium | Real-time / jobs | Distributed presence, SSE resume, singleton jobs with lease, graceful drain | `channels/`, `jobs/`, `web/`, `serve` |
| F9 | Medium | Observability | Slow-query log, N+1 detector, DB/cache/pool metrics in Stats/OTel | `observability/`, `orm/`, `db/` |
| F10 | Low | Benchmarks | Regression gates for templates, middleware, ORM and cache | `benchmarks/`, `*_test.go` |

Suggested order: **F1 → F2 → F3 → F4** for single-instance CPU and memory;
then **F7 → F8** as preparation for multiple instances; **F5/F6/F9** can be
done in parallel when their area is touched.

---

## F1. Compiled templates and field-access plans

### Current limitation

`templates/expr.go` resolves object fields with reflection on each render:

- `structFieldIndex` caches only direct exported fields. Promoted fields such
  as `foundry.Model.ID` (embedded through `Model`) return `fieldUnknown` and
  fall back to `reflect.Type.FieldByName` / `FieldByNameFunc` every time.
- `access` calls `reflect.Value.Field(i).Interface()` for every field read.
  That boxes values and allocates, especially for nested structs and loops.
- Each variable/filter chain is interpreted as `varExpr`, `filteredExpr` and
  binary/unary nodes at runtime; `for` loops use reflection to iterate slices.

Applications work around this by passing flat structs and pre-rendered HTML
fragments, which is costly to maintain.

### Proposed work

1. **Cache complete field paths per `(reflect.Type, segment)`**, including
   promoted fields. Store either a direct index or a short index chain
   (`[1, 0]`) and whether a method is needed. Invalidate nothing: types are
   static. Avoid `FieldByName` after the first lookup.
2. **Compile expressions to closures** at parse time:
   - `varExpr.path` → a closure taking `(state, ctx)` that reads fields via
     `reflect.Value.FieldByIndex` with the precomputed index chain;
   - filter chains → nested closures with pre-looked-up filter functions;
   - comparison/boolean expressions → specialised closures for the common
     string/int/bool cases, with a generic fallback.
3. **Precompute loop plans** for `for` nodes: element type, converter and
   `forloop` fields. Avoid allocating a new `map[string]any` per iteration
   when `needsClear` is not required; reuse a pooled frame.
4. **Avoid `Interface()` where possible** for direct values written by
   `writeValue` (for example expose typed fast paths for string, int64,
   bool, time.Time and `*time.Time`).
5. Keep an opt-out/fallback to the current interpreter if a compiled template
   cannot be generated, so custom filters and uncommon expressions keep
   working.

### Relevant code

- `templates/expr.go` (`access`, `structFieldIndex`, `eval`, `evalBinary`)
- `templates/render.go` (`renderNode`, `forNode`, `writeValue`)
- `templates/template.go` (`Template`, render state pool)

### Acceptance criteria

- Existing template tests and app tests pass unchanged, including promoted
  `Model.ID` fields, nil embedded pointers, methods, custom filters and
  `{% include %}` contexts.
- CPU profile on Btrady's catalog/detail template render shows no
  `reflect.(*structType).FieldByName*` calls after warm-up and a measurable
  reduction in allocs/op for loops and nested field access.
- Add `BenchmarkTemplate*` covering a 24-card list with nested fields,
  `{% include %}`, `if`/`for`, filters and escaping.

---

## F2. Lazy, cache-aware CSRF tokens

### Current limitation

`csrf.ProtectWithExempt` generates a random token and writes
`Set-Cookie: csrftoken` on **every** safe GET/HEAD request that has no CSRF
cookie. `middleware.CacheMiddleware` deliberately refuses to cache responses
with `Set-Cookie` or `Vary: Cookie`.

Consequences:

- anonymous catalog/home/detail HTML cannot be cached by a shared reverse
  proxy or Foundry response cache;
- every anonymous GET pays `crypto/rand`, base64 encoding, a header set and a
  cookie parse even when the response has no form;
- benchmarks without a cookie measure worst-case token generation, not normal
  browser traffic.

### Proposed work

1. Split CSRF into two concerns:
   - **verification** of unsafe methods (POST/PUT/PATCH/DELETE) using the
     existing double-submit cookie/header/form fields;
   - **token exposure** only when a template renders `{% csrf_token %}` or a
     handler explicitly asks for a token.
2. In `ProtectWithExempt`, on safe requests:
   - read the existing cookie if present;
   - do not generate or set a cookie unless the request context asks for the
     token;
   - expose a request-scoped `TokenProvider` that lazily generates a token and
     registers a `Set-Cookie` header to be written before the response starts.
3. Make `web.ResponseWriter`/middleware able to add `Set-Cookie` when the lazy
   token is first requested, including when a streaming/SSE response has not
   flushed headers yet. Disallow lazy mutation after headers are sent.
4. Let `middleware.CacheMiddleware` mark responses as cacheable when no token
   was materialised and no session/message cookie was touched. For cached
   pages that do include forms, document token rewrite or exclude those routes.
5. Keep `Secure`, `SameSite`, `HttpOnly` and cookie rotation semantics.

### Relevant code

- `csrf/csrf.go`
- `middleware/middleware.go` (`CSRF`)
- `middleware/cache.go`
- `web/response.go` / response wrapper used by sessions (`sessions/sessions.go`)

### Acceptance criteria

- Anonymous GET pages without a `csrf_token` tag emit no `Set-Cookie` and no
  `Vary: Cookie` and are eligible for the response cache middleware.
- A page rendering `{% csrf_token %}` still gets a valid cookie and token, and
  the following POST passes verification.
- Requests with an existing cookie keep working identically.
- Tests cover: no-cookie GET, cookie GET, form POST, mismatched token, exempt
  routes, streaming/SSE responses, and interaction with response caching.
- Benchmark shows no `crypto/rand` work on public GETs without forms.

---

## F3. Lower-allocation middleware pipeline

### Current limitation

Btrady profiling after local caching shows the dominant Go allocations are
now in the framework pipeline:

- each middleware layer (`Security`, `GZip`, sessions, CSRF, messages, auth,
  router, request-id/metrics) calls `(*http.Request).WithContext` and clones
  the request/header structures;
- `net/http.Header.Clone` and `MIMEHeader.Set` appear in allocation profiles
  on every request;
- session/message/auth middleware allocate proxies and context values even
  when no cookie/message is present.

### Proposed work

1. Introduce a single mutable `RequestState` value stored once in the request
   context. Middleware reads/writes fields (session, user, messages, CSRF
   provider, trace/request ID) instead of chaining `context.WithValue` and
   `r.WithContext` per layer.
2. Return the same `*http.Request` where possible; only clone when handler
   code needs an independent request.
3. Pool per-request header maps/response proxies carefully, with clear
   ownership so handlers cannot retain references after the request. Avoid
   `Header.Clone` when middleware only appends headers.
4. Add fast paths for requests without cookies/session/messages:
   - skip session decode and cookie parsing unless a session is actually read;
   - skip message reads until `messages.Get` is called;
   - avoid `Vary`/cookie mutations for anonymous pages.
5. Ensure SSE/WebSocket/upgrade wrapping keeps `Flusher`, `Hijacker`,
   `Pusher` and `ReaderFrom` support without extra allocation layers where
   possible.

### Relevant code

- `foundry.go` (middleware chain)
- `sessions/sessions.go` (response proxy and lazy load)
- `messages/messages.go`
- `contrib/auth/middleware.go` (or auth package middleware)
- `middleware/security.go`, `middleware/gzip.go`, `middleware/cache.go`
- `web/router.go`

### Acceptance criteria

- `go test -race` passes with concurrent requests and context cancellation.
- `BenchmarkHealthz` and a representative template page show fewer
  allocations/op and no `Request.WithContext`/`Header.Clone` in the hot path
  for requests without cookies.
- SSE, WebSocket upgrade, gzip, static `ReaderFrom` and response-cache tests
  continue to pass.

---

## F4. Direct binary row-to-struct scanning

### Current limitation

PostgreSQL already includes binary decoding, `ScanValues` and fast scalar
assignment, but the ORM still passes through per-row intermediate values and
reflection in the generic path (`orm/scan.go`, `scanFastFields`, `fastAssignValue`).
Complex models or `SelectRelated` still pay per-field allocations in hot
queries.

### Proposed work

1. Add a cached per-model `ScanPlan` on `ModelMeta`:
   - destination field offsets/types;
   - column index mapping for base columns and joined relations;
   - nullability and pointer handling;
   - decoder selected per type once, not per row.
2. Add a PostgreSQL fast path that reads a `DataRow` binary buffer directly
   into the destination struct fields, skipping `[]any` and one `reflect.Value`
   call per field where safe.
3. Keep the current fallback for custom JSON/types, composite keys and
   unsupported shapes.
4. Consider an optional code generator (`foundry gen scan`) later, but the
   runtime cached plan should be the first milestone.

### Relevant code

- `orm/scan.go`, `orm/scan_fast.go` equivalents present in the tree
- `orm/meta.go`, `orm/relations.go`
- `db/postgres/protocol.go`, `db/postgres/conn.go`
- `orm/benchmarks_test.go` / `orm/scan_fast_test.go`

### Acceptance criteria

- All PostgreSQL and SQLite ORM tests pass, including nullable fields,
  `SelectRelated`, custom types, composite keys and `Only`/`Defer`.
- Benchmark for `Listing`/`auth.User` list queries shows fewer allocs/op and
  lower ns/op than v3.17; no per-row `reflect.Value.Interface` on the fast
  path.
- `go test -race` passes; benchmark memory stays flat or lower.

---

## F5. ORM-level batching and projection helpers

### Current limitation

`db/postgres` has `QueryBatch`/`ExecBatch`, but the ORM only exposes
individual `QuerySet` calls. `PrefetchRelated` runs multiple queries
sequentially or through a bounded goroutine fetch; independent sections in a
view cannot be pipelined through the ORM without raw SQL.

### Proposed work

1. Expose an ORM-level `Batch` API that accepts several `QuerySet` operations
   on the same database alias and executes them via `QueryBatch` over one
   connection, scanning results into the requested slices. Fall back to
   sequential execution on SQLite/other engines.
2. Let `PrefetchRelated`/`PrefetchReverse` reuse a batch connection when
   multiple relations are requested.
3. Add projection conveniences:
   - typed `Values`/`Only` helpers for list views;
   - a small `Card`/`Summary` query builder pattern or documented `Only`
     recipe so callers select only columns rendered by templates.
4. Document transaction boundary rules: a batch is not atomic unless wrapped
   in `foundry.Atomic`.

### Relevant code

- `db/postgres/batch.go`
- `orm/queryset.go`, `orm/relations.go`, `orm/reverse.go`
- `orm/executor.go`

### Acceptance criteria

- Batch API verified against PostgreSQL 17; SQLite fallback identical results.
- Benchmarks show reduced round trips for a 3–4 query page and no connection
  pool starvation under concurrent load.
- Errors drain/cancel correctly and leave the connection reusable (existing
  batch contract preserved).

---

## F6. L1/L2 cache, byte budgets and distributed singleflight

### Current limitation

Foundry has `LocMemCache` and `RedisCache`, plus `cache.GetOrSet`, but no
built-in two-level cache. Local caches bound entries, not bytes; large HTML
fragments or lists can grow memory unpredictably. With multiple instances,
every node independently recomputes missing values (cache stampede) and there
is no Pub/Sub invalidation helper.

### Proposed work

1. Add a `TieredCache` implementing `Cache`:
   - L1 local with `MaxBytes`, TTL and LRU/clock eviction;
   - L2 Redis or any `Cache` implementation;
   - configurable promotion on L1 miss;
   - optional negative caching.
2. Add byte-size accounting for values (string/[]byte direct; encoded size
   estimate or required encoder for others) and expose `Stats`:
   entries, bytes, hits/misses, evictions.
3. Add Pub/Sub invalidation via the existing Redis client/broker:
   `tiered.Delete` publishes key/tag invalidation; subscribers delete local
   entries.
4. Add distributed singleflight/locking for `GetOrSet` using Redis locks or
   atomic set-if-absent; local singleflight remains the first line of defence.
5. Provide tag-based invalidation and generation counters to avoid stale
   writes racing invalidation.

### Relevant code

- `cache/cache.go`, `cache/locmem.go`, `cache/redis.go`, `cache/namespace.go`
- `redis/` client, locks and Pub/Sub
- `middleware/cache.go`

### Acceptance criteria

- L1 respects `MaxBytes` under random inserts; memory stays bounded.
- L2 invalidation reaches all subscribers within a bounded time.
- Concurrent `GetOrSet` across simulated nodes executes the loader once or a
  small bounded number of times.
- Redis unavailable degrades to L1/loader without failing requests (configurable).

---

## F7. PostgreSQL scaling: PgBouncer, pool backpressure, read replicas

### Current limitation

`orm/router.go` supports read/write aliases, and the PostgreSQL driver has a
prepared-statement cache, but:

- named prepared statements and session state can conflict with PgBouncer
  transaction pooling;
- the pool has no explicit acquire timeout/queue backpressure policy exposed
  as a first-class setting;
- replica routing lacks helpers for read-after-write consistency, health
  checks and replica fallback.

### Proposed work

1. Add a `PreparedStatements`/`PoolMode` config:
   - `named` (current default), `unnamed` and `disabled` modes for PgBouncer
     transaction pooling;
   - ensure extended-query unnamed statements are reused safely and documented.
2. Add pool queue/backpressure metrics and options:
   - `AcquireTimeout`, `MaxWaiting`, reject-fast error mapped to 503;
   - idle reaper and configurable `MaxIdleConns`/`MaxOpenConns` per alias.
3. Extend router support:
   - `ReadReplicaRouter` helper with explicit opt-in per query/model;
   - transaction always goes to write alias;
   - read-after-write token (e.g. context flag or short window) to route a
     read to primary when needed;
   - replica health check and fallback to primary;
   - document `Using`, `Routed`, `CreateRouted`, `SaveRouted`, `DeleteRouted`
     interactions with relationships and transactions.

### Acceptance criteria

- Integration test through PgBouncer in transaction mode (CI optional job or
  documented compose service) passes prepared queries, transactions and COPY.
- Load test shows bounded wait queue and clean 503 behaviour instead of
  unbounded goroutine growth when DB is saturated.
- Router tests cover primary/replica selection, transactions and fallback.

---

## F8. Distributed real-time, singleton jobs and graceful drain

### Current limitation

`channels` ships in-memory `Hub`, Redis/Postgres brokers, SSE and WebSocket
helpers; `jobs` ships queues and workers. Missing pieces for multiple web
replicas:

- presence/room registry for WebRTC peers and broadcasters (peer messaging
  must reach a specific peer even if it lives on another instance);
- SSE `Last-Event-ID` replay buffers;
- singleton periodic tasks with lease/fencing;
- clean draining across HTTP, SSE and WebSocket connections.

### Proposed work

1. **Distributed room/presence registry**: define a channel/broker contract for
   peer-targeted messages, room membership with heartbeat/TTL and global
   capacity counters. Provide Redis and PostgreSQL implementations; keep
   in-memory implementation for dev/single instance.
2. **SSE resume**: optional per-room ring buffer with monotonic event IDs,
   honour `Last-Event-ID`, replay recent events on reconnect, document memory
   limits.
3. **Singleton job/lease helper** in `jobs` (or a small `jobs/singleton`
   package): acquire lease with TTL, renew while running, release on finish;
   fencing token for writes; compatible with existing `Worker` heartbeat and
   `redis` locks.
4. **Graceful drain**:
   - readiness hook returns 503 while draining;
   - server stops accepting new connections, notifies SSE/WS handlers via
     context, waits for in-flight requests until timeout;
   - expose hooks in `serve`/`web` so apps can close live rooms cleanly.

### Relevant code

- `channels/broker.go`, `channels/redis.go`, `channels/postgres.go`,
  `channels/hub.go`, `channels/sse.go`, `channels/websocket.go`
- `jobs/worker.go`, `jobs/jobs.go`, `redis` locks/leases
- `foundry` serve command / `web` server lifecycle

### Acceptance criteria

- Two-process integration test: client connected to node A receives message
  published on node B by peer/room target; presence expires after crash.
- SSE reconnect with `Last-Event-ID` receives missed events in order.
- Two workers running a periodic singleton task execute it once per lease
  period; lease loss stops work / fences writes.
- Draining node returns 503 on readiness, finishes in-flight requests and
  closes streams within configured timeout.

---

## F9. Observability: slow queries, N+1 detection and internals metrics

### Current limitation

Foundry already has `observability.StatsHandler` (JSON stats) and an OTLP/HTTP
JSON exporter (`observability/otel.go`), plus request metrics. Missing
actionable database/cache detail:

- no slow-query log with optional `EXPLAIN` snapshot;
- no per-request query counter or N+1 detector for development/staging;
- no cache byte/hit/miss metrics or DB pool wait/queue metrics in the standard
  stats payload;
- no per-route template/render timing.

### Proposed work

1. Add a configurable query observer hook in the ORM/database layer that
   receives model/table, SQL shape (redacted args), duration, rows affected,
   pool wait time and connection lifecycle. Keep it nil by default (zero cost).
2. Add a slow-query logger middleware/command option that logs queries above a
   threshold and optionally captures `EXPLAIN (ANALYZE, BUFFERS)` on request
   (rate-limited, disabled in production unless enabled).
3. Add a per-request query tracker and N+1 detector that warns in `Debug` mode
   when the same query shape runs above a threshold with different IDs.
4. Extend `StatsSnapshot`/OTel metrics with:
   - cache memory bytes/entries/evictions per cache;
   - DB pool wait count, wait duration, in-use/idle/max;
   - template render duration/allocations per template name (optional);
   - per-status, per-route latency histograms already present in OTel.
5. Avoid retaining SQL args or high-cardinality values in production metrics;
   document redaction.

### Relevant code

- `observability/stats.go`, `observability/otel.go`
- `orm/executor.go`, `orm/queryset.go`, `db/postgres/conn.go`,
  `db/postgres/pool.go`
- `middleware/` request metrics and `templates/`

### Acceptance criteria

- Hook disabled by default adds no measurable allocations in benchmarks.
- Slow query logs include duration and rows without leaking parameter values.
- N+1 detector has tests with repeated child queries.
- `/stats` or OTLP payload exposes cache bytes and pool wait metrics; tests
  cover zero/empty values and concurrency safety.

---

## F10. Benchmark and regression gates

### Proposed work

1. Add stable microbenchmarks and CPU/allocation profiles for:
   - template render (list page with includes/loops/filters, detail page);
   - middleware chain for anonymous GET with/without cookie;
   - ORM scan for representative models (`auth.User`, Btrady `Listing` with
     `SelectRelated` and `Only`);
   - cache L1/L2 hit/miss and invalidation.
2. Add `go test -bench` comparison guidance and optionally a CI non-regression
   threshold (at least fail on large allocation regressions).
3. Keep the Btrady benchmark commands in the documentation so framework
   changes can be validated end to end against PostgreSQL 17.

---

## Explicitly not planned / already done

- QuerySet copy-on-write, `ForEach`, `Paginate` with `COUNT(*) OVER()`,
  parallel prefetch, `PrefetchReverse`, PostgreSQL `QueryBatch`/`ExecBatch`,
  binary decoding, pooled gzip, lazy session cookies, response cache
  singleflight, static precompression/sendfile, transaction retry, Redis
  client/broker and JSON/OTLP observability are already implemented.
- Redis is optional for a single-instance deployment. L1/L2 and distributed
  coordination are only worth enabling when running multiple app instances.
- Sending email is intentionally outside Btrady/Framework app scope unless a
  dedicated mail client/worker is explicitly requested in the future.
