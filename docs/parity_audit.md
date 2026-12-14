# Foundry / Django core parity audit

Audit date: 2026-12-10. Method: package and public-API review, management
command inventory, migration-operation inventory and the test suite
(`go test ./...`, PostgreSQL integration with `TEST_DATABASE_URL`).

Status: **complete for the documented core scope**. The matrix below records
implemented behavior; optional modules and provider-specific features are
listed explicitly as scope notes rather than unfinished core work.

## Release criteria

1. `gofmt -l .` is empty, `go vet ./...` passes and `go test -race ./...`
   passes.
2. The PostgreSQL matrix in `docs/testing.md` passes with
   `TEST_DATABASE_URL` set.
3. `go.mod` declares no dependencies and `TestNoExternalDependencies` passes.
4. `docs/parity_audit.md`, `README.md` and `CHANGELOG.md` match the code.
5. Documented exclusions (SQLite FTS, ASGI, provider-specific SQL) remain
   explicit and tested where applicable.

## Models and fields

Implemented: automatic and custom/composite primary keys, `AutoField`,
`BigAutoField`, `CharField`, `TextField`, `SlugField`, `EmailField`,
`URLField`, integer variants, `DecimalField`, `FloatField`, `BooleanField`,
date/time fields, `DurationField`, `GenericIPAddressField`, `IPAddressField`,
`UUIDField`, `JSONField`, `BinaryField`, `FileField`, `ImageField`,
`ForeignKey`, `OneToOne`, `ManyToMany`, `Meta.TableName`,
`Ordering`, `UniqueTogether`, `Indexes`, `PrimaryKey`, `NaturalKey`, defaults,
`db_default`, `auto_now`, `auto_now_add`, choices/`GetChoices`,
`verbose_name`/`help_text`, `editable`, `db_index`, `unique_for_date/month/year`,
`FilePathField`, model field validators (`Meta.Validators`), `Meta.Managed`,
`Meta.DbTablespace`, embedded abstract field structs, `Meta.ProxyOf` proxy
models, custom `Manager[T]` helpers, model lifecycle hooks
(`BeforeSave`/`AfterSave`/`BeforeDelete`/`AfterDelete`) and model `Validate`
hooks, plus relations/cascades.

Missing/divergent: none recorded in this area beyond Django-specific manager
serialization semantics. `permissions`/`default_permissions` are declared in schema but
automatic permission creation still belongs to the auth phase.

## ORM

