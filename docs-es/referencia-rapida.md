---
description: Referencia rápida de Foundry: comandos, tags de campos ORM, lookups, campos de formularios, tags y filtros de plantillas, opciones del admin y endpoints API.
---

# Referencia rápida

Chuleta de consulta para el día a día. Usa la búsqueda de la cabecera (atajo `/`) para encontrar detalles y ejemplos completos; cada sección enlaza con la página que la desarrolla.

## Comandos

```bash title="Terminal"
# Proyecto (go run .)
go run . check [--deploy]
go run . migrate [--plan|--lint|--fake|--fake-initial|--lock-timeout=D|--statement-timeout=D] [app]
go run . migrate --unapply blog | go run . migrate --rollback 1
go run . makemigrations [--check|--empty|--merge|--squash|--run-python|--no-optimize|--name NAME] [app]
go run . showmigrations [--plan|--graph] [app]
go run . sqlmigrate blog 0002
go run . optimizemigration blog 0002 [--check]
go run . runserver [addr:port]
go run . serve --addr :8080 [--tls-cert f --tls-key f] [--max-body-bytes N]
go run . shell [-c 'Post.Objects.Count()']
go run . createsuperuser --username admin --email a@b.c --password secret
go run . changepassword username --password nueva
go run . collectstatic [--clear] [--dry-run] [--hashed] [--precompress] [--manifest=staticfiles.json]
go run . dumpdata blog.Post --format=json --indent=2 --output=posts.json
go run . loaddata posts.json
go run . testserver --fixture=posts.json
go run . inspectdb [--database=default] [--table=NAME]
go run . dbshell [--database=default]
go run . clearsessions
go run . flush
go run . diffsettings
go run . sendtestemail you@example.com
go run . findstatic css/site.css
go run . startapp shop
go run . createcachetable
go run . sqlsequencereset
go run . remove_stale_contenttypes [--noinput]
go run . makemessages --locale=es,en
go run . compilemessages [--locale=es]

# Generador (binario foundry, no está en go run . help)
foundry startproject mysite
foundry startapp articulos [--crud]
```

Referencia completa: [Instalación y comandos](instalacion-cli.md) y [Migraciones](migraciones.md).

## Campos de modelo (`foundry:"..."`)

Modelo mínimo:

```go title="blog/models.go"
type Post struct {
    foundry.Model
    Title     string    `foundry:"CharField,max_length=200"`
    Slug      string    `foundry:"SlugField,unique"`
    Body      string    `foundry:"TextField,blank"`
    Published bool      `foundry:"BooleanField,default=false,index"`
    Created   time.Time `foundry:"DateTimeField,auto_now_add"`
}

func (Post) Meta() foundry.Meta {
    return foundry.Meta{TableName: "blog_posts", Ordering: []string{"-Created"}}
}

func init() { foundry.Register[Post]() }
```

| Tipo | Nombres de campo |
| --- | --- |
| Texto | `CharField` (exige `max_length`), `TextField`, `SlugField`, `EmailField`, `URLField`, `GenericIPAddressField`, `IPAddressField`, `UUIDField`, `FilePathField` |
| Números | `IntegerField`, `BigIntegerField`, `SmallIntegerField`, `PositiveIntegerField`, `PositiveBigIntegerField`, `PositiveSmallIntegerField`, `DecimalField` (`max_digits`/`decimal_places`), `FloatField` |
| Booleanos y fechas | `BooleanField`, `DateField`, `DateTimeField`, `TimeField`, `DurationField` |
| Datos | `JSONField`, `BinaryField`, `VectorField`, `FileField`, `ImageField` |
| Relaciones | `foundry.FK[T]` con `ForeignKey`/`OneToOne` y `on_delete`, `foundry.M2M[T]` con `ManyToMany` y `related_name`/`through` |
| PostgreSQL/GIS | `ArrayField` (`base_type`), `HStoreField`, `RangeField` (`range_type`), `GeometryField`/`PointField` (`srid`) |

