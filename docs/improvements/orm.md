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

## Future work

- **Parallel prefetch**: execute `PrefetchRelated` targets concurrently and support reverse foreign-key prefetching in batch.
- **Reusable scan plans**: cache field offsets, destination kinds and column indexes per model/field set to reduce reflection work even on the generic fallback.