Implemented: `Create`, `Save`, `Delete`, `RefreshFromDB`, `All`, `First`,
`Last`, `Get`, `Filter`, `Exclude`, `FilterQ`, `OrderBy`, `Limit`, `Offset`,
`Distinct`, `Only`, `Values`, `ValuesList`, `Count`, `Exists`, `Update`,
`Delete`, `GroupBy`, `GroupByRollup`, `GroupByCube`, `GroupByGroupingSets`,
`Annotate`, `Aggregate`, aggregate/window `FILTER (WHERE ...)`, `MODE`, `SelectRelated`,
`PrefetchRelated`, `Using`, `GetOrCreate`, `UpdateOrCreate`, `InBulk`,
`BulkUpdate`, `Latest`, `Earliest`, `SelectForUpdate` (with NOWAIT/SKIP
LOCKED), `Defer`, `Dates`, `Datetimes`, `Subquery`/`OuterRef`, `Case`/`When`,
`Cast`, `Coalesce`, general `Func`, `NULLS FIRST`/`NULLS LAST` ordering, scalar functions (`SUBSTR`, `TRIM`,
`LTRIM`/`RTRIM`, `REPLACE`, `CONCAT`, `ROUND`, `CEIL`/`FLOOR`, `POWER`, `MOD`,
`NULLIF`, `GREATEST`/`LEAST`, `INITCAP`, `REVERSE`, `LPAD`/`RPAD`, `LEFT`/
`RIGHT`, `REPEAT`, `STRPOS`, `ASCII`, `CHR`, `CONCAT_WS`, `SPLIT_PART`,
`TRANSLATE`, `MD5`, `DATE_PART`, `DATE_TRUNC`, `SIGN`, `SQRT`, `CBRT`, `EXP`,
`LN`, `LOG`, `LOG10`, `SIN`, `COS`, `TAN`, `ASIN`, `ACOS`, `ATAN`, `ATAN2`,
`RADIANS`, `DEGREES`, `PI`, numeric `TRUNC`), window
functions (`ROW_NUMBER`, `RANK`, `DENSE_RANK`, `NTILE`, `LAG`/`LEAD`,
`FIRST_VALUE`, `LAST_VALUE`, `NTH_VALUE`, `CUME_DIST`, `PERCENT_RANK`,
`LAG`/`LEAD` defaults, statistical aggregates (`STDDEV`, `STDDEV_POP`,
`STDDEV_SAMP`, `VARIANCE`, `VAR_POP`, `VAR_SAMP`, `BOOL_AND`, `BOOL_OR`,
`EVERY`, `BIT_AND`, `BIT_OR`, `PERCENTILE_CONT`, `PERCENTILE_DISC`),
`ROWS`/`RANGE`/`GROUPS` window frames with
numeric `RANGE` offsets and `EXCLUDE CURRENT ROW`/`GROUP`/`TIES`/`NO OTHERS`,
aggregates over partitions),
date arithmetic (`DateAdd`/`DateSub` for year/month/week/day/hour/minute/
second), `Trunc` for decade/century/millennium/year/quarter/month/week/day/
hour/minute/second and `Extract` including timezone/epoch/millisecond/
microsecond/decade/century/millennium,
`AnnotateExpressions`, `Iterator`, regex/iregex, date-part lookups and nested
JSON path lookups,
`InBulkKeys` for composite keys, FK and M2M reverse relation helpers, nested
`select_related`, M2M through models, transactions/`Atomic`, raw SQL and
QLookups for exact/in/isnull/comparisons/contains/starts/ends and selected
related traversal.

Intentional divergences: reverse managers are helpers rather than generated
methods; provider-specific SQL functions outside the portable set are not
exposed. `InBulk` keeps its int64 signature for compatibility, `InBulkBy`
accepts any comparable single-column key and `InBulkKeys` covers composite
keys.

## Migrations

Implemented: `CreateModel`, `DeleteModel`, `AddField`, `RemoveField`,
`AlterField`, `RenameModel`, `RenameField`, `CreateIndex`, `DeleteIndex`,
`AlterUniqueTogether`, `AlterPrimaryKey`, `RunSQL` with `ReverseSQL`,
`RunPython` with `Backward`/`Hints`/`Elidable` and `Noop`,
`AddConstraint`/`RemoveConstraint` with `CheckConstraint`/`UniqueConstraint`,
`AddIndex`/`RemoveIndex`/`RenameIndex`, `AlterModelOptions`,
`AlterModelTable`, `AlterOrderWithRespectTo`, `SeparateDatabaseAndState`,
autodetection, code generation, recorder, `makemigrations` (`--check`,
`--empty`, `--merge`, `--run-python`, `--squash`, `--no-optimize`), `migrate`
(`--plan`, `--unapply`, `--rollback N`), `showmigrations` (`--plan`), `sqlmigrate`,
PostgreSQL/SQLite execution.

Missing/divergent: none recorded for the current migration scope.

## Admin

