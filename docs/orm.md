# ORM guide

Foundry's ORM mirrors Django's QuerySet API with Go generics. This guide covers
the advanced query helpers, batching, pagination, loaders, routing and row
locking.

## 1. Set operations

```go
active := orm.Objects[Post]().Filter("Published", true)
featured := orm.Objects[Post]().Filter("Featured", true)

union := active.Union(featured, false)        // UNION (deduplicated)
unionAll := active.Union(featured, true)      // UNION ALL
common := active.Intersection(featured, false)
onlyActive := active.Difference(featured, false)
```

All operands must be querysets for the same model. Results are deduplicated
unless `all` is true. Set operations compile to SQL on PostgreSQL and
MySQL/MariaDB and are evaluated in-memory by the SQLite query engine. Ordering
and limits on the left queryset apply to the combined result; SQLite's set
operation evaluator preserves operand order and ignores the final ordering.

## 2. Empty querysets

```go
empty := orm.Objects[Post]().None()
```

`None` adds a false predicate and a zero limit, so `All`, `Count`, `Exists` and
`First` behave like an empty set without touching rows.

## 3. Chunked iteration and batching

```go
iterator, err := orm.Objects[Post]().OrderBy("ID").Iterator(ctx, 500)
if err != nil {
    return err
}
defer iterator.Close()
for iterator.Next() {
    post := iterator.Value() // *Post
    process(post)
}
if err := iterator.Err(); err != nil {
    return err
}
```

`Iterator(ctx)` with no chunk size defaults to 2000 rows. Chunks are fetched
with `LIMIT`/`OFFSET`; without an explicit or model ordering the primary key is
used so chunks cannot overlap. `Item()` returns the row by value.

`ForEach` is the callback form for reports and exports; return `ErrStopIteration`
to stop early without an error:

```go
err := orm.Objects[Post]().Filter("Published", true).ForEach(ctx, func(post *Post) error {
    return export(post)
}, 500)
```

### Batching and projections

`orm.Batch` runs independent querysets on the same database alias in one
PostgreSQL pipelined round trip when possible and falls back to sequential
execution on SQLite, MySQL, transactions or single-item groups (a batch is not
an implicit transaction):

```go
posts := orm.NewBatchQuery(orm.Objects[Post]().Filter("Published", true))
authors := orm.NewBatchQuery(orm.Objects[Author]().OrderBy("Name"))
if err := orm.Batch(ctx, posts, authors); err != nil {
    return err
}
// posts.Items and authors.Items are now populated.
ids, err := orm.Pluck[int64](ctx, orm.Objects[Post](), "ID")
```

`orm.Pluck[V](ctx, qs, column)` extracts one typed column for lightweight
projections, page headers and ID lists.

## 3.1 Pagination

`Paginate(ctx, page, perPage)` returns the page and total count in one query on
PostgreSQL, SQLite and MySQL using `COUNT(*) OVER ()`; `DISTINCT`, grouping and
set operations automatically use the portable two-query fallback. `page` starts
at 1; a page past the end returns no items and the real total.

```go
items, total, err := orm.Objects[Post]().Filter("Published", true).
    OrderBy("-Created", "-ID").Paginate(ctx, 2, 24)
```

### 3.2 Keyset cursor pagination

`PageByCursor(ctx, limit, cursor)` avoids deep `OFFSET` scans by comparing the ordered columns with the last row of the previous page. It returns `(items, nextCursor, error)`; `nextCursor` is empty on the final page.

```go
items, next, err := orm.Objects[Post]().Filter("Published", true).
    OrderBy("-Created", "ID").PageByCursor(ctx, 24, "")
// Next request: same queryset ordering, pass next.
more, next, err := orm.Objects[Post]().Filter("Published", true).
    OrderBy("-Created", "ID").PageByCursor(ctx, 24, next)
```

Ordering fields must be selected, non-null scalar columns (relations, JSON, nullable fields, distinct, grouping, set operations and offsets are rejected with `ImproperlyConfigured`). If the primary key is not already in `OrderBy`, it is appended ascending to make the order deterministic. The cursor is opaque and validates the ordering signature. Avoid exposing it as a security credential; validate any user-supplied pagination parameters before passing them.

### 3.3 Request-scoped loader

