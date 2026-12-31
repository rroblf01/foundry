---
description: Modela tus datos con structs y tags, consulta con QuerySet genéricos, relaciones, agregados, transacciones, paginación por cursor, DataLoader y routers multi-base de datos.
---

# Modelos y ORM

> Modela tus datos con structs y tags, consulta con QuerySet genéricos, relaciones, agregados, transacciones y routers multi-base de datos.

!!! abstract "Archivos que vas a crear o modificar"
    - `blog/models.go` — define structs con `foundry.Model`, tags de campos y método `Meta()`.
    - `blog/migrations/` — migraciones generadas con `go run . makemigrations`.
    - `blog/views.go` — consultas con `foundry.Objects[T]()` y `QuerySet`.
    - `settings.go` — configuración de bases de datos y routers multi-DB.

## 1. Campos y opciones

Los tipos de campo se declaran con tags. Algunos ejemplos habituales:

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

También existen `DateField`, `TimeField`, `DurationField`, `EmailField`, `URLField`, `UUIDField`, `JSONField`, `BinaryField`, `FileField`, `ImageField`, `DecimalField`, campos positivos, `GenericIPAddressField`, `VectorField` y los campos de `contrib/postgres` y `contrib/gis`.

## 2. Relaciones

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

Las relaciones `ForeignKey`/`OneToOne` también pueden apuntar a modelos con clave primaria compuesta (`Meta.PrimaryKey`): `FK.Set` guarda la tupla (también en `FK.Keys`), y `Get`, filtros con el modelo o una tupla, `SelectRelated`, `PrefetchRelated`, `Related`, formularios/admin, arrays de la API y migraciones funcionan con la clave canónica codificada en una columna de texto; no se generan restricciones FK compuestas a nivel SQL ni joins anidados a través de la relación compuesta.

Las relaciones inversas tipadas permiten recorrer hijos desde el padre. `SelectRelated` resuelve etiquetas de relaciones en una consulta por relación y `PrefetchRelated` precarga colecciones. Las relaciones `M2M` implícitas generan automáticamente su tabla join en `makemigrations`/`migrate` (con claves foráneas `ON DELETE CASCADE`, unicidad por pareja e índice de la columna destino); si indicas `through=ModeloIntermedio`, la tabla la define ese modelo y no se crea una tabla implícita adicional.

### Seguir una clave foránea compuesta

Da un `Accessor` a la restricción para usarla como relación:

```go
{Name: "envio_pedido", Fields: []string{"Region", "Numero"}, To: "Pedido",
    ToFields: []string{"Region", "Numero"}, Accessor: "pedido"}

qs := foundry.Objects[Envio]().Filter("pedido__total__gt", 100).OrderBy("-pedido__total")
pedido, err := foundry.LoadRelated[Pedido](ctx, &envio, "pedido")
```

La siguen los filtros (también `"pedido", &pedido` y `pedido__isnull`), la
ordenación, `Values` y `GroupBy`. No es un campo del modelo: no tiene acceso
inverso, `SelectRelated` ni precarga.

## 3. QuerySet y lookups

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

Lookups disponibles: `exact`, `iexact`, `contains`/`icontains`, `startswith`/`istartswith`, `endswith`/`iendswith`, `in`, `gt`/`gte`/`lt`/`lte`, `range`, `isnull`, `regex`/`iregex`, `year`/`month`/`day`/`date`/`time` y traversal arbitrario de relaciones. `None()` devuelve un queryset vacío y `Explain` devuelve el plan en PostgreSQL/MySQL o `ErrNotSupported` en SQLite.

### Agrupación y agregación

```go
filas, err := foundry.Objects[Libro]().
    GroupBy("Autor__Nombre").
    Having("libros__gt", 1).
    OrderBy("-libros", "Autor__Nombre").
    Annotate(ctx,
        foundry.Count("ID").As("libros"),
        foundry.CountDistinct("Etiquetas__Nombre").As("etiquetas"))
// filas[0]["Autor__Nombre"], filas[0]["libros"]
```

- `GroupBy`, los campos agregados y `Aggregate` siguen relaciones. Los grupos
  relacionados usan como clave el nombre escrito; los campos propios, la columna.
- Para ordenar por el nombre de un agregado, llama a `GroupBy` antes de `OrderBy`.
- Se puede ordenar por agregados, campos agrupados y campos que una clave
  agrupada determina (`GroupBy("Autor").OrderBy("Autor__Nombre")`); ordenar por
  cualquier otro campo es un error.
- `Having` admite `exact`, `gt`, `gte`, `lt`, `lte`, `in`, `range` e `isnull`;
  los pares se combinan con AND.