Opciones de tag: `max_length`, `max_digits`, `decimal_places`, `null`, `blank`, `unique`, `primary_key`, `default`, `db_default`, `choices`, `verbose_name`, `help_text`, `editable`, `db_index`, `index`, `column`/`db_column`, `unique_for_date`, `unique_for_month`, `unique_for_year`, `auto_now_add`, `auto_now`, `upload_to`, `max_size`, `extensions`, `min_width`, `min_height`, `max_width`, `max_height`, `on_delete`, `related_name`, `through`, `base_type`, `range_type`, `srid`.

`Meta()` acepta `TableName`, `Ordering`, `VerboseName`, `AppLabel`, `UniqueTogether`, `Indexes`, `PrimaryKey`, `NaturalKey`, `Validators`, `Constraints`, `GetLatestBy`, `Permissions`, `DefaultPermissions`, `OrderWithRespectTo` y `Managed`.

En `Indexes`, un campo con prefijo `-` se indexa en orden descendente y `Condition` (SQL sobre nombres de columna) crea un índice parcial. Una restricción única con `Condition` equivale al `UniqueConstraint(condition=...)` de Django. Funciona en PostgreSQL y SQLite; MySQL no tiene índices parciales (se indexan todas las filas y la unicidad condicional se rechaza).

`OrderBy`, `Values`, `ValuesList` y `Pluck` atraviesan relaciones (`OrderBy("-Author__Name")`, `Values(ctx, "Title", "Author__Name")`) y aceptan `pk`.

Las expresiones `F` se anidan (`F("Price").Sub(F("Discount")).Mul(2)`) y admiten `Add`, `Sub`, `Mul`, `Div` y `Mod`; `QuerySet.Contains(ctx, objeto)` equivale a `contains()` de Django.

Para una clave foránea compuesta, declara una restricción con `Fields`, `To` (modelo o tabla), `ToFields` (por defecto, la clave primaria del destino) y `OnDelete`: `{Name: "line_order", Fields: []string{"TenantID", "OrderNumber"}, To: "Order", ToFields: []string{"TenantID", "Number"}, OnDelete: "CASCADE"}`. Las columnas referenciadas deben ser clave primaria o únicas. La aplica la base de datos (PostgreSQL, MySQL y SQLite), así que las filas borradas en cascada no envían señales.

## Lookups y QuerySet

Lookups: `exact` (vacío), `iexact`, `contains`, `icontains`, `startswith`, `istartswith`, `endswith`, `iendswith`, `in`, `gt`, `gte`, `lt`, `lte`, `range`, `isnull`, `regex`, `iregex`, `year`, `month`, `day`, `hour`, `minute`, `second`, `week`, `week_day`, `quarter`, `iso_year`, `iso_week`, `day_of_year`, `date`, `time`. Traversal con `__` (`Author__Name__icontains`), JSON (`Data__key`), M2M y relaciones inversas. En PostgreSQL: `trigram_similar`, `trigram`, `trigram_word_similar`, `trigram_strict_word_similar`, lookups de arrays/hstore/rangos y funciones espaciales.

```go title="consultas"
qs := foundry.Objects[Post]().
    Filter("Published", true).
    Filter("Title__icontains", "django").
    Exclude("Body__isnull", true).
    OrderBy("-Created").
    Limit(20)

posts, err := qs.All(ctx)
n, err := foundry.Objects[Post]().Filter("Published", true).Count(ctx)
```

