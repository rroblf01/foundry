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

## Future work

- **Copy-on-write QuerySet builder**: chain methods currently call `Clone` and copy condition/order slices on every call. A builder that only copies when sharing a queryset would cut allocations on every page query.
- **Single-query pagination**: add `Paginate`/`Page` using `COUNT(*) OVER()` on PostgreSQL and a portable fallback, avoiding one round trip for count + page.
- **Parallel prefetch**: execute `PrefetchRelated` targets concurrently and support reverse foreign-key prefetching in batch.
- **Streaming row callbacks**: scan each row directly into a model and call a callback, avoiding retention of all rows for exports and reports.
- **Reusable scan plans**: cache field offsets, destination kinds and column indexes per model/field set to reduce reflection work even on the generic fallback.
