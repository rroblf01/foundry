# GIS guide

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

SQLite and MySQL fall back to `TEXT` for these columns; spatial lookups are a
PostGIS feature.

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

## 4. Forms and admin

`forms.NewModelForm` exposes geometry fields as text inputs and accepts EWKT,
WKT or EWKB hex input on save. Admin registration works with the normal
options:

```go
admin.Register[Place](admin.Options{
    ListDisplay: []string{"Name", "Location"},
})
```

Loaded geometries display as EWKB hex; edit them as WKT/EWKT. Validation keeps
the database as the source of truth for geometry parsing.

## 5. Limits

High-level geo-django features such as raster fields, spatial reference tables
and custom map widgets are not included. Use the lower-level
`db/postgres.Geometry` operations (area, length, union, intersection,
containment, SRID transforms) or raw PostGIS SQL for advanced workflows.