- Como en Django, unir dos relaciones a-muchos multiplica las filas: usa
  `CountDistinct` al contar.
- `Agg.Where` genera `FILTER (WHERE ...)`, o un `CASE` en MySQL y MariaDB, que
  no tienen `GroupByRollup`, `GroupByCube` ni *grouping sets*.

### Índices y restricciones sobre expresiones

```go
orm.Meta{
    Indexes: []orm.Index{
        {Name: "usuario_email", Expressions: []string{"LOWER(email)", "creado DESC"}},
    },
    Constraints: []orm.Constraint{
        {Name: "usuario_nombre_ci", Expressions: []string{"LOWER(nombre)"}},
    },
}
```

`Expressions` sustituye a `Fields`, exige un nombre y es SQL sobre nombres de
columna escrito por el desarrollador. Admite `Condition` y `Unique`.

- PostgreSQL acepta cualquier expresión inmutable.
- MySQL 8.0.13+ acepta las que permite en índices funcionales. MariaDB no tiene
  índices sobre expresiones: `migrate` los rechaza; indexa una columna generada.
- El motor SQLite propio admite `LOWER`, `UPPER`, `LENGTH`, `ABS`, `COALESCE`,
  `NULLIF`, `SUBSTR`, `TRIM`, `LTRIM`, `RTRIM`, `REPLACE` y aritmética. Como en
  SQLite, `LOWER` y `UPPER` solo pliegan ASCII; las consultas no usan estos
  índices, que sirven para la unicidad.

## 3.1. Herencia multi-tabla

Un modelo puede heredar de otro modelo concreto incrustándolo como campo anónimo. La tabla hija guarda la columna de enlace `<parent>_ptr_id` como clave primaria y `REFERENCES parent(id) ON DELETE CASCADE`, más sus propios campos; las consultas hacen JOIN automático con la tabla padre, guardar/borrar actualiza ambas filas y las migraciones crean primero la tabla padre y después la hija. El padre debe tener una clave primaria de una sola columna; las relaciones M2M heredadas se consultan desde el modelo padre.

## 3.2 Paginación por cursor (keyset) y DataLoader

`PageByCursor(ctx, limit, cursor)` evita `OFFSET` profundos comparando las columnas ordenadas con la última fila de la página anterior y devuelve `(items, nextCursor, error)`:

```go
items, next, err := foundry.Objects[Producto]().Filter("Activo", true).
    OrderBy("-Creado", "ID").PageByCursor(ctx, 24, "")
```

Los campos de orden deben ser columnas escalares no nulas y estar seleccionadas; si falta la clave primaria se añade ascendente para desempatar. No admite `Distinct`, agrupación, operaciones de conjunto ni `Offset`; el cursor es opaco y valida la versión y la huella del orden de columnas.

Para evitar consultas repetidas en una petición, `orm.NewLoader[T]()` ofrece un mapa de identidad con singleflight y lotes por clave primaria simple:

```go
loader := orm.NewLoader[Producto]()
producto, err := loader.Load(ctx, 42)              // nil, nil si no existe
productos, err := loader.LoadMany(ctx, []any{1, 2, 3}) // map[any]*Producto; una consulta IN
_ = loader.Prime(producto)
_ = loader.Invalidate(42)
```

Crea un loader por petición y descártalo al terminar; los punteros devueltos se comparten dentro de esa petición y no se invalidan solos ante cambios en base de datos.

