# Cache improvements

Implemented in Foundry v3.18.0 on top of the v3.16/v3.17 cache backends
(`LocMemCache`, file/database/memcached/Redis, namespaces, atomic counters,
`GetOrSet` and response caching).

## Byte-bounded local cache

`cache.LocMemCache` added `MaxBytes` alongside `MaxEntries`:

- every entry stores an estimated byte size (`estimateValueSize` covers strings,
  byte slices, numbers, booleans, times and common collection/map shapes);
- inserts check both limits and evict least-recently-used entries via an access
  sequence counter until the new entry fits;
- entries larger than the budget are not retained;
- `CacheStats` reports entries, bytes, evictions, hits, misses and hit rate;
- `MaxBytes <= 0` keeps the previous entries-only behaviour.

This lets applications cache HTML fragments, model lists or computed summaries
without relying on entry counts, which badly underestimate large strings and
slices.

## Tiered L1/L2 cache

`cache.TieredCache` (in `cache/tiered.go`) composes a local `LocMemCache` with
any L2 `Cache` (typically `RedisCache`):

- `NewTieredCache(l1, l2)` defaults to `Promote: true`: values fetched from L2
  are copied into L1 with `LocalTimeout` clamping the local TTL;
- `StrictL2` controls whether L2 failures propagate or degrade to L1 + loader
  (the default is graceful degradation, tracked in `l2Errors`);
- bulk methods (`GetMany`, `SetMany`, `DeleteMany`) batch missing keys to L2;
- key mutations (`Set`, `Delete`, bulk variants) publish invalidations when
  `InvalidationClient` is configured;
- `Stats()` returns `TieredStats` with L1/L2 hits, misses, promotions, bytes,
  entries, evictions and L2 errors.

### Cross-instance invalidation

`TieredCache.SubscribeInvalidation(ctx)` subscribes to Redis Pub/Sub (channel
`InvalidationChannel`, default `foundry:cache:invalidate`) and removes
published keys from the local L1 of every node. The returned function stops
the goroutine and closes the subscription. `Delete`/`Set` publish the modified
keys; bulk variants publish their key sets.

### Distributed singleflight

`TieredCache.GetOrSetDistributed(ctx, key, timeout, compute)`:

1. checks L1, then L2;
2. uses local singleflight first;
3. when the local loader misses, coordinates through `LockClient` (Redis):
   one node computes while others wait up to `LockWait` and then re-read the
   cache;
4. stores the computed value in L1/L2 and releases the lock.

Zero `LockClient` keeps the local-only behaviour. Lock TTL and wait are
configurable so a crashed leader cannot block the cluster forever.

## Verification

- `cache/tiered_test.go`: L1/L2 promotion, failure fallback, byte budgets,
  Pub/Sub invalidation and distributed singleflight behaviour.
- `benchmarks/cache_test.go`: allocation/throughput benches for local,
  tiered and invalidation paths.
- `TestAllocationBudgets` in `benchmarks/alloc_test.go` guards regressions.

## Operational notes

- Tiered cache is only worthwhile with multiple instances or when L2 Redis is
  already present; for a single instance a byte-bounded `LocMemCache` avoids
  network hops entirely.
- Register the cache as a provider in `observability.StatsOptions.Caches` or
  `Exporter.Caches` to export bytes/entries/evictions/hits in JSON and OTLP
  metrics.