Implemented: dashboard, changelist, search/filter/order/pagination, add/change/
delete forms, `fields`/`exclude`/`readonly_fields`, fieldsets with per-field
classes/descriptions and read-only values, changelist `list_editable` with
row-level validation/logging, `list_select_related` labels loaded in one
query per relation, `date_hierarchy` year/month/day navigation with
localized month names and validation, raw-id relationship inputs, FK/M2M
autocomplete widgets with a search endpoint, custom admin forms, inline
permissions and custom inlines, permissions, actions, read-only/editable
inlines, object history with field-value diffs, bulk-action history,
permission-aware recent actions, `LogEntry`, multipart/file upload forms,
custom `AdminSite` title/header/index title/ordering, injected CSS/JS,
register/unregister helpers, field overrides/palettes, admin labels and i18n
translation, permission-checked actions and confirmation pages for destructive
bulk actions, plus a default `delete_selected` action.

Implemented additionally: independent `AdminSite` instances with their own
registries, namespaces and base paths; `list_display_links`,
`empty_value_display`, `sortable_by`, `list_max_show_all`,
`show_full_result_count`,
`actions_on_top`/`actions_on_bottom`, typed boolean/choice filters, radio
widgets, prepopulated fields, `save_as`/`save_on_top`, collapsible fieldsets,
display labels/callables, horizontal/vertical many-to-many widgets and inline
`Extra`/`MinNum`/`MaxNum`/`CanDelete`/`ShowChangeLink` options and search
operators (`=`, `^`, `@`), permission hooks with object-level checks,
`ActionFunc` with batching, a filterable global history view, secure
session/CSRF cookies (deploy checks W012/W016), login rate limiting, typed
queryset/search hooks, tabular/stacked inline helpers and label/display
helpers. The `admin.E*` family is catalogued in `docs/admin_checks.md` and
kept in sync by `TestAdminCheckCatalog`.

Missing/divergent: the admin check family is complete against the Django 5.2
matrix in `docs/admin_parity.md` (36 checks mapped, 35 compile-time type
guarantees, 5 documented divergences, 7 framework-specific n/a). The
documented divergences are: explicit-through many-to-many fields remain
editable (Django E013/E020), random `?` ordering is not supported
(Django E032/E033), and `ReadOnlyFields` accepts field names while callables
use `DisplayFuncs` (Django E035). The Admin 2.0 roadmap in `docs/roadmap.md`
tracks optional surface polish, theming and accessibility work, not missing
checks.

## Auth

Implemented: `User`/`Group`/`Permission`, PBKDF2 hashers, login/logout,
session authentication, permissions, `createsuperuser`, password reset,
password change and validators, `LoginRequired`/`PermissionRequired`, email
notification hook, session auth hashes, invalidation of stored sessions on
password reset, a pluggable request-aware authentication backend chain with
configurable order and session backend restoration, email-based
authentication, content types, and idempotent add/change/delete/view
permission creation on `auth.Install`/`SyncPermissions`, `UserManager`
helpers (`CreateUser`, `CreateUserValidated`, `CreateSuperuser`,
`GetByUsername`, `GetByEmail`) and `UserLoggedIn`/`UserLoggedOut`/
`UserLoginFailed` signals, HTTP group/permission management with user group and
direct-permission assignment, password-reset rate limiting, UTC `last_login`
updates on successful login only, idempotent signal-triggered permission
synchronization on model post-save, built-in model/email/remote-user
backends including allow-inactive variants and unusable passwords,
customizable, i18n-aware password-reset pages and emails, and a
`UserModelAdapter` registry for project-defined user tables and models.

Missing/divergent: none recorded for the current auth scope.

## Forms

Implemented: declarative fields, validation, rendering, `ModelForm`,
formsets/model formsets, management form, add/delete, multipart uploads,
`FileField`/`ImageField`, file storage, admin multipart binding and enctype,
plus `ModelChoiceField` and `ModelMultipleChoiceField` with queryset binding,
validation, rendering and custom labels; HTML attributes, `has_changed`,
duration/IP fields, widget media bundles, custom validators, disabled fields
that ignore submitted values, use initial values, bypass required validation
and render disabled, localized field/formset validation through i18n catalogs
(with a replaceable `Translate` hook), ModelForm FK/OneToOne integration, M2M
`save_m2m` and initial M2M loading for edit forms.

