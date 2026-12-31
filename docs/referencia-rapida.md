---
description: Foundry quick reference: commands, ORM field tags, lookups, form fields, template tags and filters, admin options and API endpoints.
---

# Quick reference

A day-to-day reference sheet. Use the header search (`/` shortcut) to find details and full examples; each section links to the page that develops it.

## Commands

```bash title="Terminal"
# Project (go run .)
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
go run . changepassword username --password new-password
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

# Generator (foundry binary, not listed in go run . help)
foundry startproject mysite
foundry startapp articulos [--crud]
```

Full reference: [Installation and commands](instalacion-cli.md) and [Migrations](migraciones.md).

## Model fields (`foundry:"..."`)

Minimal model:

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

| Type | Field names |
| --- | --- |
| Text | `CharField` (requires `max_length`), `TextField`, `SlugField`, `EmailField`, `URLField`, `GenericIPAddressField`, `IPAddressField`, `UUIDField`, `FilePathField` |
| Numbers | `IntegerField`, `BigIntegerField`, `SmallIntegerField`, `PositiveIntegerField`, `PositiveBigIntegerField`, `PositiveSmallIntegerField`, `DecimalField` (`max_digits`/`decimal_places`), `FloatField` |
| Booleans and dates | `BooleanField`, `DateField`, `DateTimeField`, `TimeField`, `DurationField` |
| Data | `JSONField`, `BinaryField`, `VectorField`, `FileField`, `ImageField` |
| Relations | `foundry.FK[T]` with `ForeignKey`/`OneToOne` and `on_delete`; `foundry.M2M[T]` with `ManyToMany` and `related_name`/`through` |
| PostgreSQL/GIS | `ArrayField` (`base_type`), `HStoreField`, `RangeField` (`range_type`), `GeometryField`/`PointField` (`srid`) |

Tag options: `max_length`, `max_digits`, `decimal_places`, `null`, `blank`, `unique`, `primary_key`, `default`, `db_default`, `choices`, `verbose_name`, `help_text`, `editable`, `db_index`, `index`, `column`/`db_column`, `unique_for_date`, `unique_for_month`, `unique_for_year`, `auto_now_add`, `auto_now`, `upload_to`, `max_size`, `extensions`, `min_width`, `min_height`, `max_width`, `max_height`, `on_delete`, `related_name`, `through`, `base_type`, `range_type`, `srid`.

`Meta()` accepts `TableName`, `Ordering`, `VerboseName`, `AppLabel`, `UniqueTogether`, `Indexes`, `PrimaryKey`, `NaturalKey`, `Validators`, `Constraints`, `GetLatestBy`, `Permissions`, `DefaultPermissions`, `OrderWithRespectTo` and `Managed`.

## Lookups and QuerySet

Lookups: `exact` (empty), `iexact`, `contains`, `icontains`, `startswith`, `istartswith`, `endswith`, `iendswith`, `in`, `gt`, `gte`, `lt`, `lte`, `range`, `isnull`, `regex`, `iregex`, `year`, `month`, `day`, `hour`, `minute`, `second`, `week`, `week_day`, `quarter`, `iso_year`, `iso_week`, `day_of_year`, `date`, `time`. Traversal uses `__` (`Author__Name__icontains`), JSON (`Data__key`), M2M and reverse relations. On PostgreSQL: `trigram_similar`, `trigram`, `trigram_word_similar`, `trigram_strict_word_similar`, array/hstore/range lookups and spatial functions.

```go title="queries"
qs := foundry.Objects[Post]().
    Filter("Published", true).
    Filter("Title__icontains", "django").
    Exclude("Body__isnull", true).
    OrderBy("-Created").
    Limit(20)

posts, err := qs.All(ctx)
n, err := foundry.Objects[Post]().Filter("Published", true).Count(ctx)
```

