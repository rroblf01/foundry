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
- `applyFilter` only allocates the argument slice when the filter actually has arguments; filters with no arguments share an empty non-nil slice.

### Pooled render state

`Template.Render` acquires a `renderState` from a per-engine `sync.Pool` and releases it (clearing filters, overrides, block frames, cycles and ifchanged maps) after rendering. Concurrent template renders reuse state objects without sharing mutable maps.

### HTTP cache and static delivery

- `CacheMiddleware` coalesces concurrent cache misses with an in-flight group, keys entries by URL and `Accept-Encoding`, rejects unmodelled `Vary` dimensions, and writes the leader response directly to waiters.
- `cache.GetOrSet` coalesces concurrent computations for the same cache/key.
- `StaticServer` negotiates precompressed `.br`/`.gz` variants with `Vary: Accept-Encoding` while serving through `*os.File` so `io.ReaderFrom`/sendfile remains available; symlinked variants cannot escape `StaticRoot`.
- Signed-cookie sessions decode lazily on first access, avoiding HMAC/base64/JSON work for requests that never touch the session.

### Verification

- Existing gzip negotiation, status-preservation, streaming/upgrade tests pass.
- New `TestGZipPoolIsConcurrentSafe` runs compressed responses concurrently and verifies every payload decompresses correctly.
- Template tests and benchmarks pass; the existing template benchmark remains allocation-stable.

## Implemented in v3.18.0

### Compiled template expressions and cached access plans

- Template expressions are compiled to closures at parse time instead of
  dispatching through `renderNode` switches on every render.
- Field access plans are cached by `(reflect.Type, path segment)` and include
  promoted fields such as embedded `Model.ID`; rendering uses
  `FieldByIndex` with the precomputed chain instead of repeated
  `FieldByName`/`FieldByNameFunc` reflection lookups.
- Loop frames and loop-variable maps are pooled and reused; the render state
  pool clears overrides, cycles and ifchanged maps between renders.
- Scalar values (strings, integers, booleans, times) are written through
  typed fast paths without unnecessary boxing through `interface{}`.
- `Engine.EnableTemplateStats(true)` records per-template render count,
  duration and allocations for profiling (`Engine.Stats()` /
  `ResetTemplateStats()`).

### Lazy CSRF and minimal `Vary` headers

- `csrf.ProtectWithExempt` no longer generates a token or writes
  `Set-Cookie: csrftoken` on safe GET/HEAD requests unless a token is actually
  requested by a handler or `{% csrf_token %}` template tag.
- Token exposure uses `csrf.TokenProvider` / `TemplateTokenValue`: the cookie
  is committed through a lazy response writer before headers are sent, and
  streaming/Hijacker/Pusher/ReaderFrom interfaces are preserved.
- Requests that do not touch CSRF emit no `Set-Cookie` or `Vary: Cookie`, so
  anonymous pages without forms are eligible for shared response caches.
- Signed-cookie sessions only add `Vary: Cookie` when the session is actually
  decoded/used; anonymous pages avoid session work entirely.

### Lower-allocation request pipeline

- `web.RequestState` stores middleware values once per request
  (`Get`/`Set`/`Delete`, `EnsureState`, `WithRequestState`) instead of
  chaining `context.WithValue` + `r.WithContext` in every layer.
- Sessions, CSRF, messages, authentication and request tracing reuse the
  shared request state where possible.
- The router pools response recorders/context maps; middleware avoids
  `Header.Clone` on the common path and only allocates buffers when a handler
  writes.
- All middleware wrappers preserve `Flusher`, `Hijacker`, `Pusher`,
  `ReaderFrom` and `Unwrap` capabilities for SSE, WebSocket, gzip and sendfile.

### Verification

- Template unit tests and the new template microbenchmarks cover promoted
  fields, nested lists, includes, filters and autoescaping.
- `csrf` tests cover lazy cookie emission, form token validation, exempt
  routes and streaming responses.
- Middleware benchmarks in `benchmarks/middleware_test.go` cover anonymous GET
  with and without cookies; `TestAllocationBudgets` guards regressions.
- Full SQLite/PostgreSQL suites and Btrady E2E with axe pass in CI.

## Future work

- **Template-to-Go code generation / typed contexts** and other optional
  follow-ups are listed in [future-work.md](future-work.md).
- **Brotli encoding**: serve existing `.br` assets; generating brotli would
  require an in-tree encoder (stdlib only has gzip).