Missing/divergent: none recorded for the current forms scope.

## Email

Implemented: RFC 5322 encoding, text/HTML multipart, quoted-printable,
attachments (`multipart/mixed` with base64 parts), console/SMTP/locmem
backends, STARTTLS/implicit TLS/PLAIN auth, batch SMTP delivery over one
connection, `fail_silently` through explicit options and settings, `Reply-To`
and generated/custom `Message-ID` headers, strict custom-header name/value
validation with RFC 2047 encoding, queue-backed asynchronous delivery with
flush/close and error collection, templated sending with locale-aware
`{% trans %}`/`translate` tags and `trans` filters, password-reset
integration and settings.

Missing/divergent: none recorded for the current email scope.

## Cache

Implemented: locmem, file-based, database, memcached and redis backends,
versioned/prefixed keys, expiration, `Get`, `Set`, `Add`, `Delete`, bulk
operations, `Touch`, `Has`, `Incr`, `Decr`, `GetOrSet`, `MaxEntries` (locmem),
settings, response cache middleware/`PageCache` and a cache-backed session
store.

Implemented additionally: `KeyWarning`, `NamespaceCache`, `TaggedCache`
(tag invalidation), native atomic memcached/redis counters and bulk
cache-session invalidation through a generation counter (auth hashes also
invalidate stored sessions).

## Management commands

Implemented: `changepassword`, `check` (including `--deploy`), `clearsessions`,
`collectstatic`, `compilemessages`, `createsuperuser`, `dbshell`, `dumpdata`,
`help`, `inspectdb`, `loaddata`, `makemessages`, `makemigrations`, `migrate`,
`remove_stale_contenttypes`, `runserver`, `shell`, `showmigrations`,
`sqlmigrate`, `sqlsequencereset`, `test`, `testserver`, `version`.

Intentional divergence: Foundry exposes the documented option subset rather
than mirroring every Django command flag.

## Backends and HTTP

Implemented: PostgreSQL wire protocol/SCRAM/pooling/transactions; native SQLite
pager/B-tree/overflow/journal/freelist/IR SELECT/writes/indexes; HTTP router,
views, static server, sessions, CSRF, test client, and a production `serve`
command with TLS 1.2+, graceful shutdown, configurable timeouts and static-file
mounting.

Scope notes: SQLite FTS virtual tables are intentionally excluded from the core
B-tree engine. SQLite window SQL is validated against the sqlite3 oracle and
external-schema constraints are preserved. PostgreSQL prepared statements,
core arrays/UUID/network/JSON/date-time types, hstore/citext/ltree and
pgvector `Vector` and PostGIS `Geometry` values (EWKB/SRID with Point,
MultiPoint, MultiLineString, MultiPolygon and GeometryCollection parsing with
Z/M coordinates, type codes, dimensions, bounding boxes, area/length,
distance, simple convex/non-convex polygon union, rectilinear multi-intersection union,
hole-aware intersection, SRID transforms and containment) are supported; the full `pg_type` catalog is loaded per connection and
`Config.TypeDecoders` accepts custom decoders by type name. Other extension
types fall back to their PostgreSQL text representation and remain readable. ASGI is a Python-specific server
contract; Foundry targets Go's `net/http`.

## Security, i18n and testing

