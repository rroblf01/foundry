# ORM improvements

## Implemented

### Fast scalar scanning for foreign keys and nullable pointers

`scanFastValues` previously rejected every relation field and every pointer field, falling back to reflection destinations (`scanDestinations` + `rows.Scan`) for most real models.

The fast scanner now:

- scans a `ForeignKey`/`OneToOne` with a single integer primary key directly into the embedded `ID` field;
- supports pointer fields such as `*time.Time` and `*string`, allocating or clearing the destination as needed;
- still returns `(false, nil)` for JSON columns, custom named types, composite keys and unsupported shapes, so the generic path remains the safety net.

This path is used by PostgreSQL because its rows implement `ScanValues`, and continues to work with SQLite's raw rows.

### Joined fast path for `SelectRelated`

`scanJoinedFast` handles rows returned by `SelectRelated` when all selected columns are supported scalar/FK/pointer fields. It attaches related models and links `FK.Value` exactly like the generic `scanJoined` path. If any column needs the generic reducer (JSON, composite relation, custom scanner), the method returns `false` and the existing generic path runs; partial assignments are overwritten safely.

### Exact row preallocation

`QuerySet.All` now gets `RemainingRows()` from PostgreSQL and allocates the destination slice with the exact row count. This avoids repeated reallocations of potentially large structs while scanning a page.

### Verification

- Existing ORM/relation integration tests pass on SQLite and PostgreSQL.
- New `TestScanFastValuesSupportsForeignKeysAndPointers` covers integer FKs, nullable time/string pointers, NULLs and unsupported-field fallback.
- `go test -race ./orm` passes.

### Copy-on-write QuerySet chains

`QuerySet.Clone` now copies only the small struct header and shares immutable slices. Chain methods copy just the slice they extend, so a page that only adds filters or ordering no longer copies every relation, grouping and set-operation slice. Join alias maps are cloned before any join-chain filter mutates them.

### Streaming callbacks

`QuerySet.ForEach(ctx, fn, chunkSize...)` and `Iterator.ForEach(fn)` stream rows through the existing chunked `Iterator` without materialising the whole result. Returning `ErrStopIteration` stops early without an error.

### Single-query pagination

`QuerySet.Paginate(ctx, page, perPage)` projects `COUNT(*) OVER ()` with the page columns and hides the extra column from the model scanner. PostgreSQL, SQLite and MySQL return page and total in one round trip; page requests past the end fall back to a count. `DISTINCT`, grouping and set operations fall back to the portable two-query path to preserve semantics.

### Parallel, batched and reverse prefetch

`PrefetchRelated` validates and deduplicates targets, runs independent relations concurrently with a concurrency cap of four, and batches many-to-many loading into two queries (join links + targets) instead of one query per owner. `PrefetchReverse[Child](ctx, parents, relatedName)` loads reverse-FK children for an entire parent slice in one query and groups them by parent integer primary key.

### Retry and concurrency helpers

`AtomicRetry` / `AtomicRetryPolicy` retry a whole top-level transaction on PostgreSQL serialization/deadlock codes, MySQL deadlock/lock-timeout codes and common SQLite lock errors, with capped exponential backoff and context cancellation. Nested calls stay inside the caller's transaction. `Filter("Relation__in", values)` is also supported for direct foreign-key membership.

## Implemented in v3.18.0

### Cached scan plans and fast joined-row attach

`ModelMeta` caches a `ScanPlan` per model/field selection containing field
offsets, destination kinds, column mapping and decoder choice, so hot queries
do not rebuild reflection metadata per row. Joined rows from `SelectRelated`
attach related models directly through the fast path when all columns are
supported scalars/FKs/pointers, with the generic reducer as fallback for JSON,
custom types, composite keys and unsupported shapes.

### ORM-level batching and projections

- `orm.Batch(ctx, items...)` pipelines multiple `NewBatchQuery[T](qs)`
  operations over PostgreSQL `QueryBatch` on one connection and scans results
  into each item; SQLite and unsupported engines fall back to sequential
  execution with identical results.
- `orm.Pluck[V](ctx, qs, column)` extracts a single typed column without
  loading full models (projection helper for lists/IDs/`IN` lookups).
- `QuerySet.Only`/`Defer` projections work with the cached scanner and batch
  API; errors from any batch item are propagated after draining the connection
  safely.

### Read/write routing helpers

Router integration now includes `ReadDatabaseForContext`,
`QuerySet.RoutedContext`, `WithPrimaryRead`, `AtomicOn` and `AtomicWrite`
(see [postgresql-scaling.md](postgresql-scaling.md)). These make read replica
routing and transaction pinning explicit without changing existing queryset
semantics.

### Verification

- `orm` scan/join/batch tests cover fast plans, fallback types, projection
  columns and batch error draining.
- PostgreSQL integration tests exercise `Batch` pipelining and
  `ReadAfterWrite`/replica fallback.
- `benchmarks/orm_bench_test.go` compares `auth.User` and `Listing`
  `SelectRelated`+`Only` scans and enforces allocation budgets.

## Future work

- **Keyset/cursor pagination** (`After`/cursor helpers) to avoid deep `OFFSET`
  costs; see [future-work.md](future-work.md).
- **Request-scoped DataLoader / identity map** for automatic query coalescing.
- **Server-side cursors** and binary parameter encoding are tracked in
  [postgresql-driver.md](postgresql-driver.md).
