# PostgreSQL pooling, PgBouncer and read replicas

Implemented in Foundry v3.18.0. Protocol-level result decoding and pipelining
are described in [postgresql-driver.md](postgresql-driver.md); this page
covers pool control and horizontal scaling.

## PgBouncer-safe prepared statements

`db/postgres.Config.PreparedStatements` (also parsed from the DSN as
`prepared_statements=`) accepts:

- `named` (default): per-connection named prepared statements with
  `StatementCacheSize` (default 64, negative disables);
- `unnamed`: extended-protocol unnamed statements, safe under PgBouncer
  transaction pooling;
- `pgbouncer` (alias for `unnamed`);
- `disabled`: simple protocol queries with no prepared statements.

This avoids cross-transaction prepared-statement collisions when PostgreSQL
connections are multiplexed by PgBouncer.

## Pool backpressure, timeouts and idle reaping

New `db/postgres.Config` fields:

- `AcquireTimeout`: bounds waiting for a free connection and returns
  `ErrPoolTimeout` instead of waiting for the request deadline;
- `MaxWaiting`: bounds concurrent callers waiting for a connection and fails
  fast with `ErrPoolSaturated`;
- `ConnMaxLifetime` and `IdleTimeout`: periodic idle reaper closes stale
  connections so pools shrink after traffic spikes.

`ErrPoolTimeout` and `ErrPoolSaturated` wrap `errs.ErrOverloaded`, which the
HTTP layer maps to **503 Service Unavailable**. `Pool.Stats()` now includes
wait count/duration, acquire count, idle/in-use/open/max connections, pool
timeouts and saturated rejections.

## Read replicas and consistency routing

`orm.ReadReplicaRouter` (created with `NewReadReplicaRouter(primary, replicas...)`)
extends the existing `orm.Router` interface with:

- round-robin read routing across configured replicas with health checks and
  automatic fallback to the primary;
- write routing always to the primary;
- `ReadAfterWrite` window: after a routed write to a model, reads for that
  model stay on the primary for the configured duration;
- `WithPrimaryRead(ctx)` forces a single read to the primary (for example
  immediately after a transaction);
- `QuerySet.RoutedContext(ctx)` and `ReadDatabaseForContext(ctx, model)`
  combine the router with the context override;
- `InvalidateHealth()` forces the next read to probe replica health again.

Transaction helpers:

- `AtomicOn(ctx, alias, fn)` runs a transaction on an explicit database alias;
- `AtomicWrite(ctx, fn)` always uses the write/primary alias for writes;
- existing `Routed`, `CreateRouted`, `SaveRouted`, `DeleteRouted` use the
  registered router for the current context.

### Usage sketch

```go
replicaRouter := orm.NewReadReplicaRouter("default", "replica1", "replica2")
replicaRouter.ReadAfterWrite = time.Second
orm.RegisterRouter(replicaRouter)

rows, err := orm.Objects[market.Listing]().RoutedContext(ctx).All(ctx)
// In a handler after a write:
fresh, err := orm.Objects[market.Listing]().RoutedContext(orm.WithPrimaryRead(ctx)).All(ctx)
```

### Verification

- `db/postgres/pool_stats_test.go`: timeout/saturation errors, wait stats,
  idle reaper and Stats() counters.
- `orm/router_test.go`: replica selection, health fallback, read-after-write
  window and `WithPrimaryRead`.
- `orm/atomic` tests cover `AtomicOn`/`AtomicWrite`.
- Integration tests run against PostgreSQL 17 with `TEST_POSTGRES_DSN` or
  libpq-style configuration; PgBouncer mode is covered by prepared-statement
  protocol tests.