`orm.NewLoader[T]()` creates a per-request identity map with singleflight and batching by primary key (single-column PKs; composite PKs return an error):

```go
loader := orm.NewLoader[User]()
loader.BatchWindow = 2 * time.Millisecond // zero defaults to 1ms; negative disables delay
user, err := loader.Load(ctx, 42)          // nil, nil when missing
users, err := loader.LoadMany(ctx, []any{1, 2, 3}) // one IN query, missing ids omitted
_ = loader.Prime(existingUser)
_ = loader.Invalidate(42)
```

Create and discard one loader per request or unit of work; it retains pointers only for its lifetime and does not invalidate on database changes. `LoadMany` batches distinct missing keys into one query and returns a map keyed by the supplied id values. Returned pointers are shared identity-map values, so treat them as read-only within the request.

### 3.4 Prefetching and retries

- `PrefetchRelated("Author", "Tags")` runs independent relations concurrently
  (bounded to four) and batches M2M loading into two queries.
- `PrefetchReverse[Comment](ctx, posts, "comments")` loads reverse foreign-key
  children for a batch of parents in one query and returns `map[int64][]Comment`.
- `AtomicRetry(ctx, fn)` retries a whole transaction on serialization/deadlocks
  with capped exponential backoff; customize via `AtomicRetryPolicy` and test
  errors with `IsRetryable`.
- `Filter("Author__in", ids)` filters a foreign key directly by a list of keys.

### Bulk insert and upsert

`BulkCreate` splits large inputs into batches (one transaction) and accepts
Django's conflict options:

```go
orm.BulkCreate(ctx, items, orm.BulkOptions{BatchSize: 500})
orm.BulkCreate(ctx, items, orm.BulkOptions{IgnoreConflicts: true})
orm.BulkCreate(ctx, items, orm.BulkOptions{
    UniqueFields: []string{"sku"},
    UpdateFields: []string{"qty", "price"},
})
```

With conflict options the models do not receive primary keys. MySQL applies
`INSERT IGNORE` (which also downgrades other errors to warnings) and
`ON DUPLICATE KEY UPDATE`, which reacts to any unique index.

## 4. EXPLAIN

```go
lines, err := orm.Objects[Post]().Filter("Published", true).Explain(ctx, false)
```

`Explain` compiles the same statement as `All` and runs `EXPLAIN` (`EXPLAIN
ANALYZE` on PostgreSQL when `analyze` is true). It returns one string per plan
row. SQLite returns `errs.ErrNotSupported` because the built-in engine does not
expose a query planner; use PostgreSQL or MySQL for plan inspection.

## 5. Multi-database routing

```go
orm.RegisterRouter(myRouter{}) // DBForRead/DBForWrite return aliases

posts, err := orm.Objects[Post]().Routed().All(ctx) // read alias
post := &Post{Title: "new"}
err = orm.CreateRouted(ctx, post)                  // write alias
err = orm.SaveRouted(ctx, post)
err = orm.DeleteRouted(ctx, post)
```

- `Routed` applies `ReadDatabaseFor(table)`; writes use `WriteDatabaseFor`.
- Empty router results fall through to the next router and then `"default"`.
- `orm.SetDatabaseAlias(alias, connection)` injects test/custom aliases.
- Explicit aliases remain available with `Using`, `CreateOn`, `SaveOn` and
  `DeleteOn`.
- `orm.NewReadReplicaRouter(primary, replicas...)` provides round-robin healthy
  replica reads, `HealthCheck` fallback, a `ReadAfterWrite` window, context
  routing via `RoutedContext(ctx)` and `orm.WithPrimaryRead(ctx)`.
- `Atomic` starts on the primary when a `ReadReplicaRouter` is registered;
  `AtomicOn(ctx, alias, fn)` and `AtomicWrite(ctx, model, fn)` target explicit
  aliases. Inside a transaction every ORM call, relationship load and routed
  helper uses the transaction connection (write alias); outside transactions
  `SelectRelated`/`PrefetchRelated` follow the routed read alias.
- Use `orm.SetQueryObserver` / `orm.SetQueryObserver(nil)` for redacted query
  timing and connection lifecycle events; see [Observability](observability.md).

## 6. Row locking

