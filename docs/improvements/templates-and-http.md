# Templates and HTTP improvements

## Implemented

### Gzip writer pool

`middleware.GZip` created a new `gzip.Writer` with `gzip.NewWriterLevel` on every compressed response. The middleware now keeps a bounded channel pool of writers for its configured level:

- `decide` acquires a writer and calls `Reset(responseWriter)`;
- `close` calls `Close`, resets the writer to `io.Discard` and returns it to the pool if there is a free slot;
- if the pool is empty or full, writers are allocated and left to the garbage collector instead of being retained;
- `GZip.PoolSize` overrides the pool bound (default 8; a negative value disables pooling), so different compression levels never share writers and high-concurrency RSS stays bounded.

A non-pooled fallback is still used if the level is invalid, preserving the uncompressed response behavior.

### Template filter lookups

- `filterCall` now stores a lowercased key computed once at parse time. `applyFilter` no longer lowercases filter names on every render.
- Custom filter lookup uses `Engine.customFilterLower`, avoiding another `strings.ToLower` per filter call while still taking the engine read lock.
- `applyFilter` only allocates the argument slice when the filter actually has arguments.

### Verification

- Existing gzip negotiation, status-preservation, streaming/upgrade tests pass.
- New `TestGZipPoolIsConcurrentSafe` runs compressed responses concurrently and verifies every payload decompresses correctly.
- Template tests and benchmarks pass; the existing template benchmark remains allocation-stable.

## Future work

- **Compiled template renderers**: compile nodes into closures or a compact bytecode to reduce `renderNode` switches and reflection.
- **Per-render state pool**: reuse `renderState`, context maps and loop maps across requests.
- **Pre-resolved filter functions**: embed non-custom filter functions/indices in the AST; keep support for filters added at render time.
- **Static precompression**: generate and serve `.br`/`.gz` assets alongside hashed files and preserve `io.ReaderFrom`/sendfile through middleware wrappers.
- **Lazy session decoding**: decode signed session cookies only when a handler accesses session data; use compact encoding for small cookie payloads.
- **Opt-in response cache**: bounded in-memory cache for anonymous GET responses with `Vary`, session bypass and singleflight to prevent stampedes.
