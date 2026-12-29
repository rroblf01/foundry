# Performance backlog

Every item identified by the Btrady/PostgreSQL profiling pass is implemented
in v3.18.0 and covered by tests. Original designs are preserved in
[`README.md`](https://github.com/rroblf01/foundry/blob/main/docs/improvements/README.md); optional post-v3.18 ideas are in
[`future-work.md`](future-work.md).

| Priority | Improvement | Status | Implementation |
| --- | --- | --- | --- |
| P0 | QuerySet copy-on-write builder | Done | `orm/queryset.go` |
| P0 | Streaming row API / `ForEach` | Done | `orm/iterator.go` chunked `ForEach` + early stop |
| P0 | `Paginate` with `COUNT(*) OVER()` | Done | `orm/paginate.go` with portable fallback |
| P1 | Parallel `PrefetchRelated` and reverse-FK prefetch | Done | bounded parallel prefetch, batched M2M, `orm.PrefetchReverse` |
| P1 | PostgreSQL pipelining/batching | Done | `db/postgres/batch.go` `QueryBatch`/`ExecBatch` |
| P1 | Binary result decoding and shared type catalog | Done | `db/postgres/protocol.go`, shared pool catalog |
| P1 | Compiled template closures / pooled render state | Done | `templates/expr.go`, `templates/template.go` |
| P1 | Bounded gzip pool | Done | `middleware/gzip.go` `GZip.PoolSize` |
| P2 | Lazy session cookie decoding | Done | `sessions/sessions.go` |
| P2 | Opt-in response/fragment cache with singleflight | Done | `middleware/cache.go`, `cache.GetOrSet` |
| P2 | Precompressed static assets + sendfile preservation | Done | `contrib/staticfiles`, `web/static.go` |
| P2 | Transaction retry helper / row-level locking recipes | Done | `orm/retry.go`, `SelectForUpdate*` |
| P2 | Cache/DB/metrics dashboards | Done | `observability.StatsHandler`, `Stats()` providers |