Implemented: password hashing, CSRF, session cookies, permission checks,
safe redirects, system checks, test client, security middleware (HSTS,
SSL redirect, nosniff, frame options, referrer policy and CSP),
gettext-style i18n catalogs with automatic `.mo`/`.po` loading from
`LocalePaths`, template `{% trans %}`/`{% translate %}` tags and `trans`
filters, `makemessages` extraction (templates and Go AST) and
`compilemessages`, locale negotiation middleware, CLDR plural-category
metadata with per-locale rules and gettext ordering, localized date/time/number
formatting for 664 locales, timezone utilities, Django-style test
environments (`testcase`) with isolated SQLite/PostgreSQL schemas, automatic
model schema, fixture loading and transaction rollback, and Django-style
request/response/exception middleware hooks plus `process_view` short-circuit
hooks, template-response hooks around `views.Render`, and streaming-aware
middleware for SSE/`text/event-stream`, protocol upgrades and
`web.WithStreaming`, preserving `http.Flusher`, `http.Hijacker`, `http.Pusher`
and `io.ReaderFrom` with session/cache bypass; request IDs, structured access
logging, metrics hooks with Prometheus text exposition, tracing hooks, panic
recovery and a JSON health endpoint.

Missing/divergent: none recorded for the current i18n scope. The built-in data
covers 664 locale identifiers and `formats.RegisterLocale` accepts additional
CLDR data at runtime. CLDR 49 lists 657 locales. All 657 are covered: 540 are
generated by `tools/genlocales` from `cldr-dates-full`, and 117 are supplied by
the curated Django-parity entries. `formats/testdata/cldr_locales.txt` records
the CLDR list and `TestEveryCLDRLocaleHasData` fails if any locale is missing or
has incomplete months, weekdays, date/time patterns, number grouping or
currency data. The currency table in `formats/zz_locales_currency_cldr.go` is
generated for all 664 identifiers, and `i18n.PluralCategory` evaluates the
generated CLDR cardinal rules for integer counts. `tools/genpluralrules.py`
emits `i18n/zz_plural_rules_cldr.go` from CLDR `plurals.json`;
`TestPluralCategoryMatchesCLDRSamples` checks all 5,715 `@integer` samples
across 225 locales, including `fil`, `pt-PT`, the Indic zero/one languages and
the integer-reachable `many` category for `fr`/`pt`/`es`/`it`/`ca`.

## Recently closed gaps

- SQLite window-function SQL (ROW_NUMBER, RANK, DENSE_RANK, aggregates,
  partitions, ordering and frames) is validated against the sqlite3 oracle,
  including NULLS ordering.
- PostgreSQL adds text and binary `COPY ... FROM STDIN`/`TO STDOUT`,
  `LISTEN`/`NOTIFY`, query cancellation, with transaction support, a per-connection prepared-statement cache, core type
  coverage for arrays, networks, UUID, date/time, JSON and bytea, and
  catalog-resolved support for hstore, citext and ltree.
- SQLite reads and rewrites `WITHOUT ROWID` primary tables, including
  crash-safe root updates and secondary-index maintenance.
- External-schema rewrites preserve column/table CHECK and UNIQUE constraints,
  defaults, foreign keys, references, COLLATE clauses, generated columns and
  WITHOUT ROWID clauses.
- ORM supports `FILTER (WHERE ...)` on window aggregates and the ordered-set
  `MODE` aggregate, with SQLite/PostgreSQL tests.
- Phase 5 portable scope is complete: advanced SQL/window/date expressions,
  CLDR metadata with runtime locale registration, streaming middleware and the
  production TLS/static server are implemented and tested.
- ORM aggregates support `FILTER (WHERE ...)` through `Agg.Where`, with
  SQLite/PostgreSQL tests.
- ORM adds `GROUPING SETS`, `ROLLUP` and `CUBE` grouping through
  `GroupByGroupingSets`, `GroupByRollup` and `GroupByCube`, with SQLite and
  PostgreSQL tests.
- ORM adds ordered-set percentile aggregates (`PERCENTILE_CONT` and
  `PERCENTILE_DISC`) with SQLite and PostgreSQL tests.
- ORM adds numeric `RANGE` frame offsets such as `RANGE BETWEEN 10 PRECEDING
  AND CURRENT ROW`, with SQLite/PostgreSQL tests.