`QuerySet[T]` methods: `Filter`, `Exclude`, `FilterQ` (with `Q(...).And(...).Or(...).Not()`), `None`, `Clone`, `OrderBy`, `OrderByExpr`, `Limit`, `Offset`, `Distinct`, `Only`, `Defer`, `Using`, `SelectRelated`, `PrefetchRelated`, `SelectForUpdate`, `SelectForUpdateNowait`, `SelectForUpdateSkipLocked`, `SelectForUpdateOf`, `All`, `First`, `Last`, `Get`, `Count`, `Exists`, `Values`, `ValuesList`, `Dates`, `Datetimes`, `Update`, `Delete`, `Create`, `BulkCreate`, `BulkUpdate`, `Iterator(ctx, chunkSize)`, `ForEach(ctx, fn, chunkSize)`, `Paginate(ctx, page, perPage)`, `PageByCursor(ctx, limit, cursor)`, `Explain(ctx, analyze)`, `Union`/`Intersection`/`Difference`, `Routed`. Helpers: `GetOrCreate[T]`, `UpdateOrCreate[T]`, `BulkCreate[T]`, `BulkUpdate[T]`, `Raw[T]`, `RawExec`, `Atomic`, `InAtomic`, `AtomicRetry`, `AtomicRetryPolicy`, `IsRetryable`, `PrefetchReverse[Child](ctx, parents, relatedName)`, `Batch(ctx, items...)`, `NewBatchQuery[T](qs)`, `Pluck[V](ctx, qs, column)`, `NewLoader[T]()` (`Load`, `LoadMany`, `Prime`, `Invalidate`), `RoutedContext(ctx)`, `WithPrimaryRead(ctx)`, `AtomicOn(ctx, alias, fn)`, `AtomicWrite(ctx, model, fn)`. Aggregates: `Aggregate`, `Annotate`, `AnnotateExpressions`; expressions: `F`, `Sum`, `Avg`, `Min`, `Max`, `Count`, `Case`/`When`, `Cast`, `Coalesce`, `Func`, `Extract`, `DateAdd`, `DateSub`, `Trunc*`, windows (`WindowFunc`, `RowNumber`, `Rank`, `Lag`, `Lead`, ...).

## Forms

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

Field options: `Label`, `Help`, `Required`, `Disabled`, `MaxLength`, `MinLength`, `Initial`, `WithMedia`, `Validators`, `Attrs`, `Options`, `ChoiceLabel`. `Form` methods: `Bind(url.Values)`, `BindFiles`, `BindRequest(*http.Request)`, `BindStreamingRequest(*http.Request)`, `Close()`, `Enctype()`, `IsValid()`, `CleanedData()`, `Errors()`, `AddError()`, `AddFieldError()`, `SetInitial()`, `SetPrefix()`, `SetFieldWidget()`, `Value()`, `AsDiv()`, `AsP()`, `AsUl()`, `AsTable()`, `FieldDiv()`, `FieldP()`, `FieldUl()`, `FieldTable()`, `BoundFields()`, `NonFieldErrors()`, `Media()`; `forms.DefaultCSS` styles rendered forms. `NewModelForm[T]()` creates a `ModelForm[T]` with `Save(ctx, *T)`, `SaveM2M`, `SetInitialModel(ctx, object)` and `Schema()`. `NewFormSet`/`NewModelFormSet`/`NewInlineFormSet` use `TOTAL_FORMS`, `INITIAL_FORMS`, `MIN_NUM_FORMS`, `MAX_NUM_FORMS` and `DELETE`.

## Templates

Built-in tags: `{% if %}`/`{% elif %}`/`{% else %}`/`{% endif %}`, `{% for x in list %}...{% empty %}...{% endfor %}`, `{% extends %}`, `{% block %}`, `{% include %}`, `{% with %}`, `{% spaceless %}`, `{% autoescape on/off %}`, `{% url %}`, `{% csrf_token %}`, `{% static %}`, `{% load %}`, `{% trans %}`/`{% translate %}`, `{% now %}`, `{% firstof %}`, `{% cycle %}`, `{% widthratio %}`, `{% ifchanged %}`, `{% filter %}`, `{% lorem %}`, `{% regroup %}`, `{% templatetag %}`, `{% comment %}`/`{% raw %}`/`{% verbatim %}`. With `Engine.FragmentCache`, `{% cache key timeout [tags...] %}...{% endcache %}` caches the block and `Engine.InvalidateFragmentTag(ctx, tag)` invalidates by tag.

Built-in filters: `escape`/`force_escape`, `safe`, `default`, `default_if_none`, `length`, `join`, `slice`, `add`, `truncatechars`, `truncatewords`, `truncatechars_html`, `truncatewords_html`, `linebreaks`, `linebreaksbr`, `striptags`, `urlize`, `urlizetrunc`, `date`, `time`, `timesince`, `timeuntil`, `localtime`, `filesizeformat`, `slugify`, `lower`, `upper`, `capfirst`, `title`, `yesno`, `pluralize`, `json_script`, `dictsort`/`dictsortreversed`, `floatformat`, `wordcount`, `wordwrap`, `escapejs`, `addslashes`, `center`, `ljust`, `rjust`, `cut`, `make_list`, `slice`, `phone2numeric`, `stringformat`, `divisibleby`, `get_digit`, `linenumbers`, `pprint`, `safeseq`, `trans`. `humanize` adds `intcomma`, `intword`, `ordinal`, `apnumber`, `naturaltime` and `naturalday` after `humanize.Register(engine)`.

Register your own filters and tags with `engine.RegisterFilter(name, func(value any, args []any) (any, error))`, `engine.RegisterTag(name, func(args []any, data templates.D) (any, error))` and `engine.RegisterLibrary(name, templates.Library{Tags: ..., Filters: ...})` for `{% load %}`.

## Admin (`admin.Options`)

