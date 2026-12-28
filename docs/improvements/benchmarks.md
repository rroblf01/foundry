# Benchmarks and verification

## Btrady + PostgreSQL comparison

To verify the impact of this pass on a real application, two identical Btrady binaries were built:

- **old**: Btrady commit `c5493d1` with Foundry v3.15.1 from the module cache;
- **new**: the same Btrady commit with a local `replace` to this Foundry working tree (the replace is not committed to Btrady).

Both were built with `-tags production -trimpath -ldflags="-s -w"` and run with the same PostgreSQL 17 database on the same host, same environment (`DB_MAX_OPEN_CONNS=20`, `DB_MAX_IDLE_CONNS=20`, `GOMEMLIMIT=256MiB`, `serve --addr 127.0.0.1:8090`).

Database state: 2,003 active listings (plus 3 sold listings) created for the benchmark and E2E data. Tool: `wrk -t4 -c64 -d6s --latency` for catalog and gzip catalog, `-t4 -c32 -d6s` for home, search and detail. Search query matches 100 listings.

| Endpoint | old req/s | new req/s | Change |
| --- | ---: | ---: | ---: |
| `GET /mercado/` | 3,573.88 | **4,112.97** | **+15.1%** |
| `GET /` | 2,776.54 | **3,086.69** | **+11.2%** |
| `GET /mercado/?q=artículo de prueba 01` | 2,657.82 | **2,766.91** | **+4.1%** |
| `GET /mercado/2/` (3-run median) | 5,169.52 | 5,137.41 | -0.6% (noise) |
| `GET /mercado/` with `Accept-Encoding: gzip` | 2,360.00 | **3,911.96** | **+65.8%** |

Notes:

- The gzip run benefits most from the writer pool; compressed responses still trade CPU for bandwidth.
- Detail-page performance is unchanged within run-to-run noise, as expected: it is dominated by the template and several small queries rather than row scanning.
- RSS after the measurement sequence was ~69 MiB for old and ~97 MiB for new before the bounded-pool follow-up (Go GC headroom and unbounded gzip writer retention under 64 concurrent requests); the default pool is now bounded to 8 writers (`GZip.PoolSize`), retaining only a few MiB while preserving the pool benefit.
- These are single-host loopback measurements, not production capacity guarantees.

## Test verification

- Foundry: `go vet ./...`, `go test ./... -count=1` and `go test -race` on the modified packages pass.
- PostgreSQL integration: `TEST_DATABASE_URL=... go test ./db/postgres ./orm ./testcase -count=1` passes against PostgreSQL 17.
- Btrady with local Foundry replacement: full app tests pass (SQLite and PostgreSQL suites checked separately).
- New unit tests: `TestDecodeDataRowMatchesDecodeRow`, `TestRowsRemainingRowsAndScanValues`, `TestGZipPoolIsConcurrentSafe`, `TestScanFastValuesSupportsForeignKeysAndPointers`, `TestQuerySetCopyOnWriteIsolation`, `TestPaginateWindowCount`, `TestParallelAndBatchedPrefetch`, `TestPrefetchReverseBatchesChildren`, `TestCacheMiddlewareSingleflightMiss`, `TestGetOrSetCoalescesConcurrentMisses`, `TestCookieSessionDecodesLazily`, `TestStaticServerServesPrecompressedVariants`, `TestAtomicRetryRetriesSerializationFailures`, `TestStatsHandler`.
- PostgreSQL 17 integration: `TestIntegrationPaginatePostgres`, `TestIntegrationBinaryResults`, `TestIntegrationQueryBatch` and the full `./db/postgres` and `./orm` suites pass with `TEST_DATABASE_URL`.

## Correctness and memory follow-up

- `TestReadMessageReusesBoundedBuffer` and `TestReadMessageDoesNotRetainHugeBody` verify that normal frames reuse the per-connection buffer while oversized frames are not pinned in pooled connections.
- `TestCustomTypeDecoderDoesNotAliasReadBuffer` verifies custom decoders receive an owned copy, preventing the next message from overwriting returned values.
- `TestGZipPoolSizeIsBounded` verifies the configurable writer pool bound and concurrent compressed responses. A bounded default of 8 writers retains at most a small fraction of the ~45.7 MiB heap needed by 64 concurrent writers.
