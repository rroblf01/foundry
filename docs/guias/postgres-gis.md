---
description: Take advantage of arrays, HStore, ranges, pg_trgm, pgvector and PostGIS with typed fields, migrations and spatial lookups.
---

# PostgreSQL and GIS

> Take advantage of arrays, HStore, ranges, pg_trgm, pgvector and PostGIS with typed fields, migrations and spatial lookups.

See [PostgreSQL fields](../postgres.md) and [GIS](../gis.md) for the dedicated reference pages.

!!! abstract "Files you are going to create or modify"
    - `settings.go` — configures `EnginePostgres` with host, user, password and options.
    - `blog/models.go` — fields from `contrib/postgres` and `contrib/gis`.
    - `blog/migrations/` — migrations with native PostgreSQL/PostGIS types.
    - `blog/views.go` — `ArrayContains`, `HStoreContains`, `RangeContains`, spatial and search lookups.

## 1. Configuring PostgreSQL

```go
settings := foundry.Settings{
    SecretKey: os.Getenv("FOUNDRY_SECRET_KEY"),
    Databases: map[string]foundry.Database{
        "default": {
            Engine:   foundry.EnginePostgres,
            Name:     "miapp",
            User:     "miapp",
            Password: os.Getenv("DB_PASSWORD"),
            Host:     "127.0.0.1",
            Port:     5432,
            Options:  map[string]string{"sslmode": "disable"},
        },
    },
}
```

The driver supports a pool with `Stats()`, prepared statements, text/binary COPY, LISTEN/NOTIFY, query cancellation, extended types, `pg_trgm`, `pgvector` and GIN/GiST/HNSW indexes.

### PgBouncer, backpressure and replicas

In `Options` you can adjust `prepared_statements` (`named` by default, `unnamed` or `disabled`/`pgbouncer` for PgBouncer in transaction mode), `acquire_timeout`, `max_waiting`, `idle_timeout`, `statement_cache_size` and `application_name`; the pool size is configured with `MaxOpenConns`/`MaxIdleConns` on `Database`. Wait limits produce `ErrPoolTimeout`/`ErrPoolSaturated` (wrapped in `errs.ErrOverloaded`) which `web.ServerError` turns into 503 with `Retry-After`; `Stats()` exposes queueing, timeouts and saturation.

`orm.NewReadReplicaRouter(primary, replicas...)` distributes reads across healthy replicas, falls back to the primary if they fail, applies a `ReadAfterWrite` window per model and lets you force the primary with `orm.WithPrimaryRead(ctx)` and `RoutedContext(ctx)`. `Atomic` starts on the router's primary; use `AtomicOn(ctx, alias, fn)`/`AtomicWrite(ctx, model, fn)` for explicit aliases. Inside a transaction all reads, `SelectRelated`, `PrefetchRelated` and routed helpers use the write connection; outside it they follow the selected read alias.

## 2. Arrays, HStore and ranges

```go
import "github.com/rroblf01/foundry/v3/contrib/postgres"

type Articulo struct {
    foundry.Model
    Tags  postgres.Array[string] `foundry:"ArrayField,base_type=text"`
    Attrs postgres.HStore        `foundry:"HStoreField"`
    Span  postgres.IntRange      `foundry:"RangeField,range_type=int4range"`
    When  postgres.DateTimeRange `foundry:"RangeField,range_type=tstzrange"`
}

// Required extensions:
// CREATE EXTENSION IF NOT EXISTS hstore;

articulos, err := foundry.Objects[Articulo]().
    ArrayContains("Tags", []string{"go"}).All(ctx)
solapados, err := foundry.Objects[Articulo]().
    ArrayOverlap("Tags", []string{"go", "sql"}).All(ctx)
core, err := foundry.Objects[Articulo]().
    HStoreContains("Attrs", postgres.HStore{"team": "core"}).All(ctx)
rango, err := foundry.Objects[Articulo]().
    RangeContains("Span", postgres.IntRange{Lower: 5, Upper: 6, LowerInc: true}).All(ctx)
```

Migrations generate native PostgreSQL types; on SQLite they are stored as `TEXT` and on MySQL as JSON/VARCHAR. `IntRange`/`DateTimeRange` have `Lower`, `Upper`, `LowerInc`, `UpperInc` and `Empty`; `int4range`, `int8range`, `numrange`, `daterange` and `tstzrange` are available.

## 3. PostGIS and spatial lookups

