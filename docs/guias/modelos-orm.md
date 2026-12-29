---
description: Model your data with structs and tags, query with generic QuerySets, relationships, aggregates, transactions, cursor pagination, DataLoader and multi-database routers.
---

# Models and ORM

> Model your data with structs and tags, query with generic QuerySets, relationships, aggregates, transactions, cursor pagination, DataLoader and multi-database routers.

!!! abstract "Files that you are going to create or modify"
    - `blog/models.go` — defines structs with `foundry.Model`, field tags and the `Meta()` method.
    - `blog/migrations/` — migrations generated with `go run . makemigrations`.
    - `blog/views.go` — queries with `foundry.Objects[T]()` and `QuerySet`.
    - `settings.go` — database configuration and multi-DB routers.

## 1. Fields and options

Field types are declared with tags. Some common examples:

```go
type Producto struct {
    foundry.Model
    Nombre      string          `foundry:"CharField,max_length=160,unique"`
    Slug        string          `foundry:"SlugField,unique"`
    Descripcion string          `foundry:"TextField,blank"`
    Precio      float64         `foundry:"FloatField,default=0"`
    Stock       int             `foundry:"IntegerField,default=0"`
    Activo      bool            `foundry:"BooleanField,default=true"`
    Categorias  foundry.M2M[Categoria] `foundry:"related_name=productos"`
    Creado      time.Time       `foundry:"DateTimeField,auto_now_add"`
    Actualizado time.Time       `foundry:"DateTimeField,auto_now"`
}

func (Producto) Meta() foundry.Meta {
    return foundry.Meta{
        TableName: "tienda_productos",
        Ordering:  []string{"-Creado"},
        UniqueTogether: [][]string{{"Nombre", "Slug"}},
    }
}
```

There are also `DateField`, `TimeField`, `DurationField`, `EmailField`, `URLField`, `UUIDField`, `JSONField`, `BinaryField`, `FileField`, `ImageField`, `DecimalField`, positive fields, `GenericIPAddressField`, `VectorField` and the fields from `contrib/postgres` and `contrib/gis`.

## 2. Relationships

```go
type Autor struct {
    foundry.Model
    Nombre string `foundry:"CharField,max_length=120"`
}

type Libro struct {
    foundry.Model
    Titulo string        `foundry:"CharField,max_length=200"`
    Autor  foundry.FK[Autor] `foundry:"on_delete=CASCADE,related_name=libros"`
}

// Create and assign:
autor := &Autor{Nombre: "Ana"}
_ = foundry.Create(ctx, autor)
libro := &Libro{Titulo: "Go en práctica"}
_ = libro.Autor.Set(autor)
_ = foundry.Create(ctx, libro)

// Query through the relationship:
libros, err := foundry.Objects[Libro]().
    Filter("Autor__Nombre__icontains", "ana").
    OrderBy("Titulo").
    All(ctx)
```

`ForeignKey`/`OneToOne` relationships can also point to models with a composite primary key (`Meta.PrimaryKey`): `FK.Set` stores the tuple (also in `FK.Keys`), and `Get`, filters with the model or a tuple, `SelectRelated`, `PrefetchRelated`, `Related`, forms/admin, API key arrays and migrations all work with the canonical key encoded in a text column. No composite SQL foreign-key constraints or nested joins through the composite relation are generated.

Typed inverse relationships let you traverse children from the parent. `SelectRelated` resolves relation labels in one query per relation and `PrefetchRelated` preloads collections. Implicit `M2M` relationships automatically generate their join table in `makemigrations`/`migrate` (with `ON DELETE CASCADE` foreign keys, uniqueness per pair and an index on the target column); if you specify `through=ModeloIntermedio`, that model defines the table and no extra implicit table is created.

## 3. QuerySets and lookups

