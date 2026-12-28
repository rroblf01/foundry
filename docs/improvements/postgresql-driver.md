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

### Verification

- `TestDecodeDataRowMatchesDecodeRow` checks the one-pass decoder against the legacy parser.
- `TestRowsRemainingRowsAndScanValues` covers preallocation metadata and raw row access.
- Full PostgreSQL integration packages pass against PostgreSQL 17: `go test ./db/postgres ./orm ./testcase` with `TEST_DATABASE_URL`.
- `go test -race` passes on the modified packages.

## Future work

- **Streaming rows**: return a cursor and expose `ForEach`/`QueryEach` so callers that only iterate do not need to retain every decoded row in `[][]any` (the ORM's `ForEach` streams in bounded chunks).
- **Binary result format**: request binary format for common scalar OIDs and decode integers/floats/dates without text parsing.
- **Pipelining/batching**: send independent simple queries in one round trip when a caller submits a batch, reducing latency on pages that issue several small queries.
- **Shared type-catalog cache**: cache `pg_type` metadata across connections in the same process instead of loading it for every new connection.
