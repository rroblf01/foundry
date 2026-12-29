# PostgreSQL driver improvements

The built-in PostgreSQL driver is a pure-Go wire-protocol implementation. Profiling Btrady showed that PostgreSQL result processing dominated request CPU, and several allocations happened per protocol message and per row.

## Implemented

### Per-connection read buffer reuse

`(*conn).readMessage` previously allocated a fresh `[]byte` for every backend message. A `SELECT` returning 24 rows made the driver allocate one body slice for the `RowDescription`, one for each `DataRow` and one for `CommandComplete`/`ReadyForQuery`.

The connection now keeps a `readBuf` that grows up to 64 KiB and is sliced to the next message length. Larger frames (for example huge JSON documents or `bytea` values) are allocated per message instead of being pinned in every pooled connection. Callers consume or copy the decoded values before reading the next message, so no body slice escapes the read loop. Custom `TypeDecoder` callbacks receive an owned copy because they could return the raw slice directly.

### One-pass `DataRow` decoding

`readResults` used to call `parseDataRow` to build a `[][]byte` view of the columns and then `decodeRowWithTypes` to build `[]any`. `decodeDataRow` now parses the frame and decodes each column in a single pass, avoiding the intermediate slice of column slices.

`parseDataRow` and `decodeRow` remain available for tests and lower-level callers.

### Row introspection for the ORM

`rows` now implements:

- `RemainingRows() int` so the ORM can preallocate a result slice with the exact capacity and avoid repeated growth/reallocation;
- `ScanValues() ([]any, bool)` so the ORM's fast scanner can assign values directly without building reflection destinations and calling `db.Assign` for every row.

### Shared type catalog and binary results

- Each pool shares one immutable `pg_type` catalog, avoiding a catalog query for every new connection.
- Cached prepared statements derive a per-column result format on their first execution. Common scalar OIDs (bool, int2/4/8, oid, float4/8, text/varchar/bpchar/name/char, bytea, uuid, date, timestamp, timestamptz) use PostgreSQL binary format; custom `TypeDecoder` types and extension/array/numeric/JSON types stay in text format. `Describe Portal` reports the actual per-column formats so decoding selects text or binary accordingly.
- Binary `bytea` values are copied out of the reusable read buffer; UUIDs are formatted canonically; date/timestamp infinity sentinels match text decoding.

### Pipelining

`Pool.QueryBatch`/`ExecBatch` queue several statements into one network flush on a single connection, then drain all responses in order. Each statement has its own `Sync`, so a server error in one item does not desynchronise the connection; all remaining responses are drained before the first error is returned. The batch is not an implicit transaction.

### Verification

- `TestDecodeDataRowMatchesDecodeRow` checks the one-pass decoder against the legacy parser.
- `TestRowsRemainingRowsAndScanValues` covers preallocation metadata and raw row access.
- `TestIntegrationBinaryResults` verifies text first execution and binary second execution for ints, floats, bool, text, bytea, uuid, date and timestamptz.
- `TestIntegrationQueryBatch` verifies `QueryBatch`/`ExecBatch`, error draining and pool reuse.
- Full PostgreSQL integration packages pass against PostgreSQL 17: `go test ./db/postgres ./orm ./testcase` with `TEST_DATABASE_URL`.
- `go test -race` passes on the modified packages.

## Pooling and scaling (v3.18.0)

Added on top of the driver in v3.18.0:

- `PreparedStatements` modes `named`, `unnamed`/`pgbouncer` and `disabled`
  for PgBouncer transaction pooling;
- `AcquireTimeout`, `MaxWaiting`, `ConnMaxLifetime` and `IdleTimeout` with an
  idle connection reaper;
- `ErrPoolTimeout`/`ErrPoolSaturated` mapped to HTTP 503 through
  `errs.ErrOverloaded`;
- pool wait/timeout/saturation metrics via `Pool.Stats()`;
- query/connection lifecycle observer events (`db.QueryEvent`, see
  [observability.md](observability.md));
- `orm.ReadReplicaRouter` with health checks, fallback, read-after-write
  window, `WithPrimaryRead` and `AtomicOn`/`AtomicWrite`.

See [postgresql-scaling.md](postgresql-scaling.md) for configuration details
and examples.

## Future work

- **Server-side cursors**: stream rows directly from the wire for callers that do not need every result buffered; the ORM `ForEach`/`Iterator` already bounds memory with chunked `LIMIT`/`OFFSET` pages.
- **Parameter binary encoding**: encode common query arguments in binary format in addition to binary results.