## 4. Transacciones y escritura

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
p, _, err2 := foundry.UpdateOrCreate[Producto](ctx, map[string]any{"Precio": 12}, "Nombre", "Teclado")
lote := []Producto{{Nombre: "Mouse"}, {Nombre: "Monitor"}}
err = foundry.BulkCreate(ctx, lote)
err = foundry.BulkUpdate(ctx, lote, "Nombre")
result, err := foundry.RawExec(ctx, `UPDATE tienda_productos SET activo = ? WHERE stock = 0`, false)
```

`F` también sigue relaciones directas, como en Django:
`Filter("Titulo", foundry.F("Autor__Nombre"))`. El valor se lee con una
subconsulta correlacionada y es NULL si alguna clave del camino es NULL. Las
relaciones inversas y muchos a muchos se rechazan.

`BulkCreate` divide las cargas grandes en lotes y admite las opciones de conflicto de Django: `foundry.BulkCreate(ctx, filas, foundry.BulkOptions{IgnoreConflicts: true})` o el upsert `foundry.BulkOptions{UniqueFields: []string{"sku"}, UpdateFields: []string{"stock"}}`. Con esas opciones los modelos no reciben clave primaria.

`Atomic` anida transacciones mediante savepoints; `InAtomic(ctx)` indica si el contexto ya está dentro de una transacción.

## 5. Múltiples bases de datos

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

Un alias vacío continúa al siguiente router y termina en `"default"`. Para pruebas o conexiones dinámicas existe `orm.SetDatabaseAlias(alias, connection)`.

`orm.NewReadReplicaRouter("principal", "replica1", "replica2")` añade reparto round-robin de lecturas entre réplicas sanas con `HealthCheck`, fallback al primario, ventana `ReadAfterWrite`, `RoutedContext(ctx)` y `orm.WithPrimaryRead(ctx)`. `Atomic` arranca en el primario; `AtomicOn(ctx, alias, fn)` y `AtomicWrite(ctx, modelo, fn)` permiten elegir alias. Dentro de una transacción todas las operaciones y relaciones usan la conexión transaccional; fuera, `SelectRelated`/`PrefetchRelated` van al alias de lectura elegido.

Para observabilidad de consultas usa `orm.SetQueryObserver` (desactivado por defecto, sin asignaciones) o `middleware.SlowQuery`; `QueryEvent` recibe SQL redactado, duración, filas, espera de pool y eventos de conexión/transacción.

## 6. Más ejemplos: consultas y migraciones

### Precarga de relaciones y consultas por lotes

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

### Migración generada y comandos

```bash title="Terminal"
go run . makemigrations                # escribe blog/migrations/0002_*.go
go run . migrate --plan                 # muestra el plan sin ejecutarlo
go run . migrate                        # aplica la migración
go run . showmigrations --graph
go run . sqlmigrate blog 0002           # previsualiza el SQL
go run . migrate --lint                 # avisa de operaciones destructivas
```

Para cambios online en PostgreSQL, `migrations.CreateIndex{..., Concurrently: true}` emite `CREATE INDEX CONCURRENTLY` (fuera de transacción), `migrate --lock-timeout`/`--statement-timeout` acotan la espera del lock y el tiempo de sentencia, y `migrations.BatchedBackfill` rellena tablas grandes por lotes con transacciones cortas. Consulta la [guía de migraciones](../migraciones.md) para el patrón expandir/contratar.

### Verificar el esquema desde el shell

```bash title="Terminal"
go run . shell
>>> Producto.Objects.Filter("Activo", true).OrderBy("-Precio").Limit(5).Values("Nombre", "Precio")
>>> Producto.Objects.Count()
>>> exit
```

!!! note "Rendimiento del motor SQLite nativo"
    El motor SQLite integrado actualiza in-place los árboles B-tree de tabla e índices en inserciones, actualizaciones y borrados comunes de una fila en tablas rowid sin claves foráneas ni celdas overflow (incluidos splits, separadores y lotes pequeños de `INSERT` multi-fila con valores constantes); los lotes multi-fila grandes, tablas con FK, payloads grandes, `WITHOUT ROWID` y coincidencias múltiples usan la reconstrucción completa verificada. Las consultas `SELECT` simples de una tabla filtran/proyectan/cuentan y calculan agregados sin `GROUP BY` (`COUNT`/`SUM`/`AVG`/`MIN`/`MAX`) en streaming sin materializar toda la tabla, y las búsquedas, actualizaciones y borrados por igualdad de clave primaria entera usan rutas directas al rowid; joins, CTE, ventanas y agrupaciones/ordenaciones complejas usan el evaluador general. Para cargas con muchas escrituras o millones de filas sigue usando PostgreSQL/MySQL y dimensiona los datos de SQLite en consecuencia.



## 7. Paginación, streaming y reintentos

```go
items, total, err := foundry.Objects[Libro]().OrderBy("-ID").Paginate(ctx, 2, 24)
err = foundry.Objects[Libro]().ForEach(ctx, func(libro *Libro) error {
    return exportar(libro)
}, 500)
err = orm.AtomicRetry(ctx, func(ctx context.Context) error { /* ... */ })
```

`Paginate` usa `COUNT(*) OVER ()` en una sola consulta (con fallback portable),
`ForEach` recorre por bloques y `AtomicRetry` reintenta transacciones ante
fallos de serialización o bloqueos mutuos. `PrefetchReverse[Comentario](ctx, libros, "comentarios")`
carga relaciones inversas en lote.

## Columnas generadas

Como el `GeneratedField` de Django, la opción `generated=` hace que la base de
datos calcule una columna a partir de otras:

```go
Total int `foundry:"IntegerField,generated=price * qty"`
```

La expresión es SQL sobre nombres de columna. La columna se almacena, es de solo
lectura y se vuelve a leer tras `Create`, `Save` y `BulkCreate`. Las migraciones
la reemplazan cuando cambia la expresión.