Métodos de `QuerySet[T]`: `Filter`, `Exclude`, `FilterQ` (con `Q(...).And(...).Or(...).Not()`), `None`, `Clone`, `OrderBy`, `OrderByExpr`, `Limit`, `Offset`, `Distinct`, `Only`, `Defer`, `Using`, `SelectRelated`, `PrefetchRelated`, `SelectForUpdate`, `SelectForUpdateNowait`, `SelectForUpdateSkipLocked`, `SelectForUpdateOf`, `All`, `First`, `Last`, `Get`, `Count`, `Exists`, `Values`, `ValuesList`, `Dates`, `Datetimes`, `Update`, `Delete`, `Create`, `BulkCreate`, `BulkUpdate`, `Iterator(ctx, chunkSize)`, `ForEach(ctx, fn, chunkSize)`, `Paginate(ctx, page, perPage)`, `PageByCursor(ctx, limit, cursor)`, `Explain(ctx, analyze)`, `Union`/`Intersection`/`Difference`, `Routed`. Helpers: `GetOrCreate[T]`, `UpdateOrCreate[T]`, `BulkCreate[T]`, `BulkUpdate[T]`, `Raw[T]`, `RawExec`, `Atomic`, `InAtomic`, `AtomicRetry`, `AtomicRetryPolicy`, `IsRetryable`, `PrefetchReverse[Child](ctx, parents, relatedName)`, `Batch(ctx, items...)`, `NewBatchQuery[T](qs)`, `Pluck[V](ctx, qs, column)`, `NewLoader[T]()` (`Load`, `LoadMany`, `Prime`, `Invalidate`), `RoutedContext(ctx)`, `WithPrimaryRead(ctx)`, `AtomicOn(ctx, alias, fn)`, `AtomicWrite(ctx, model, fn)`. Agregados: `Aggregate`, `Annotate`, `AnnotateExpressions`; expresiones: `F`, `Sum`, `Avg`, `Min`, `Max`, `Count`, `Case`/`When`, `Cast`, `Coalesce`, `Func`, `Extract`, `DateAdd`, `DateSub`, `Trunc*`, ventanas (`WindowFunc`, `RowNumber`, `Rank`, `Lag`, `Lead`…).

## Formularios

```go title="blog/forms.go"
autorOps, _ := orm.OpsFor[Autor]()
etiquetaOps, _ := orm.OpsFor[Etiqueta]()

form := forms.New(
    forms.Char("Nombre", forms.Required(), forms.MaxLength(120), forms.Help("...")),
    forms.Email("Email", forms.Required()),
    forms.Password("Clave", forms.Required(), forms.MinLength(8)),
    forms.Text("Mensaje", forms.Required()),
    forms.Integer("Cantidad", forms.Required()),
    forms.Float("Precio"),
    forms.Boolean("Publicado"),
    forms.Date("Fecha"),
    forms.DateTime("FechaHora"),
    forms.Time("Hora"),
    forms.SplitDateTime("Inicio"),
    forms.Duration("Duracion"),
    forms.IP("Direccion"),
    forms.ChoiceField("Estado", forms.Options(
        forms.Choice{Value: "activo", Label: "Activo"},
        forms.Choice{Value: "inactivo", Label: "Inactivo"},
    )),
    forms.ModelChoiceField("Autor", autorOps, forms.Required()),
    forms.ModelMultipleChoiceField("Etiquetas", etiquetaOps),
    forms.File("Adjunto", forms.Required()),
    forms.Image("Foto", forms.Required()),
)
```

Opciones de campo: `Label`, `Help`, `Required`, `Disabled`, `MaxLength`, `MinLength`, `Initial`, `WithMedia`, `Validators`, `Attrs`, `Options`, `ChoiceLabel`. Métodos de `Form`: `Bind(url.Values)`, `BindFiles`, `BindRequest(*http.Request)`, `BindStreamingRequest(*http.Request)`, `Close()`, `Enctype()`, `IsValid()`, `CleanedData()`, `Errors()`, `AddError()`, `AddFieldError()`, `SetInitial()`, `SetPrefix()`, `SetFieldWidget()`, `Value()`, `AsDiv()`, `AsP()`, `AsUl()`, `AsTable()`, `FieldDiv()`, `FieldP()`, `FieldUl()`, `FieldTable()`, `BoundFields()`, `NonFieldErrors()`, `Media()`; `forms.DefaultCSS` estiliza los formularios. `NewModelForm[T]()` crea un `ModelForm[T]` con `Save(ctx, *T)`, `SaveM2M`, `SetInitialModel(ctx, object)` y `Schema()`. `NewFormSet`/`NewModelFormSet`/`NewInlineFormSet` usan `TOTAL_FORMS`, `INITIAL_FORMS`, `MIN_NUM_FORMS`, `MAX_NUM_FORMS` y `DELETE`.

