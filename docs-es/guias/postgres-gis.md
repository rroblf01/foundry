---
description: Aprovecha arrays, HStore, rangos, pg_trgm, pgvector y PostGIS con campos tipados, migraciones y lookups espaciales.
---

# PostgreSQL y GIS

> Aprovecha arrays, HStore, rangos, pg_trgm, pgvector y PostGIS con campos tipados, migraciones y lookups espaciales.

!!! abstract "Archivos que vas a crear o modificar"
    - `settings.go` — configura `EnginePostgres` con host, usuario, contraseña y opciones.
    - `blog/models.go` — campos `contrib/postgres` y `contrib/gis`.
    - `blog/migrations/` — migraciones con tipos nativos PostgreSQL/PostGIS.
    - `blog/views.go` — lookups `ArrayContains`, `HStoreContains`, `RangeContains`, espaciales y búsqueda.

## 1. Configurar PostgreSQL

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

El driver soporta pool con `Stats()`, prepared statements, COPY texto/binario, LISTEN/NOTIFY, cancelación de consultas, tipos extendidos, `pg_trgm`, `pgvector` e índices GIN/GiST/HNSW.

### PgBouncer, backpressure y réplicas

En `Options` puedes ajustar `prepared_statements` (`named` por defecto, `unnamed` o `disabled`/`pgbouncer` para PgBouncer en modo transacción), `acquire_timeout`, `max_waiting`, `idle_timeout`, `statement_cache_size` y `application_name`; el tamaño del pool se configura con `MaxOpenConns`/`MaxIdleConns` en `Database`. Los límites de espera producen `ErrPoolTimeout`/`ErrPoolSaturated` (envueltos en `errs.ErrOverloaded`) que `web.ServerError` convierte en 503 con `Retry-After`; `Stats()` expone cola, timeouts y saturación.

`orm.NewReadReplicaRouter(primary, replicas...)` reparte lecturas entre réplicas sanas, hace fallback al primario si fallan, aplica una ventana `ReadAfterWrite` por modelo y permite forzar el primario con `orm.WithPrimaryRead(ctx)` y `RoutedContext(ctx)`. `Atomic` arranca en el primario del router; usa `AtomicOn(ctx, alias, fn)`/`AtomicWrite(ctx, modelo, fn)` para alias explícitos. Dentro de una transacción todas las lecturas, `SelectRelated`, `PrefetchRelated` y helpers routed usan la conexión de escritura; fuera de ella siguen el alias de lectura elegido.

## 2. Arrays, HStore y rangos

```go
import "github.com/rroblf01/foundry/v3/contrib/postgres"

type Articulo struct {
    foundry.Model
    Tags  postgres.Array[string] `foundry:"ArrayField,base_type=text"`
    Attrs postgres.HStore        `foundry:"HStoreField"`
    Span  postgres.IntRange      `foundry:"RangeField,range_type=int4range"`
    When  postgres.DateTimeRange `foundry:"RangeField,range_type=tstzrange"`
}

// Extensiones necesarias:
// CREATE EXTENSION IF NOT EXISTS hstore;

articulos, err := foundry.Objects[Articulo]().
    ArrayContains("Tags", []string{"go"}).All(ctx)
solapados, err := foundry.Objects[Articulo]().
    ArrayOverlap("Tags", []string{"go", "sql"}).All(ctx)
core, err := foundry.Objects[Articulo]().
    HStoreContains("Attrs", postgres.HStore{"equipo": "core"}).All(ctx)
rango, err := foundry.Objects[Articulo]().
    RangeContains("Span", postgres.IntRange{Lower: 5, Upper: 6, LowerInc: true}).All(ctx)
```

Las migraciones generan tipos PostgreSQL nativos; en SQLite se guardan como `TEXT` y en MySQL como JSON/VARCHAR. `IntRange`/`DateTimeRange` tienen `Lower`, `Upper`, `LowerInc`, `UpperInc` y `Empty`; existen `int4range`, `int8range`, `numrange`, `daterange` y `tstzrange`.

## 3. PostGIS y lookups espaciales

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

`PointField` mapea a `geometry(Point,srid)` y `GeometryField` a `geometry(Geometry,srid)`; con `srid=0` se omite la restricción de SRID (`geometry(Point)` o `geometry`). Los valores se construyen con `PointAt`, `LineString`, `Polygon` o `ParseWKT` (acepta EWKT/WKT y EWKB hex). Predicados: `contains`, `within`, `intersects`, `disjoint`, `equals`, `overlaps`, `touches`, `crosses`, `covers`, `coveredby`, `bbcontains`, `bboverlaps`; distancias: `distance_lt/lte/gt/gte` y `dwithin`. Los formularios y el admin aceptan EWKT/WKT/EWKB en inputs de texto.

## 4. Migraciones, límites y búsqueda avanzada

```bash
go run . makemigrations
go run . migrate --plan
go run . migrate --lint
go run . migrate
```

SQLite incluye un subconjunto nativo de FTS5 (`CREATE VIRTUAL TABLE ... USING fts5(...)`, `MATCH`, `search.SQLiteRanked`, `bm25`, `snippet`, `highlight` y tokenizers `unicode61`/`ascii`/`porter`); FTS3/4, el tokenizer `trigram`, topología, índices R*Tree y raster fuera de base quedan fuera de alcance. SQLite incluye un subconjunto SpatiaLite (codec BLOB de geometría, `GeomFromText`, `AsText`, `ST_Intersects`, `ST_Contains`, `ST_Within`, `ST_Distance`, `ST_DWithin`, `ST_Transform`, `ST_Union`, `ST_Intersection`, `ST_Envelope`, `ST_Centroid`, `ST_MakeEnvelope`, `ST_Translate`, `ST_Scale` y lookups espaciales del ORM). PostGIS raster se modela con `gis.Raster`/`RasterField` (HEXWKB, píxeles, geotransformada, estadísticas y helpers `Resample`/`MapBand`/`OverlayBands`); SQLite y MySQL lo almacenan como texto HEXWKB. MySQL/MariaDB usan columnas espaciales nativas `POINT`/`GEOMETRY`, parámetros `ST_GeomFromText` y funciones espaciales compatibles en el compilador. Para `pg_trgm` y `pgvector`, `orm` expone `TrigramSimilar`/`TrigramDistance`/`Similarity` y `VectorField` con `VectorDistance`/`NearestNeighbors`, sobre operadores de `db/postgres` e índices GIN/GiST/HNSW.

## 5. Más ejemplos: conexión PostgreSQL y consultas espaciales

### Configurar la base de datos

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

### Crear un punto y buscar cerca

```go title="blog/views.go"
lugar := &Lugar{Nombre: "Oficina", Ubicacion: gis.PointAt(-3.7038, 40.4168, 4326)}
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

```sql title="SQL previo en la base de datos"
CREATE EXTENSION IF NOT EXISTS postgis;
CREATE EXTENSION IF NOT EXISTS hstore;
```

!!! note "Extensiones y pruebas"
    Usa contenedores PostgreSQL/PostGIS en desarrollo (`docker compose up -d postgres postgis`) o la base de CI; los tests que requieren PostgreSQL/PostGIS real se omiten sin `TEST_DATABASE_URL`/`TEST_POSTGIS_URL`, mientras que en SQLite los campos de `contrib/postgres` y el raster se guardan como `TEXT` y las geometrías usan el subconjunto SpatiaLite (incluidos los lookups espaciales del ORM).

