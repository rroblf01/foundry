# PostgreSQL and GIS

This guide covers PostgreSQL configuration, Arrays/HStore/ranges, pg_trgm/pgvector and PostGIS geometry/raster support. See [PostgreSQL fields](../postgres.md) and [GIS](../gis.md) for the dedicated reference pages.

## PostgreSQL fields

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

## GIS and spatial lookups

`contrib/gis` provides Django-style GIS model fields and spatial lookups on top
of Foundry's PostGIS driver. Values use the `db/postgres` geometry type (EWKB,
SRID, points, lines, polygons, collections and geometry operations).

## 1. Model fields

```go
import "github.com/rroblf01/foundry/v3/contrib/gis"

type Place struct {
    orm.Model
    Name     string       `foundry:"CharField,max_length=100"`
    Location gis.Geometry `foundry:"PointField,srid=4326"`
    Area     gis.Geometry `foundry:"GeometryField,srid=4326"`
}
```

- `PointField` maps to `geometry(Point,<srid>)`.
- `GeometryField` maps to `geometry(Geometry,<srid>)`.
- `srid` defaults to 4326; use `srid=0` for an unconstrained geometry type.
- Construct values with `gis.PointAt(x, y, srid)`, `gis.LineString(...)`,
  `gis.Polygon(...)` or `gis.ParseWKT("SRID=4326;POINT(1 2)")`.

## 2. Migrations

`migrations.Detect` emits the `geometry(...)` column type. Enable PostGIS in the
database first:

```sql
CREATE EXTENSION IF NOT EXISTS postgis;
```

SQLite stores geometry columns as SpatiaLite BLOBs with the built-in spatial
function subset, and MySQL/MariaDB use native `POINT`/`GEOMETRY` columns,
`ST_GeomFromText` parameters and compatible spatial functions. PostGIS remains
the full spatial backend with the widest function catalogue.

## 3. Spatial lookups

All lookups use `QuerySet.Filter`:

```go
inside, err := orm.Objects[Place]().Filter("Location__within", polygon).All(ctx)
covering, err := orm.Objects[Place]().Filter("Area__contains", point).All(ctx)
overlapping, err := orm.Objects[Place]().Filter("Area__intersects", polygon).All(ctx)
near, err := orm.Objects[Place]().Filter("Location__distance_lte",
    orm.Distance{Geometry: origin, Value: 0.5}).All(ctx)
nearby, err := orm.Objects[Place]().Filter("Location__dwithin",
    orm.Distance{Geometry: origin, Value: 0.5}).All(ctx)
```

Supported predicates: `contains`, `within`, `intersects`, `disjoint`, `equals`,
`overlaps`, `touches`, `crosses`, `covers`, `coveredby`, `bbcontains`,
`bboverlaps`. Distance predicates: `distance_lt`, `distance_lte`, `distance_gt`,
`distance_gte`, `dwithin`. `distance_*` compares `ST_Distance(column, geom)`;
`dwithin` uses `ST_DWithin`. For SRID 4326 geometry columns `ST_Distance` is in
degrees unless a geography column is used.

## 3.1 Raster fields

PostGIS raster values use `gis.Raster` and the `RasterField` tag. The value
implements PostGIS raster HEXWKB encoding/decoding (version 0, geotransform,
SRID, dimensions and bands) for the common pixel types:

```go
type Elevation struct {
    orm.Model
    Name string     `foundry:"CharField,max_length=100"`
    DEM  gis.Raster `foundry:"RasterField,srid=4326"`
}
```

```go
dem, err := gis.NewRaster(2, 2, 4326, gis.RasterBand{
    PixelType: gis.Pixel8BUI,
    NoData:    gis.NoDataValue(255),
    Values:    []float64{1, 2, 3, 255},
})
dem.ScaleX, dem.ScaleY = 30, -30
dem.IPX, dem.IPY = -180, 90
v, _ := dem.At(0, 0, 0)          // pixel at column 0, row 0
_ = dem.SetValue(0, 0, 0, 9)
stats, _ := dem.Statistics(0)    // Min/Max/Mean/Sum/Count/NoData
x, y := dem.PixelToWorld(1, 1)
minX, minY, maxX, maxY, _ := dem.Bounds()
```