## Plantillas

Tags integrados: `{% if %}`/`{% elif %}`/`{% else %}`/`{% endif %}`, `{% for x in lista %}...{% empty %}...{% endfor %}`, `{% extends %}`, `{% block %}`, `{% include %}`, `{% with %}`, `{% spaceless %}`, `{% autoescape on/off %}`, `{% url %}`, `{% csrf_token %}`, `{% static %}`, `{% load %}`, `{% trans %}`/`{% translate %}`, `{% now %}`, `{% firstof %}`, `{% cycle %}`, `{% widthratio %}`, `{% ifchanged %}`, `{% filter %}`, `{% lorem %}`, `{% regroup %}`, `{% templatetag %}`, `{% comment %}`/`{% raw %}`/`{% verbatim %}`. Con `Engine.FragmentCache`, `{% cache key timeout [tags...] %}...{% endcache %}` cachea el bloque y `Engine.InvalidateFragmentTag(ctx, tag)` invalida por etiqueta.

Filtros integrados: `escape`/`force_escape`, `safe`, `default`, `default_if_none`, `length`, `join`, `slice`, `add`, `truncatechars`, `truncatewords`, `truncatechars_html`, `truncatewords_html`, `linebreaks`, `linebreaksbr`, `striptags`, `urlize`, `urlizetrunc`, `date`, `time`, `timesince`, `timeuntil`, `localtime`, `filesizeformat`, `slugify`, `lower`, `upper`, `capfirst`, `title`, `yesno`, `pluralize`, `json_script`, `dictsort`/`dictsortreversed`, `floatformat`, `wordcount`, `wordwrap`, `escapejs`, `addslashes`, `center`, `ljust`, `rjust`, `cut`, `make_list`, `slice`, `phone2numeric`, `stringformat`, `divisibleby`, `get_digit`, `linenumbers`, `pprint`, `safeseq`, `trans`. `humanize` añade `intcomma`, `intword`, `ordinal`, `apnumber`, `naturaltime`, `naturalday` tras `humanize.Register(engine)`.

Registra tus propios filtros y tags con `engine.RegisterFilter(name, func(value any, args []any) (any, error))`, `engine.RegisterTag(name, func(args []any, data templates.D) (any, error))` y `engine.RegisterLibrary(name, templates.Library{Tags: ..., Filters: ...})` para `{% load %}`.

## Admin (`admin.Options`)

`VerboseName`, `ListDisplay`, `ListDisplayLinks`, `EmptyValueDisplay`, `SortableBy`, `DisplayOrderFields`, `DisplayLabels`, `DisplayFuncs`, `ActionsOnTop`/`ActionsOnBottom`, `ListFilter`, `CustomFilters`, `GetCustomFilters`, `SearchFields` (por defecto `icontains`; prefijo `=` exacto, `^` `istartswith`), `Ordering`, `ListPerPage`, `ListMaxShowAll`, `ShowFullResultCount`, `Actions`, `Inlines`, `Fieldsets`, `Fields`, `Exclude`, `ReadOnlyFields`, `SensitiveFields`, `ListEditable`, `ListSelectRelated`, `DateHierarchy`, `SplitDateTimeFields`, `RadioFields`, `FilterHorizontal`, `FilterVertical`, `PrepopulatedFields`, `SaveOnTop`, `SaveAs`, `ShowSave`/`ShowSaveAndContinue`/`ShowSaveAndAddAnother`/`ShowDelete`/`ShowClose`, `RawIdFields`, `AutocompleteFields`, `Form`, `FieldOverrides`, `ViewOnSite`, `ResponseAdd`/`ResponseChange`/`ResponseDelete`, `ChangeMessage`, `MessageUser`, `LogAddition`/`LogChange`/`LogDeletion`.