```go
// Chained filters and OR operators with Q
qs := foundry.Objects[Producto]().
    Filter("Activo", true).
    Filter("Precio__gte", 10).
    Exclude("Stock", 0)

baratos, err := qs.FilterQ(
    foundry.Q("Nombre__icontains", "go").
        Or(foundry.Q("Descripcion__icontains", "go")),
).OrderBy("-Precio").Limit(20).All(ctx)

// Values and aggregates
filas, err := foundry.Objects[Producto]().Values(ctx, "Nombre", "Precio")
resumen, err := foundry.Objects[Producto]().Aggregate(ctx,
    foundry.Count("").As("total"),
    foundry.Sum("Stock").As("stock_total"),
    foundry.Avg("Precio").As("precio_medio"),
)

// Set ops, chunked iteration and explain
union := foundry.Objects[Producto]().Filter("Stock__gt", 0).
    Union(foundry.Objects[Producto]().Filter("Activo", true), false)
it, err := foundry.Objects[Producto]().OrderBy("ID").Iterator(ctx, 500)
defer it.Close()
for it.Next() {
    p := it.Value()
    _ = p
}
plan, err := foundry.Objects[Producto]().Filter("Activo", true).Explain(ctx, false)
```

Available lookups: `exact`, `iexact`, `contains`/`icontains`, `startswith`/`istartswith`, `endswith`/`iendswith`, `in`, `gt`/`gte`/`lt`/`lte`, `range`, `isnull`, `regex`/`iregex`, `year`/`month`/`day`/`date`/`time` and arbitrary relationship traversal. `None()` returns an empty queryset and `Explain` returns the plan on PostgreSQL/MySQL or `ErrNotSupported` on SQLite.

## 3.1. Multi-table inheritance

A model can inherit from another concrete model by embedding it as an anonymous field. The child table stores the `<parent>_ptr_id` link column as its primary key with `REFERENCES parent(id) ON DELETE CASCADE`, plus its own fields; queries automatically JOIN the parent table, save/delete updates both rows and migrations create the parent table before the child table. The parent must have a single-column primary key; inherited M2M relationships are queried from the parent model.

## 3.2. Cursor (keyset) pagination and DataLoader

`PageByCursor(ctx, limit, cursor)` avoids deep `OFFSET` scans by comparing the ordered columns with the last row of the previous page, returning `(items, nextCursor, error)`:

```go
items, next, err := foundry.Objects[Producto]().Filter("Activo", true).
    OrderBy("-Creado", "ID").PageByCursor(ctx, 24, "")
```

Order fields must be non-null scalar columns and stay selected; if the primary key is missing it is appended ascending as a tie-breaker. It does not accept `Distinct`, grouping, set operations or `Offset`; the cursor is opaque and validates the ordering version and fingerprint.

To avoid repeated queries within a request, `orm.NewLoader[T]()` provides an identity map with singleflight and batches by simple primary key:

```go
loader := orm.NewLoader[Producto]()
producto, err := loader.Load(ctx, 42)              // nil, nil if not found
productos, err := loader.LoadMany(ctx, []any{1, 2, 3}) // map[any]*Producto; one IN query
_ = loader.Prime(producto)
_ = loader.Invalidate(42)
```

Create one loader per request and discard it when the request ends; returned pointers are shared within that request and are not invalidated automatically when the database changes.

## 4. Transactions and writes

```go
err := foundry.Atomic(ctx, func(txCtx context.Context) error {
    if _, err := foundry.Objects[Producto]().Filter("ID", 1).Update(txCtx, "Stock", foundry.F("Stock").Sub(1)); err != nil {
        return err
    }
    pedido := &Pedido{Total: 19.99}
    return foundry.Create(txCtx, pedido)
})

// Write helpers
p, creado, err := foundry.GetOrCreate[Producto](ctx, map[string]any{"Precio": 10}, "Nombre", "Teclado")
p, _, err2 := foundry.UpdateOrCreate[Producto](ctx, map[string]any{"Precio": 12}, "Nombre", "Teclado")
lote := []Producto{{Nombre: "Mouse"}, {Nombre: "Monitor"}}
err = foundry.BulkCreate(ctx, lote)
err = foundry.BulkUpdate(ctx, lote, "Nombre")
result, err := foundry.RawExec(ctx, `UPDATE tienda_productos SET activo = ? WHERE stock = 0`, false)
```

`Atomic` nests transactions using savepoints; `InAtomic(ctx)` reports whether the context is already inside a transaction.

## 5. Multiple databases

```go
// A router chooses read and write aliases per table.
type Router struct{}
func (Router) DBForRead(table string) string  { if table == "tienda_pedidos" { return "replica" }; return "" }
func (Router) DBForWrite(table string) string { if table == "tienda_pedidos" { return "principal" }; return "" }

orm.RegisterRouter(Router{})

pedidos, err := orm.Objects[Pedido]().Routed().All(ctx) // uses DBForRead
nuevo := &Pedido{Total: 5}
err = orm.CreateRouted(ctx, nuevo)                       // uses DBForWrite
err = orm.CreateOn(ctx, "default", nuevo)                // explicit alias
```