```go
posts, err := orm.Objects[Post]().
    Filter("Published", true).
    SelectForUpdateOf("posts").
    All(ctx)
```

`SelectForUpdateOf` implies `SelectForUpdate` and emits `FOR UPDATE OF <tables>`
on PostgreSQL. MySQL/MariaDB ignore the table list (the rows are still locked)
and SQLite ignores row locking entirely.

## 7. Model inheritance

Foundry supports embedded abstract field structs (their fields are copied into
each model table), proxy models (`Meta.ProxyOf`, sharing another model's
table) and multi-table inheritance by embedding a concrete registered parent:

```go
type Place struct {
    orm.Model
    Name string `foundry:"CharField,max_length=100"`
}

type Restaurant struct {
    Place
    ServesPizza bool `foundry:"BooleanField,default=false"`
}
```

The `restaurants` table stores only `place_ptr_id` (primary key and
`REFERENCES places(id) ON DELETE CASCADE`) plus child columns. `Objects[Restaurant]()`
joins the parent automatically, filters/ordering/values accept inherited and
child fields, `Create` inserts parent then child, `Save` updates both,
`Delete` removes child and parent, and `SchemaFor`/migrations emit the parent
`CreateModel` before the child link table. The parent must use a single-column
primary key; inherited M2M relations are accessed through the parent model. See
[Scope and exclusions](scope_and_exclusions.md).

### Composite-key relations

`ForeignKey` and `OneToOne` fields can target models with
`Meta.PrimaryKey: []string{...}` composite keys. `FK.Set(&target)` stores the
key tuple (also exposed as `FK.Keys`); `FK.Get`, `Filter("Relation", target)`,
`Filter("Relation", []any{"a", 1})`, `SelectRelated`, `PrefetchRelated`,
`Related`, `ModelForm`/admin choices, API serializer arrays and migration
metadata all understand the encoded tuple. The physical column remains a
single canonical text key; nested joins through a composite relation are not
generated and that text column has no database constraint.

For a database-enforced multi-column foreign key, keep the key parts as ordinary
fields and declare a constraint:

```go
func (OrderLine) Meta() orm.Meta {
    return orm.Meta{Constraints: []orm.Constraint{{
        Name:     "line_order",
        Fields:   []string{"TenantID", "OrderNumber"},
        To:       "Order",                        // or "app.Order", or a table name
        ToFields: []string{"TenantID", "Number"}, // defaults to Order's primary key
        OnDelete: "CASCADE",
    }}}
}
```

The referenced columns must be the primary key or be covered by
`UniqueTogether`/a unique constraint, and have matching types. It works on
PostgreSQL, MySQL and SQLite; `OnDelete` is applied by the database, so no
delete signals are sent for cascaded rows. It does not add a `FK[T]` accessor.

### Following a composite foreign key

Give the constraint an `Accessor` to use it as a relation:

```go
{Name: "shipment_order", Fields: []string{"Region", "Number"}, To: "Order",
    ToFields: []string{"Region", "Number"}, Accessor: "order"}

qs := foundry.Objects[Shipment]().Filter("order__total__gt", 100).OrderBy("-order__total")
order, err := foundry.LoadRelated[Order](ctx, &shipment, "order")
```

Filters (also `"order", &order` and `order__isnull`), ordering, `Values` and
`GroupBy` follow it, on its own or after other relations. It is not a model
field: there is no reverse accessor, `SelectRelated` or prefetch for it.

## Expressions and membership

`F` refers to a column, and expressions nest:

```go
// UPDATE ... SET price = (price - discount) * 2
_, err := foundry.Objects[Product]().Update(ctx,
    "Price", foundry.F("Price").Sub(foundry.F("Discount")).Mul(2))

found, err := foundry.Objects[Product]().Filter("Active", true).Contains(ctx, product)
```

`F` also follows forward relations, as in Django:
`Filter("Title", foundry.F("Author__Name"))`. The value is read with a
correlated subquery and is NULL when a key on the way is NULL. Reverse and
many-to-many relations are rejected.

`Add`, `Sub`, `Mul`, `Div` and `Mod` are available. Dividing two integers
truncates on PostgreSQL and SQLite; MySQL returns a decimal.

## Ordering and values across relations