Hooks dinámicos en `Options`: `GetListDisplay`, `GetListFilter`, `GetSearchFields`, `GetOrdering`, `GetReadonlyFields`, `GetActions`, `GetAction`, `GetFields`, `GetFieldsets`, `GetForm`, `GetInlineInstances`/`GetFormsets`, `FormfieldForDbField`/`FormfieldForForeignKey`/`FormfieldForManyToMany`/`FormfieldForChoiceField`, `HasViewPermission`/`HasAddPermission`/`HasChangePermission`/`HasDeletePermission`. `RegisterWith[T](site, opts, admin.TypedHooks[T]{GetQueryset: ..., GetSearchResults: ..., ApplyFilter: ...})` añade hooks tipados de queryset. Inlines: `InlineFor[T]`, `EditableInlineFor[T]`, `TabularInlineFor[T]`, `StackedInlineFor[T]`, `CustomInline`. Sitios: `admin.DefaultSite`, `admin.NewSite(title)`, `admin.SetSite` y `RegisterOn`.

## API JSON

| Método | Ruta | Acción |
| --- | --- | --- |
| `GET` | `/api/posts/` | Lista paginada `{count,next,previous,results}` |
| `POST` | `/api/posts/` | Crear |
| `GET` | `/api/posts/{id}/` | Detalle |
| `PUT`/`PATCH` | `/api/posts/{id}/` | Actualizar (PATCH parcial) |
| `DELETE` | `/api/posts/{id}/` | Eliminar |

Query params: `page`, `page_size`, `search`, `ordering`, filtros exactos de `FilterFields`. Cabecera `Authorization: Bearer <token>`; `api.JWTAuth` (`Issue`, `Authenticate`, `Verify`: HS256 con `sub`/`iat`/`exp`/`iss`), `api.StaticTokenAuth` y `api.RequireAuth`. `ViewSet[T]` admite `Serializer`, `Queryset`, `LookupField`/`LookupParam`, `PerPage`/`MaxPerPage`, `FilterFields`, `SearchFields`, `OrderingFields`, `Authenticator`, `Permission`. `Router.OpenAPI` genera el documento y `OpenAPIHandler` lo sirve; `SwaggerUIHandler` sirve Swagger UI embebida y deshabilitada por defecto con `SwaggerUIOptions{Enabled, Title, SpecURL}`.

## Settings imprescindibles

`SecretKey`, `Debug`, `AllowedHosts`, `InstalledApps`, `Databases` (`default` obligatorio; `Engine`, `Name`, `User`, `Password`, `Host`, `Port`, `Path`, `Options`, `MaxOpenConns`, `MaxIdleConns`, `ConnMaxLifetime`, `TestName`), `Middleware`, `Templates` (`[]TemplateDir{{Dir, AppDirs}}`), `TimeZone`, `UseTZ`, `LanguageCode`, `LocalePaths`, `StaticURL`, `StaticRoot`, `StaticFilesDirs`, `DefaultAutoField`, `Email*`, `AuthenticationBackends`, `SessionCookieSecure`, `CSRFCookieSecure`, `LoginRateLimit`/`LoginRateWindow`, `PasswordResetRateLimit`/`PasswordResetRateWindow`, `SecurityHSTS*`, `SecuritySSLRedirect*`, `SecurityXFrameOptions`, `SecurityReferrerPolicy`, `SecurityContentSecurityPolicy`, `Cache*`, `Drain`, `RootHandler`.

Consulta [Configuración](configuracion.md) para todas las tablas y valores por defecto.

## Convenciones de los ejemplos

Cada bloque con `title="archivo"` indica la ruta objetivo. Los imports siempre son de la biblioteca estándar o `github.com/rroblf01/foundry/v3/...`; Foundry no usa dependencias externas. Si copias un ejemplo, ejecuta `gofmt` y `go build ./...` para detectar imports o tipos que falten.
