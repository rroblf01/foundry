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


## Foundry v3.18.0 benchmarks and allocation gates

The v3.18.0 work added reproducible microbenchmarks in `benchmarks/`:

- `templates_test.go`: list/detail templates with loops, includes, filters,
  escaping and promoted fields;
- `middleware_test.go`: anonymous GET with/without cookies, CSRF, sessions,
  RequestState and gzip;
- `orm_bench_test.go`: `auth.User` and Btrady-like `Listing` queries with
  `SelectRelated` and `Only`, cached scan plans and batch loading;
- `cache_test.go`: locmem, byte-budget eviction, tiered L1/L2 hits and
  Pub/Sub invalidation;
- `alloc_test.go` (`TestAllocationBudgets`): allocation regression limits for
  the hot paths.

Run them with:

```bash
go test ./benchmarks -bench . -benchmem -count=1
go test ./benchmarks -run TestAllocationBudgets -count=1
```

### Btrady upgrade v3.17.0 → v3.18.0 (same binary and database)

Local loopback benchmark against the same PostgreSQL 17 database with ~2,000
active listings, `wrk` 6 s per endpoint, `GOGC=75`, medians of 3 runs:

| Endpoint | v3.17.0 | v3.18.0 | Change |
| --- | ---: | ---: | ---: |
| `GET /mercado/` | 89,981 req/s | 92,381 req/s | +2.7% |
| `GET /` | 93,408 req/s | 94,770 req/s | +1.5% |
| `GET /mercado/?q=...` | 89,583 req/s | 90,247 req/s | +0.7% |
| `GET /mercado/2/` | 104,580 req/s | 108,173 req/s | +3.4% |
| `GET /mercado/` gzip | 55,893 req/s | 56,183 req/s | +0.5% |
| `GET /cuenta/` authenticated | 37,750 req/s | 36,858 req/s | -2.4% |

Sustained catalog memory (3 runs, 6 s load): average RSS 44.4 → 43.7 MiB
(-1.5%), sampled peak 47.2 → 46.2 MiB (-2.2%), VmHWM 48.1 → 47.2 MiB
(-1.8%). Idle RSS remained ~35–36 MiB.

The modest hot-route improvement is expected because Btrady already caches
anonymous and authenticated HTML locally and uses flat card fields; the
v3.18 gains are larger on uncached template/middleware/form paths and dynamic
pages.