```go
books := foundry.Objects[Book]().OrderBy("-Author__Name", "pk")
rows, err := books.Values(ctx, "Title", "Author__Name")   // rows[0]["Author__Name"]
```

`OrderBy`, `Values`, `ValuesList` and `Pluck` follow forward and reverse
relations with LEFT JOINs. As in Django, going through a to-many relation
returns one row per related object; `Count` ignores the ordering. `pk` works
there too. `Meta.Ordering` is limited to own fields.

## Grouping and aggregation

```go
rows, err := foundry.Objects[Book]().
    GroupBy("Author__Name").
    Having("books__gt", 1).
    OrderBy("-books", "Author__Name").
    Annotate(ctx,
        foundry.Count("ID").As("books"),
        foundry.Sum("Reviews__Stars").As("stars"),
        foundry.CountDistinct("Tags__Label").As("labels"))
// rows[0]["Author__Name"], rows[0]["books"]
```

- `GroupBy`, the aggregated fields and `Aggregate` follow relations. Related
  groups are keyed by the name you wrote, own fields by column name.
- Call `GroupBy` before `OrderBy` when ordering by an aggregate name.
- Ordering accepts aggregate names, grouped fields and fields that a grouped key
  determines (`GroupBy("Author").OrderBy("Author__Name")`). Ordering by anything
  else is an error rather than a silent change of the groups.
- `Having` takes `exact`, `gt`, `gte`, `lt`, `lte`, `in`, `range` and `isnull`
  on an aggregate or grouped field; pairs are combined with AND.
- As in Django, joining two to-many relations multiplies the rows: use
  `CountDistinct` when counting.
- `Agg.Where` becomes `FILTER (WHERE ...)`, or a `CASE` on MySQL and MariaDB.
  Those servers have no `GroupByRollup`, `GroupByCube` or grouping sets.

## Indexes and constraints

```go
func (Subscription) Meta() orm.Meta {
    return orm.Meta{
        Indexes: []orm.Index{
            // "-" sorts that column descending.
            {Fields: []string{"-CreatedAt"}},
            // Partial index: only the rows matching the SQL condition.
            {Name: "sub_open", Fields: []string{"Owner"}, Condition: "cancelled = false"},
        },
        Constraints: []orm.Constraint{
            // Conditional UniqueConstraint: one active plan per owner.
            {Name: "one_active_plan", Fields: []string{"Owner"}, Condition: "state = 'active'"},
        },
    }
}
```