`VerboseName`, `ListDisplay`, `ListDisplayLinks`, `EmptyValueDisplay`, `SortableBy`, `DisplayOrderFields`, `DisplayLabels`, `DisplayFuncs`, `ActionsOnTop`/`ActionsOnBottom`, `ListFilter`, `CustomFilters`, `GetCustomFilters`, `SearchFields` (defaults to `icontains`; prefix `=` exact, `^` `istartswith`), `Ordering`, `ListPerPage`, `ListMaxShowAll`, `ShowFullResultCount`, `Actions`, `Inlines`, `Fieldsets`, `Fields`, `Exclude`, `ReadOnlyFields`, `SensitiveFields`, `ListEditable`, `ListSelectRelated`, `DateHierarchy`, `SplitDateTimeFields`, `RadioFields`, `FilterHorizontal`, `FilterVertical`, `PrepopulatedFields`, `SaveOnTop`, `SaveAs`, `ShowSave`/`ShowSaveAndContinue`/`ShowSaveAndAddAnother`/`ShowDelete`/`ShowClose`, `RawIdFields`, `AutocompleteFields`, `Form`, `FieldOverrides`, `ViewOnSite`, `ResponseAdd`/`ResponseChange`/`ResponseDelete`, `ChangeMessage`, `MessageUser`, `LogAddition`/`LogChange`/`LogDeletion`.

Dynamic hooks in `Options`: `GetListDisplay`, `GetListFilter`, `GetSearchFields`, `GetOrdering`, `GetReadonlyFields`, `GetActions`, `GetAction`, `GetFields`, `GetFieldsets`, `GetForm`, `GetInlineInstances`/`GetFormsets`, `FormfieldForDbField`/`FormfieldForForeignKey`/`FormfieldForManyToMany`/`FormfieldForChoiceField`, `HasViewPermission`/`HasAddPermission`/`HasChangePermission`/`HasDeletePermission`. `RegisterWith[T](site, opts, admin.TypedHooks[T]{GetQueryset: ..., GetSearchResults: ..., ApplyFilter: ...})` adds typed queryset hooks. Inlines: `InlineFor[T]`, `EditableInlineFor[T]`, `TabularInlineFor[T]`, `StackedInlineFor[T]`, `CustomInline`. Sites: `admin.DefaultSite`, `admin.NewSite(title)`, `admin.SetSite` and `RegisterOn`.

## JSON API

| Method | Path | Action |
| --- | --- | --- |
| `GET` | `/api/posts/` | Paginated list `{count,next,previous,results}` |
| `POST` | `/api/posts/` | Create |
| `GET` | `/api/posts/{id}/` | Retrieve |
| `PUT`/`PATCH` | `/api/posts/{id}/` | Update (PATCH partial) |
| `DELETE` | `/api/posts/{id}/` | Delete |

Query params: `page`, `page_size`, `search`, `ordering`, exact filters from `FilterFields`. Header `Authorization: Bearer <token>`; `api.JWTAuth` (`Issue`, `Authenticate`, `Verify`: HS256 with `sub`/`iat`/`exp`/`iss`), `api.StaticTokenAuth` and `api.RequireAuth`. `ViewSet[T]` accepts `Serializer`, `Queryset`, `LookupField`/`LookupParam`, `PerPage`/`MaxPerPage`, `FilterFields`, `SearchFields`, `OrderingFields`, `Authenticator`, `Permission`. `Router.OpenAPI` generates the document and `OpenAPIHandler` serves it; `SwaggerUIHandler` serves embedded Swagger UI, disabled by default with `SwaggerUIOptions{Enabled, Title, SpecURL}`.

## Essential settings

`SecretKey`, `Debug`, `AllowedHosts`, `InstalledApps`, `Databases` (`default` is required; `Engine`, `Name`, `User`, `Password`, `Host`, `Port`, `Path`, `Options`, `MaxOpenConns`, `MaxIdleConns`, `ConnMaxLifetime`, `TestName`), `Middleware`, `Templates` (`[]TemplateDir{{Dir, AppDirs}}`), `TimeZone`, `UseTZ`, `LanguageCode`, `LocalePaths`, `StaticURL`, `StaticRoot`, `StaticFilesDirs`, `DefaultAutoField`, `Email*`, `AuthenticationBackends`, `SessionCookieSecure`, `CSRFCookieSecure`, `LoginRateLimit`/`LoginRateWindow`, `PasswordResetRateLimit`/`PasswordResetRateWindow`, `SecurityHSTS*`, `SecuritySSLRedirect*`, `SecurityXFrameOptions`, `SecurityReferrerPolicy`, `SecurityContentSecurityPolicy`, `Cache*`, `Drain`, `RootHandler`.

See [Settings](configuracion.md) for all tables and defaults.

## Example conventions

Each block with `title="file"` indicates the target path. Imports are always from the standard library or `github.com/rroblf01/foundry/v3/...`; Foundry uses no external dependencies. If you copy an example, run `gofmt` and `go build ./...` to catch missing imports or types.