- ORM adds interval date arithmetic (`DateAdd`/`DateSub`) and `GROUPS`/`EXCLUDE`
  window frames with SQLite/PostgreSQL tests.
- ORM adds boolean/bit aggregates and decade, century, millennium and timezone
  date parts/truncation with SQLite and PostgreSQL coverage.
- ORM adds `LEFT`/`RIGHT`, `REPEAT`, `STRPOS`, `ASCII`, `CHR`, `CONCAT_WS`,
  `SPLIT_PART`, `TRANSLATE`, `MD5`, `DATE_PART`, `DATE_TRUNC` and `ROWS`/
  `RANGE` window frames with SQLite/PostgreSQL tests.
- ORM adds statistical aggregates, `LAG`/`LEAD` default values, an `Extract`
  expression and epoch/millisecond/microsecond date parts with SQLite and
  PostgreSQL coverage.
- ORM adds common scalar string/numeric functions, NTILE/FIRST_VALUE/
  LAST_VALUE/NTH_VALUE/CUME_DIST/PERCENT_RANK windows, and quarter/week date
  truncation with SQLite and PostgreSQL coverage.
- `serve` provides a production HTTP/HTTPS server with certificate/key flags,
  TLS 1.2 minimum, read/header/idle timeouts, graceful shutdown and static-file
  serving independent of debug mode.
- PostGIS union handles self-tangent rings, multiple shared vertices and
  partially covered holes, with a `ST_Union` oracle test in CI.
- i18n exposes CLDR plural categories and per-locale gettext ordering for
  Arabic, Slavic, Baltic, Celtic, Semitic and Asian families. Formats covers
  664 locale identifiers: the hand-curated Django-parity entries plus every
  CLDR 49 locale with Gregorian date data, generated by `tools/genlocales`.
- Auth can use a project-defined user model through `RegisterUserModel`:
  authentication, managers, password reset, session loading, commands and
  permission assignment route through the adapter while permissions and
  groups keep using the returned user id.
- Middleware detects SSE, upgrade and explicitly streaming requests, bypasses
  response buffering, preserves `Flusher`/`Hijacker`/`Pusher`/`ReaderFrom`,
  saves session cookies before the first streamed write and skips caching.
- Password reset pages and emails use overridable templates and i18n
  catalogs, including localized titles, labels, validation messages, email
  subjects and bodies.
- Auth adds `AllowAllUsersModelBackend`, `RemoteUserBackend` and
  `AllowAllUsersRemoteUserBackend`, with header-based remote users, optional
  unknown-user creation and unusable-password support.
- Middleware supports `process_view` hooks with route/handler metadata and
  short-circuit responses, plus reverse-order `process_template_response`
  hooks that can change template name, context, status and headers.
- Email templates localize subjects/bodies with `{% trans %}` tags and
  `trans` filters using the request/i18n locale.
- Form and formset validation messages are localized through i18n catalogs,
  including formatted length/limit messages.
- Model post-save signals carry context, alias and connection metadata; auth
  connects them to idempotent content-type/permission synchronization.
- Form fields support `disabled` semantics: submitted values are ignored,
  initial values are cleaned and rendered, required validation is bypassed
  and widgets include the disabled attribute.
- `FileField`/`ImageField` enforce per-field `upload_to`, extension lists,
  maximum size and image dimension bounds in model forms; files expose image
  dimensions.
- Email supports queue-backed asynchronous delivery through `AsyncBackend`,
  with configurable workers/queue size, `Flush`, draining `Close` and error
  collection.
- Email messages support attachments, `fail_silently`, `Reply-To`,
  generated/custom `Message-ID` headers and strict custom-header validation;
  SMTP batches reuse one connection through `SendMessages`/`SendMany`.
- SQLite external `UNIQUE` repair: explicit unique indexes are created for
  tables created by other tools, with autoindex cleanup for rowid tables.
- Safe `INTEGER` primary-key changes: old rowid values are materialized and
  new integer keys rekey rows instead of silently aliasing rowids.
