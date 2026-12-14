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