`Condition` is raw SQL using column names (Django's `condition=Q(...)`). It works
on PostgreSQL and SQLite. MySQL has no partial indexes: a plain conditional index
covers every row, and a conditional unique constraint is rejected.

### Expression indexes

```go
orm.Meta{
    Indexes: []orm.Index{
        // Django's Index(Lower("email"), "-created", name="user_email").
        {Name: "user_email", Expressions: []string{"LOWER(email)", "created DESC"}},
    },
    Constraints: []orm.Constraint{
        // UniqueConstraint(Lower("username"), name="user_name_ci").
        {Name: "user_name_ci", Expressions: []string{"LOWER(username)"}},
    },
}
```

`Expressions` replaces `Fields`, needs a name and is SQL over column names,
written by the developer. It works with `Condition` and `Unique`.

- PostgreSQL takes any immutable expression.
- MySQL 8.0.13+ takes any expression it accepts as a functional key part.
  MariaDB has no expression indexes: `migrate` refuses them; index a
  `generated` column instead.
- The built-in SQLite engine supports `LOWER`, `UPPER`, `LENGTH`, `ABS`,
  `COALESCE`, `NULLIF`, `SUBSTR`, `TRIM`, `LTRIM`, `RTRIM`, `REPLACE` and
  arithmetic. As in SQLite, `LOWER` and `UPPER` fold ASCII only, so accented
  capitals are distinct values; queries do not use these indexes, which serve
  uniqueness and other SQLite readers of the file.

## 7.1 SQLite FTS5 tables

The SQLite engine supports a native FTS5 virtual-table subset for full-text
search. Create the table with raw SQL or a migration `RunSQL` operation, then
query it with `MATCH` through `orm.Raw` or `search.SQLiteRanked`:

```sql
CREATE VIRTUAL TABLE post_fts USING fts5(title, body);
```

```go
posts, err := search.SQLiteRanked[Post](ctx, term, "Title", "Body")
```

The shadow index is maintained automatically on insert, update and delete and
removed by `DROP TABLE`. See [Scope and exclusions](scope_and_exclusions.md)
for `bm25()`, `snippet()`, `highlight()` and the `unicode61`/`ascii`/`porter`
tokenizers; FTS3/4 and the `trigram` tokenizer are not implemented.

## 8. Context cancellation

Pass the request or operation context to every queryset, save and transaction
call. Cancelled or expired contexts return `context.Canceled` /
`context.DeadlineExceeded` from ORM and driver operations instead of executing
in the background. See [Concurrency and cancellation](concurrency.md) for the
full model.

## Transaction callbacks and signals

`orm.OnCommit(ctx, fn)` runs `fn` after the outermost `Atomic` block commits and
drops it if the block (or its savepoint) rolls back. Outside a transaction it
runs immediately.

`QuerySet.Delete` sends `signals.PreDelete`/`PostDelete` for every row when a
receiver is connected; rows removed by database cascades send nothing. `M2M.Add`,
`Remove` and `Clear` send `signals.M2MChanged` with `action` (`pre_add`,
`post_add`, `pre_remove`, `post_remove`, `pre_clear`, `post_clear`), `owner_id`
and `pk_set`; the sender is the join table name.

## Relations, date parts and subqueries in filters

```go
authors.Filter("posts__title__icontains", "go")     // reverse relation (related_name)
posts.Filter("created__year__gte", 2025)            // also __date__lt, __month__in...
posts.Filter("author__in", authors.Filter("active", true))
authors.Filter("pk__in", posts.ValuesQuery("Author"))
authors.FilterQ(orm.Exists(posts.Filter("Author", orm.OuterRef{Column: "id"})))
```

Without a `related_name` a reverse relation is named after the model in lower
case. Each condition on a multi-valued relation is matched independently, like
chained `filter()` calls in Django. Ordering and aggregating across reverse
relations are not supported.

## Model validation

`orm.FullClean(ctx, &post)` is Django's `full_clean`: it checks required
(non-blank) values, `choices`, `max_length`, field validators, the model's
`Validate` hook, `unique_for_*` and uniqueness (`unique`, `unique_together` and
unique constraints over fields), returning `*errs.ValidationError`. `Save`
does not call it. `orm.Display(&post, "Status")` is `get_status_display`.

The model hook is Django's `clean`. Declare either signature:

```go
func (p *Post) Validate() error                      // or
func (p *Post) Validate(ctx context.Context) error   // to query the database
```

## Generated columns

Like Django's `GeneratedField`, a `generated=` tag makes the database compute a
column from the others:

```go
type Line struct {
    orm.Model
    ID    int64 `foundry:"BigAutoField,primary_key"`
    Price int   `foundry:"IntegerField"`
    Qty   int   `foundry:"IntegerField"`
    Total int   `foundry:"IntegerField,generated=price * qty"`
}
```

The expression is SQL over column names, so keep to what your databases share.
The column is stored (not virtual), read-only and reloaded after `Create`,
`Save` and `BulkCreate`. Migrations replace it when the expression changes.
`QuerySet.Update` changes it in the database but not in objects already loaded.

## Random order, reverse and `set()`

`OrderBy("?")` shuffles rows, `Reverse()` flips the ordering and
`post.Tags.Set(ctx, a, b)` replaces a many-to-many relation, like Django's
`set()`.

## Annotations and custom prefetches

```go
rows, err := orm.Objects[Author]().
	Alias("books", orm.AggregateOf("books", orm.CountAgg(""))).
	Filter("books__gt", 1).
	OrderBy("-books").
	Annotated(ctx) // []orm.Annotated[Author]; rows[0].Int("books")

authors, err := orm.Objects[Author]().PrefetchWith(
	orm.Prefetch("books", orm.Objects[Book]().OrderBy("-year"), "Recent")).All(ctx)
```

`Alias` must come before the `Filter`, `Exclude` or `OrderBy` that uses it (`Q`
expressions do not see aliases). The `to_attr` field is a slice declared with
`foundry:"-"`.