Supported pixel types: `1BB`, `2BUI`, `4BUI`, `8BSI`, `8BUI`, `16BSI`,
`16BUI`, `16BF`, `32BSI`, `32BUI`, `32BF` and `64BF`. Out-of-database bands
are rejected; in-database bands round-trip through
`EncodeWKB`/`ParseRasterWKB`/`ParseRasterHex`/`HexWKB` and implement database
scanning (`SetDatabaseValue`) and text marshaling for query parameters. On
SQLite/MySQL the field falls back to `TEXT` storing HEXWKB, so models and forms
still work in tests.

`RasterField` maps to the PostGIS `raster` column type, appears in
`forms.ModelForm` as a HEXWKB text input and registers in the admin like other
fields. Map algebra, `ST_MapAlgebra`, raster overviews, out-db bands and
reprojection helpers are not built in; use raw PostGIS SQL for those.

## 3.2 SpatiaLite on SQLite

On SQLite, geometry fields can use the built-in SpatiaLite BLOB-Geometry
format and a subset of SpatiaLite SQL functions. The payload includes the
SpatiaLite start/end markers, endian marker, SRID, MBR, class type and class
specific body, and is decoded/encoded through
`gis.SpatiaLiteBlob`/`gis.ParseSpatiaLiteBlob` (also used automatically by
`Geometry.SetDatabaseValue` and by `GeometryField` storage on SQLite).

```sql
CREATE TABLE places (id INTEGER PRIMARY KEY, name TEXT, geom BLOB);
INSERT INTO places (name, geom)
VALUES ('inside', GeomFromText('POINT(1 1)', 4326));
SELECT name, AsText(geom), ST_SRID(geom)
FROM places
WHERE ST_Intersects(geom, GeomFromText('POLYGON((0 0,0 4,4 4,4 0,0 0))', 4326));
```

Supported functions in the SQLite engine:

- Constructors/IO: `GeomFromText`/`ST_GeomFromText` (optional SRID),
  `MakePoint`/`ST_MakePoint`, `AsText`/`ST_AsText`, `AsEWKT`/`ST_AsEWKT`.
- Metadata/access: `ST_SRID`/`SRID`, `ST_GeometryType`, `X`/`Y`, `ST_X`/`ST_Y`,
  `ST_IsEmpty`, `ST_NumGeometries`.
- Predicates: `ST_Intersects`, `ST_Contains`, `ST_Within`, `ST_Disjoint`,
  `ST_Touches`, `ST_Equals`, `ST_Overlaps`, `ST_Crosses`, `ST_Covers`,
  `ST_CoveredBy`.
- Measures: `ST_Distance`, `ST_DWithin`, `ST_Area`, `ST_Length`,
  `ST_Perimeter`.

ORM `GeometryField`/`PointField` values are stored as SpatiaLite blobs on
SQLite, round-trip through scanning, and spatial lookups such as
`Filter("Location__within", polygon)` or `Location__dwithin` run through these
functions. Supported geometry classes are Point, LineString, Polygon,
MultiPoint, MultiLineString, MultiPolygon and GeometryCollection in 2D, Z, M
and ZM forms. TinyPoint blobs (0x80/0x81), compressed line/polygon classes,
R*Tree spatial indexes, VirtualOGR/VirtualShape and the wider SpatiaLite
function catalogue are not implemented. MySQL/MariaDB geometry columns use
native spatial types and functions; MySQL raster values remain HEXWKB text.

## 4. Forms and admin

`forms.NewModelForm` exposes geometry fields as text inputs and accepts EWKT,
WKT or EWKB hex input on save. Admin registration works with the normal
options:

```go
admin.Register[Place](../admin.Options{
    ListDisplay: []string{"Name", "Location"},
})
```

Loaded geometries display as EWKB hex; edit them as WKT/EWKT. Validation keeps
the database as the source of truth for geometry parsing.

## 5. Limits

High-level geo-django features such as spatial reference tables, topology,
R*Tree indexes, compressed/tiny SpatiaLite blobs and custom map widgets are not
included. SpatiaLite covers the BLOB codec and SQL-function subset above; raster
fields cover the in-database HEXWKB value subset above (including
`Resample`/`MapBand`/`OverlayBands` helpers); advanced raster operations (map
algebra, overviews, out-db bands) use raw PostGIS SQL. Geometry operations
include area, length, union, intersection, containment and SRID transforms.
SQLite FTS5 supports `bm25()`, `snippet()`, `highlight()` and
`unicode61`/`ascii`/`porter` tokenizers on top of its virtual-table subset.
