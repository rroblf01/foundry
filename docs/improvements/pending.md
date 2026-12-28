# Pending performance backlog

Ordered by expected impact for PostgreSQL-backed applications. Items marked "future work" in the area pages are not implemented yet.

| Priority | Improvement | Expected effect | Notes |
| --- | --- | --- | --- |
| P1 | Parallel `PrefetchRelated` and reverse-FK prefetch | Less page latency on nested lists | Batch queries with bounded concurrency. |
| P1 | PostgreSQL pipelining/batching | Fewer round trips for multi-query pages | Keep transaction semantics explicit. |
| P1 | Binary result decoding and shared type catalog | Less parsing/startup cost per connection | Keep text decoding as fallback for extension types. |
| P1 | Compiled template closures / pooled render state | Higher template throughput, lower GC | Preserve custom tags/filters and error line reporting. |
| P2 | Lazy session cookie decoding | Faster anonymous requests | Keep permission/session semantics unchanged. |
| P2 | Opt-in response/fragment cache with singleflight | Higher catalog throughput | Must honor cookies, `Vary`, CSRF and invalidation rules. |
| P2 | Precompressed static assets + sendfile preservation | Faster static delivery, lower CPU | Hashed static files already exist. |
| P2 | Transaction retry helper / row-level locking recipes | Higher write concurrency without global locks | Help applications replace process-wide mutexes. |
| P2 | Cache/DB/metrics dashboards | Better capacity tuning | Expose pool stats, heap, GC and cache hit rates. |