```go
import "github.com/rroblf01/foundry/v3/contrib/gis"

type Lugar struct {
    foundry.Model
    Nombre   string       `foundry:"CharField,max_length=100"`
    Ubicacion gis.Geometry `foundry:"PointField,srid=4326"`
    Area     gis.Geometry `foundry:"GeometryField,srid=4326"`
}

// SQL: CREATE EXTENSION IF NOT EXISTS postgis;

punto := gis.PointAt(1, 1, 4326)
poligono := gis.Polygon([][]gis.Point{{{X: 0, Y: 0}, {X: 0, Y: 4}, {X: 4, Y: 4}, {X: 4, Y: 0}}}, 4326)

dentro, err := foundry.Objects[Lugar]().Filter("Ubicacion__within", poligono).All(ctx)
cerca, err := foundry.Objects[Lugar]().Filter("Ubicacion__distance_lte",
    orm.Distance{Geometry: punto, Value: 0.5}).All(ctx)
dwithin, err := foundry.Objects[Lugar]().Filter("Ubicacion__dwithin",
    orm.Distance{Geometry: punto, Value: 0.5}).All(ctx)
```

`PointField` maps to `geometry(Point,srid)` and `GeometryField` to `geometry(Geometry,srid)`; with `srid=0` the SRID constraint is omitted (`geometry(Point)` or `geometry`). Values are built with `PointAt`, `LineString`, `Polygon` or `ParseWKT` (accepts EWKT/WKT and EWKB hex). Predicates: `contains`, `within`, `intersects`, `disjoint`, `equals`, `overlaps`, `touches`, `crosses`, `covers`, `coveredby`, `bbcontains`, `bboverlaps`; distances: `distance_lt/lte/gt/gte` and `dwithin`. Forms and the admin accept EWKT/WKT/EWKB in text inputs.

## 4. Migrations, limits and advanced search

```bash
go run . makemigrations
go run . migrate --plan
go run . migrate --lint
go run . migrate
```

SQLite includes a native subset of FTS5 (`CREATE VIRTUAL TABLE ... USING fts5(...)`, `MATCH`, `search.SQLiteRanked`, `bm25`, `snippet`, `highlight` and `unicode61`/`ascii`/`porter` tokenizers); FTS3/4, the `trigram` tokenizer, topology, R*Tree indexes and out-of-database raster are out of scope. SQLite includes a SpatiaLite subset (geometry BLOB codec, `GeomFromText`, `AsText`, `ST_Intersects`, `ST_Contains`, `ST_Within`, `ST_Distance`, `ST_DWithin`, `ST_Transform`, `ST_Union`, `ST_Intersection`, `ST_Envelope`, `ST_Centroid`, `ST_MakeEnvelope`, `ST_Translate`, `ST_Scale` and ORM spatial lookups). PostGIS raster is modeled with `gis.Raster`/`RasterField` (HEXWKB, pixels, geotransform, statistics and `Resample`/`MapBand`/`OverlayBands` helpers); SQLite and MySQL store it as HEXWKB text. MySQL/MariaDB use native spatial `POINT`/`GEOMETRY` columns, `ST_GeomFromText` parameters and compatible spatial functions in the compiler. For `pg_trgm` and `pgvector`, `orm` exposes `TrigramSimilar`/`TrigramDistance`/`Similarity` and `VectorField` with `VectorDistance`/`NearestNeighbors`, on top of `db/postgres` operators and GIN/GiST/HNSW indexes.

## 5. More examples: PostgreSQL connection and spatial queries

### Configure the database

```go title="settings.go"
"default": {
    Engine:   foundry.EnginePostgres,
    Name:     os.Getenv("DB_NAME"),
    User:     os.Getenv("DB_USER"),
    Password: os.Getenv("DB_PASSWORD"),
    Host:     os.Getenv("DB_HOST"),
    Port:     5432,
    Options:  map[string]string{"sslmode": "require"},
}
```

### Create a point and search nearby

```go title="blog/views.go"
lugar := &Lugar{Nombre: "Office", Ubicacion: gis.PointAt(-3.7038, 40.4168, 4326)}
if err := foundry.Create(ctx, lugar); err != nil {
    return err
}

cerca, err := foundry.Objects[Lugar]().
    Filter("Ubicacion__dwithin", orm.Distance{
        Geometry: gis.PointAt(-3.70, 40.42, 4326),
        Value:    0.05,
    }).
    All(ctx)
```

```sql title="SQL to run beforehand in the database"
CREATE EXTENSION IF NOT EXISTS postgis;
CREATE EXTENSION IF NOT EXISTS hstore;
```

!!! note "Extensions and tests"
    Use PostgreSQL/PostGIS containers in development (`docker compose up -d postgres postgis`) or the CI database; tests that require a real PostgreSQL/PostGIS are skipped without `TEST_DATABASE_URL`/`TEST_POSTGIS_URL`, while on SQLite `contrib/postgres` fields and raster are stored as `TEXT` and geometries use the SpatiaLite subset (including ORM spatial lookups).
