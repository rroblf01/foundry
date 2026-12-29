# PostgreSQL fields

The `contrib/postgres` package adds array, hstore and range values on top of
Foundry's typed ORM. The underlying PostgreSQL driver already speaks arrays,
hstore and ranges; this package supplies Go value types, parsing, migrations
and lookup helpers.

## 1. Arrays

```go
type Post struct {
    orm.Model
    Tags postgres.Array[string] `foundry:"ArrayField,base_type=text"`
}
```

- `base_type` selects the PostgreSQL element type (`text`, `int4`, `uuid`, ...).
- `Array[T]` is a named slice and works with the driver's array encoder.
- Lookups:

```go
posts, err := orm.Objects[Post]().ArrayContains("Tags", []string{"go"}).All(ctx)
overlap, err := orm.Objects[Post]().ArrayOverlap("Tags", []string{"go", "sql"}).All(ctx)
```

## 2. HStore

```go
type Post struct {
    orm.Model
    Attrs postgres.HStore `foundry:"HStoreField"`
}
```

`HStore` is `map[string]string`, marshals to the hstore text format and scans
both map and text results. Queries use `HStoreContains` (`@>`):

```go
posts, err := orm.Objects[Post]().HStoreContains("Attrs", postgres.HStore{"team": "core"}).All(ctx)
```

Enable the extension once per database:

```sql
CREATE EXTENSION IF NOT EXISTS hstore;
```

## 3. Ranges

```go
type Booking struct {
    orm.Model
    Span postgres.IntRange      `foundry:"RangeField,range_type=int4range"`
    When postgres.DateTimeRange `foundry:"RangeField,range_type=tstzrange"`
}
```

`IntRange` and `DateTimeRange` expose `Lower`, `Upper`, `LowerInc`, `UpperInc`
and `Empty`, marshal to PostgreSQL range literals and parse range results.
`RangeContains` uses `@>`:

```go
bookings, err := orm.Objects[Booking]().RangeContains("Span", postgres.IntRange{
    Lower: 5, Upper: 6, LowerInc: true,
}).All(ctx)
```

Supported range types include `int4range`, `int8range`, `numrange`, `daterange`
and `tstzrange`; use the matching Go type (`IntRange`, `DateTimeRange`).

## 4. Migrations and other backends

`migrations.Detect` maps these tags to PostgreSQL columns (`text[]`, `hstore`,
`int4range`, `tstzrange`, ...). SQLite stores them as `TEXT` and MySQL as JSON
or `VARCHAR`, so portable schemas should prefer PostgreSQL for these fields.

## 5. Limits

The package stores values as PostgreSQL text representation. It does not expose
array subscripting, GIN index helpers or every range operator; use raw SQL for
advanced operators. `hstore` requires the extension and the usual privileges.

## 6. PgBouncer, pool pressure and read replicas

The PostgreSQL driver supports PgBouncer transaction pooling and explicit pool
backpressure through `db/postgres.Config` or PostgreSQL `Options`/DSN query
parameters:

```go
Options: map[string]string{
    "prepared_statements": "unnamed", // named (default), unnamed, disabled or pgbouncer
    "acquire_timeout":     "2s",      // wait bound; ErrPoolTimeout wraps ErrOverloaded
    "max_waiting":         "64",      // reject-fast bound; ErrPoolSaturated wraps ErrOverloaded
    "idle_timeout":        "5m",      // closes idle connections beyond this age
},
MaxOpenConns: 20,
MaxIdleConns: 10,
```

When configuring the ORM through `foundry.Database`, size the pool with
`MaxOpenConns`/`MaxIdleConns` (and `ConnMaxLifetime`); `pool_max_conns`,
`pool_max_idle` and `connect_timeout` are only parsed by the lower-level
`db/postgres.ParseDSN`/`Config` API and are not forwarded from
`foundry.Database.Options`.

- `named` caches named prepared statements per connection. With PgBouncer in
  transaction mode use `prepared_statements=unnamed` (or `disabled`/`pgbouncer`): the
  extended protocol uses unnamed statements/portals so pooled server
  connections never collide on statement names. Transactions and `COPY` work in
  transaction mode.
- Defaults: `named`, no acquire timeout (request context deadline applies),
  unlimited waiting callers, idle reaper off, max open 10/max idle 5.
- Pool `Stats()` reports `waiting`, `maxWaiting`, `poolTimeouts` and
  `saturatedCount`. When a handler returns an error wrapping
  `errs.ErrOverloaded` (including pool timeout/saturation), `web.ServerError`
  writes `503 Service Unavailable` with `Retry-After`.
- `orm.ReadReplicaRouter` routes reads round-robin across healthy replicas and
  writes to the primary, with a per-model read-after-write window and cached
  `HealthCheck` fallback:

```go
router := orm.NewReadReplicaRouter("primary", "replica1", "replica2")
router.ReadAfterWrite = 2 * time.Second
router.HealthCheck = func(alias string) bool { return pingAlias(alias) == nil }
orm.RegisterRouter(router)

query := orm.Objects[Post]().RoutedContext(r.Context()) // replica unless recently written
fresh := orm.Objects[Post]().RoutedContext(orm.WithPrimaryRead(r.Context())) // force primary
err := orm.AtomicWrite(ctx, "posts", func(ctx context.Context) error { // primary tx
    // CreateRouted/SaveRouted/DeleteRouted and all reads inside use the tx
    return orm.CreateRouted(ctx, &Post{...})
})
```

Transactions always run on a primary/write connection: `Atomic` selects a
registered `ReadReplicaRouter.Primary`, while `AtomicOn(alias, fn)` targets an
explicit alias and `AtomicWrite(model, fn)` resolves `WriteDatabaseFor(model)`.
Inside a transaction every ORM call (including `Routed`, `SelectRelated`,
`PrefetchRelated` and relation loads) uses that transaction alias; relation
fields without `SelectRelated` then issue their lazy load on the same database.
Outside transactions `Routed` / `RoutedContext` route the root query and all
`SelectRelated`/`PrefetchRelated` batches on the selected read alias; use
`WithPrimaryRead` for immediate read-your-writes outside the short write window.