- `RunPython` migrations execute inside the migration transaction through
  `orm.WithTx`.
- `AddConstraint`/`RemoveConstraint` support PostgreSQL and SQLite
  `UniqueConstraint`, and PostgreSQL/SQLite `CheckConstraint` (SQLite stores
  and preserves the CHECK clause across rewrites).
- `AddIndex`/`RemoveIndex`/`RenameIndex`, `AlterModelTable`,
  `AlterModelOptions`, `AlterOrderWithRespectTo` and
  `SeparateDatabaseAndState` are implemented with state replay and
  PostgreSQL/SQLite execution.
- Migration dependencies are topologically ordered with missing-dependency and
  cycle detection, and migrations support per-migration atomic controls.
- SQLite `AlterField` updates type, nullability and defaults while preserving
  existing CHECK/COLLATE/generated constraints; PostgreSQL reflects the same
  column metadata.
- Migration conflict detection rejects multiple unreconciled leaf migrations
  and accepts explicit merge migrations; unapply reverses
  `AlterOrderWithRespectTo`.
- `makemigrations --run-python` generates editable RunPython stubs and
  partially applied squashed migrations are rejected instead of rerun.
- SQLite FTS is formally closed as out of scope: it is a virtual-table module,
  not part of the core B-tree engine.
- PostgreSQL unknown/custom types (for example enums and optional extensions)
  fall back to their text representation; hstore, citext and ltree have
  structured support, and `Config.TypeDecoders` registers application decoders.
- Migrations add `--check`, `--plan`, `--unapply`, `--no-optimize`, RunPython
  `Backward`/`Elidable`/`Hints`, `Noop`, `RunSQL.ReverseSQL` and state-aware
  inverse operations.
- Cache adds namespaced keys, tag invalidation, key warnings and native atomic
  network counters.
- The CLI adds deploy checks, `sqlsequencereset`, `remove_stale_contenttypes`
  and `testserver`.
- ORM adds `InBulkBy` for any comparable single-column primary key.
- SQLite enforces `unique` and `unique_together` through real indexes for
  migration-created tables, covered by raw-insert tests.
- SQLite accepts raw `CREATE TABLE ... WITHOUT ROWID`, supports
  `ON DELETE SET DEFAULT` and `ON UPDATE` foreign-key actions (including
  self-referential cascades), plus `VACUUM` and `ANALYZE`, replays/checkpoints valid WAL files on open and
  reads/writes UTF-16LE/UTF-16BE databases, and serializes writers with
  POSIX advisory file locks.
- Admin supports `ViewOnSite`, response hooks, custom change messages and
  success notifications with a `MessageUser` override, responsive CSS with
  automatic dark mode, and dynamic `GetFields`/`GetFieldsets`/`GetForm`/
  `GetInlineInstances`/`GetFormsets` hooks, `LogAddition`/`LogChange`/
  `LogDeletion` hooks and `FormfieldForDbField`/
`FormfieldForForeignKey`/`FormfieldForManyToMany`/`FormfieldForChoiceField`
hooks.
- Cache-backed sessions support bulk invalidation through a generation counter.
- `makemigrations --empty`, `--merge` and `--squash` are implemented;
  squashed migrations use `RegisterReplacing` and hide replaced migrations.
- `ModelChoiceField`/`ModelMultipleChoiceField` are implemented, including
  queryset binding, model-label rendering, required/invalid validation and
  multiple values.
- ModelForm now maps ForeignKey/OneToOne to ModelChoiceField, assigns the
  selected relation, includes ManyToMany fields, saves them through `SaveM2M`
  and loads initial M2M selections for edit forms; the admin uses the same
  initial loading.
- `InlineFormSet` supports parent FK assignment, nested inline formsets,
  recursive binding/rendering, initial loading/editing of existing rows and
  saving children before grandchildren.
