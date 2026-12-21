---
description: Model your data with structs and tags, query with generic QuerySets, relationships, aggregates, transactions, and multi-database routers.
---

# Models and ORM

> Model your data with structs and tags, query with generic QuerySets, relationships, aggregates, transactions, and multi-database routers.

!!! abstract "Files that you are going to create or modify"
    - `blog/models.go` — defines structs with `foundry.Model`, field tags, and the `Meta()` method.
    - `blog/migrations/` — migrations generated with `go run . makemigrations`.
    - `blog/views.go` — queries with `foundry.Objects[T]()` and `QuerySet`.
    - `settings.go` — configuration of databases and multi-DB routers.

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

There are also `DateField`, `TimeField`, `DurationField`, `EmailField`, `URLField`, `UUIDField`, `JSONField`, `BinaryField`, `FileField`, `ImageField`, `DecimalField`, positive fields, `GenericIPAddressField`, `VectorField` and the fields `contrib/postgres` and `contrib/gis`.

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

// Crear y asignar:
autor := &Autor{Nombre: "Ana"}
_ = foundry.Create(ctx, autor)
libro := &Libro{Titulo: "Go en práctica"}
_ = libro.Autor.Set(autor)
_ = foundry.Create(ctx, libro)

// Consulta a través de la relación:
libros, err := foundry.Objects[Libro]().
    Filter("Autor__Nombre__icontains", "ana").
    OrderBy("Titulo").
    All(ctx)
```

Typed inverse relationships allow you to traverse children from the parent. `SelectRelated` resolves relationship tags in a query by relationship, and `PrefetchRelated` preloads collections. Implicit `M2M` relationships automatically generate their join table in `makemigrations`/`migrate` (with `ON DELETE CASCADE` foreign keys, uniqueness by pair, and index of the target column). If you specify `through=ModeloIntermedio`, the table is defined by that model and no additional implicit table is created.

## 3. QuerySets and lookups

```go
// Filtros encadenados y operadores OR con Q
qs := foundry.Objects[Producto]().
    Filter("Activo", true).
    Filter("Precio__gte", 10).
    Exclude("Stock", 0)

baratos, err := qs.FilterQ(
    foundry.Q("Nombre__icontains", "go").
        Or(foundry.Q("Descripcion__icontains", "go")),
).OrderBy("-Precio").Limit(20).All(ctx)

// Valores y agregados
filas, err := foundry.Objects[Producto]().Values(ctx, "Nombre", "Precio")
resumen, err := foundry.Objects[Producto]().Aggregate(ctx,
    foundry.Count("").As("total"),
    foundry.Sum("Stock").As("stock_total"),
    foundry.Avg("Precio").As("precio_medio"),
)

// Set ops, iteración por bloques y explain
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

Available lookups: `exact`, `iexact`, `contains`/`icontains`, `startswith`/`istartswith`, `endswith`/`iendswith`, `in`, `gt`/`gte`/`lt`/`lte`, `range`, `isnull`, `regex`/`iregex`, `year`/`month`/`day`/`date`/`time` and arbitrary traversal of relationships. `None()` returns an empty queryset and `Explain` returns the plan in PostgreSQL/MySQL or `ErrNotSupported` in SQLite.

## 3.1. Multi-table inheritance

A model can inherit from another specific model by embedding it as an anonymous field. The child table stores the `<parent>_ptr_id` link column as the primary key and `REFERENCES parent(id) ON DELETE CASCADE`, plus its own fields; queries automatically JOIN with the parent table, save/delete updates both rows, and migrations create the parent table first and then the child table. The parent must have a single-column primary key; inherited M2M relationships are consult from the parent model.

## 4. Transactions and deed

```go
err := foundry.Atomic(ctx, func(txCtx context.Context) error {
    if _, err := foundry.Objects[Producto]().Filter("ID", 1).Update(txCtx, "Stock", foundry.F("Stock").Sub(1)); err != nil {
        return err
    }
    pedido := &Pedido{Total: 19.99}
    return foundry.Create(txCtx, pedido)
})

// Helpers de escritura
p, creado, err := foundry.GetOrCreate[Producto](ctx, map[string]any{"Precio": 10}, "Nombre", "Teclado")
p, err2 := foundry.UpdateOrCreate[Producto](ctx, map[string]any{"Precio": 12}, "Nombre", "Teclado")
lote := []Producto{{Nombre: "Mouse"}, {Nombre: "Monitor"}}
err = foundry.BulkCreate(ctx, lote)
err = foundry.BulkUpdate(ctx, lote, "Nombre")
result, err := foundry.RawExec(ctx, `UPDATE tienda_productos SET activo = ? WHERE stock = 0`, false)
```

`Atomic` nests transactions using savepoints; `InAtomic(ctx)` indicates whether the context is already within a transaction.

## 5. Multiple databases

```go
// Un router decide alias de lectura y escritura según la tabla.
type Router struct{}
func (Router) DBForRead(table string) string  { if table == "tienda_pedidos" { return "replica" }; return "" }
func (Router) DBForWrite(table string) string { if table == "tienda_pedidos" { return "principal" }; return "" }

orm.RegisterRouter(Router{})

pedidos, err := orm.Objects[Pedido]().Routed().All(ctx) // usa DBForRead
nuevo := &Pedido{Total: 5}
err = orm.CreateRouted(ctx, nuevo)                       // usa DBForWrite
err = orm.CreateOn(ctx, "default", nuevo)                // alias explícito
```

An empty alias continues to the next router and ends in `"default"`. For tests or dynamic connections, there is `orm.SetDatabaseAlias(alias, connection)`.

## 6. More examples: Queries and migrations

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

// Solo algunos campos y actualización masiva
filas, err := foundry.Objects[Libro]().Values(ctx, "Titulo", "Autor")
n, err := foundry.Objects[Libro]().Filter("Autor", autor.ID).Update(ctx, "Titulo", "Sin título")
```

### Generated migration and commands

```bash title="Terminal"
go run . makemigrations                # escribe blog/migrations/0002_*.go
go run . migrate --plan                 # muestra el plan sin ejecutarlo
go run . migrate                        # aplica la migración
go run . showmigrations --graph
go run . sqlmigrate blog 0002           # previsualiza el SQL
go run . migrate --lint                 # avisa de operaciones destructivas
```

### Verify the schema from the shell

```bash title="Terminal"
go run . shell
>>> Producto.Objects.Filter("Activo", true).OrderBy("-Precio").Limit(5).Values("Nombre", "Precio")
>>> Producto.Objects.Count()
>>> exit
```

!!! note "Native SQLite engine performance"
    The built-in SQLite engine updates the table B-trees and indexes in-place on common row inserts, updates, and deletes in rowid tables with no foreign keys or overflow cells (including splits, separators, and small batches of `INSERT` multi-row with constant values); large multi-row batches, tables with FKs, large payloads, `WITHOUT ROWID`, and multiple matches use full verified reconstruction. The Simple `SELECT` queries on a table filter/project/count and calculate aggregates without `GROUP BY` (`COUNT`/`SUM`/`AVG`/`MIN`/`MAX`) in streaming without materializing the entire table, and searches, updates, and deletions by integer primary key equality use direct paths to the rowid; joins, CTEs, windows, and complex groupings/sorts use the general evaluator. For loads with many writes or millions of rows continue to use PostgreSQL/MySQL and scale SQLite data accordingly.