An empty alias continues to the next router and finally to `"default"`. Tests and dynamic connections can use `orm.SetDatabaseAlias(alias, connection)`.

`orm.NewReadReplicaRouter("principal", "replica1", "replica2")` adds round-robin distribution of reads across healthy replicas with `HealthCheck`, fallback to the primary, a `ReadAfterWrite` window, `RoutedContext(ctx)` and `orm.WithPrimaryRead(ctx)`. `Atomic` starts on the primary; `AtomicOn(ctx, alias, fn)` and `AtomicWrite(ctx, model, fn)` select an alias explicitly. Inside a transaction all operations and relations use the transactional connection; outside it, `SelectRelated`/`PrefetchRelated` use the chosen read alias.

For query observability use `orm.SetQueryObserver` (disabled by default, no allocations when off) or `middleware.SlowQuery`; `QueryEvent` receives redacted SQL, duration, rows, pool wait and connection/transaction events.

## 6. More examples: queries and migrations

### Preloading relationships and batch queries

```go title="blog/views.go"
autores, err := foundry.Objects[Autor]().
    PrefetchRelated("libros").
    OrderBy("Nombre").
    All(ctx)

libros, err := foundry.Objects[Libro]().
    SelectRelated("Autor").
    Filter("Autor__Nombre__icontains", "ana").
    Limit(50).
    All(ctx)

// Only some fields and a bulk update
filas, err := foundry.Objects[Libro]().Values(ctx, "Titulo", "Autor")
n, err := foundry.Objects[Libro]().Filter("Autor", autor.ID).Update(ctx, "Titulo", "Sin título")
```

### Generated migration and commands

```bash title="Terminal"
go run . makemigrations                # writes blog/migrations/0002_*.go
go run . migrate --plan                 # shows the plan without applying it
go run . migrate                        # applies the migration
go run . showmigrations --graph
go run . sqlmigrate blog 0002           # previews the SQL
go run . migrate --lint                 # warns about destructive operations
```

For online changes on PostgreSQL, `migrations.CreateIndex{..., Concurrently: true}` emits `CREATE INDEX CONCURRENTLY` (outside a transaction), `migrate --lock-timeout`/`--statement-timeout` bound lock waits and statement time, and `migrations.BatchedBackfill` backfills large tables in batches with short transactions. See the [migrations guide](../migraciones.md) for the expand/contract pattern.

### Verify the schema from the shell

```bash title="Terminal"
go run . shell
>>> Producto.Objects.Filter("Activo", true).OrderBy("-Precio").Limit(5).Values("Nombre", "Precio")
>>> Producto.Objects.Count()
>>> exit
```

!!! note "Native SQLite engine performance"
    The built-in SQLite engine updates table and index B-trees in place for common single-row inserts, updates and deletes in rowid tables without foreign keys or overflow cells (including splits, separators and small batches of constant multi-row `INSERT`s); large multi-row batches, tables with FKs, large payloads, `WITHOUT ROWID` and multi-row matches use the verified full rebuild path. Simple single-table `SELECT` queries filter/project/count and compute ungrouped aggregates (`COUNT`/`SUM`/`AVG`/`MIN`/`MAX`) in streaming mode without materializing the whole table, and primary-key equality lookups, updates and deletes use direct rowid paths; joins, CTEs, windows and complex groupings/sorts use the general evaluator. For write-heavy workloads or millions of rows, keep using PostgreSQL/MySQL and size SQLite data accordingly.

## 7. Pagination, streaming and retries

```go
items, total, err := foundry.Objects[Libro]().OrderBy("-ID").Paginate(ctx, 2, 24)
err = foundry.Objects[Libro]().ForEach(ctx, func(libro *Libro) error {
    return exportar(libro)
}, 500)
err = orm.AtomicRetry(ctx, func(ctx context.Context) error { /* ... */ })
```

`Paginate` uses `COUNT(*) OVER ()` in a single query (with a portable fallback), `ForEach` streams results in chunks and `AtomicRetry` retries transactions on serialization failures or deadlocks. `PrefetchReverse[Comentario](ctx, libros, "comentarios")` loads reverse relations in batches.
