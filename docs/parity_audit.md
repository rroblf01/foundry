# Foundry / Django core parity audit

Audit date: 2026-12-10. Method: package and public-API review, management
command inventory, migration-operation inventory and the test suite
(`go test ./...`, PostgreSQL integration with `TEST_DATABASE_URL`).

Status: **complete for the documented core scope**. The matrix below records
implemented behavior; optional modules and provider-specific features are
listed explicitly as scope notes rather than unfinished core work.

Unreleased parity additions: generic relations (`contrib/contenttypes`
`GenericForeignKey`/`GenericRelation` and generic admin inlines), admin page
template overrides/custom `AdminSite.AddRoute` routes, gzip/conditional/common
HTTP middleware, XML/YAML fixtures and API formats with browsable API and
GraphQL, SQLite FTS5 BM25/snippet/highlight and configurable tokenizers,
composite-key foreign-key/one-to-one relations, MySQL spatial support,
advanced SpatiaLite/PostGIS helpers, SAML Single Logout/encryption/artifact
resolution/IdP metadata and LDAP SASL/paging/referrals/password modify/schema
introspection. Optional backend compatibility (Oracle, SQL Server, CockroachDB)
remains intentionally excluded by request.

## Release criteria

1. `gofmt -l .` is empty, `go vet ./...` passes and `go test -race ./...`
   passes.
2. The PostgreSQL matrix in `docs/testing.md` passes with
   `TEST_DATABASE_URL` set.
3. `go.mod` declares no dependencies and `TestNoExternalDependencies` passes.
4. `docs/parity_audit.md`, `README.md` and `CHANGELOG.md` match the code.
5. Documented exclusions (ASGI, provider-specific SQL, topology/R*Tree)
   remain explicit and tested where applicable.

## Models and fields

Implemented: automatic and custom/composite primary keys, `AutoField`,
`BigAutoField`, `CharField`, `TextField`, `SlugField`, `EmailField`,
`URLField`, integer variants, `DecimalField`, `FloatField`, `BooleanField`,
date/time fields (including first-class `TimeField` and split date/time admin
forms),
`DurationField`, `GenericIPAddressField`, `IPAddressField`,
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

Implemented additionally (unreleased): multi-table inheritance for models that
embed a concrete parent model. The child table stores a `<parent>_ptr_id`
primary-key foreign key (ON DELETE CASCADE) plus child-only fields; inherited
fields are loaded through an automatic INNER JOIN, filters/ordering/values work
on inherited and child fields, instance save/delete updates parent and child
rows, bulk queryset update/delete traverse matching rows, and migration
autodetection emits the parent CreateModel before the child link table.
`permissions`/`default_permissions` are declared in schema but automatic
permission creation still belongs to the auth phase. Inherited M2M fields are
not copied automatically; access them through the parent model. Django-specific
manager serialization semantics are intentionally not mirrored.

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
`InBulkKeys` for composite keys, FK and M2M reverse relation helpers, raw SQL
on both SQLite and PostgreSQL (including CTEs, subqueries and derived tables),
JOIN-based multi-level FK lookups (with subquery fallbacks for `Exclude`/`Q`),
nested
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

Missing/divergent: none recorded for the current migration scope. The squash
optimizer folds rename/alter chains and elidable RunPython operations, and
`showmigrations --graph` exposes dependency edges, leaves and missing edges
without a database.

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
use `DisplayFuncs` (Django E035). Admin sites also expose a theme palette,
logo/favicon, language and RTL direction, and `SensitiveFields` masks values
in changelists, read-only values, history messages and snapshots. The A2–A5
option surface is audited below;
the Admin 2.0 roadmap in `docs/roadmap.md` tracks optional surface polish,
theming and accessibility work, not missing checks.

### A2–A5 option audit (v1.1.x)

The roadmap option lists were audited against the exported API and the
tests. Every option is classified as **implemented**, an **alternative**
API with the same capability, **partial** (a documented subset), or
**out of scope** for Foundry's typed, server-rendered design.

| Area | Roadmap option | Status | Evidence |
|---|---|---|---|
| A2 | `ListDisplayLinks` | implemented | `Options.ListDisplayLinks`; check `E133`; changelist links in `views.go`. |
| A2 | `ListMaxShowAll` | implemented | `Options.ListMaxShowAll`; checks `E239`/`E254`/`E274`/`E318`; `?all=1` in `views.go`. |
| A2 | `ShowFullResultCount` | implemented | `Options.ShowFullResultCount` (`*bool`); exact count vs probe in `registry.go`. |
| A2 | `SortableBy` | implemented | `Options.SortableBy`; check `E134`; changelist sort links. |
| A2 | `EmptyValueDisplay` (global) | implemented | `Options.EmptyValueDisplay`; check `E253`; `displayValue` in `views.go`. |
| A2 | `EmptyValueDisplay` (per column) | alternative | Per-column formatting goes through `DisplayFuncs`; there is no separate per-column option. |
| A2 | `ListDisplay` callables and short descriptions | implemented | `DisplayFuncs` plus `DisplayLabels`; boolean/time/nil rendering in `displayValue`. |
| A2 | Callable ordering field | implemented | `Options.DisplayOrderFields` maps custom `ListDisplay`/`DisplayFuncs` columns to model fields; headers sort by the mapped field with typed validation and checks (`TestDisplayOrderFields`). |
| A2 | Typed list filters | implemented | `ListFilter` derives boolean, choices, relation, date-range and distinct all-values selects with a text fallback; `CustomFilters`/`GetCustomFilters` support dynamic choices, lookup suffixes and `TypedHooks.ApplyFilter`; `filters_custom_test.go`. |
| A2 | `SearchFields` operators | implemented | `searchCondition` supports `=`, `^`, `@` and `__` nested lookups; checks `E190`/`E202`/`E204`. |
| A2 | `SaveAs` | implemented | `Options.SaveAs`; `_saveasnew` handling in `views.go`; `saveButtons`. |
| A2 | `SaveOnTop` | implemented | `Options.SaveOnTop`; second button group in `views.go`. |
| A2 | `SaveAsNew` | implemented | The `SaveAs` button posts `_saveasnew` and creates a new object. |
| A2 | `ShowSave*`, `ShowDelete`, `ShowClose` | implemented | Pointer options default to true and toggle Save, `_continue`, `_addanother`, Delete and Close/Cancel controls; `_continue`/`_addanother` redirects are handled on add and change (`TestShowActionButtonsAndRedirects`, `TestButtonVisibilityOptions`). |
| A2 | `PrepopulatedFields` | implemented | `Options.PrepopulatedFields`; dependency-free `prepopulatedScript`; checks `E136`/`E137`/`E196`. |
| A2 | `FilterHorizontal` / `FilterVertical` | implemented | Options fields; `widgets.go`; checks `E155`/`E156`/`E162`/`E168`. |
| A2 | `RadioFields` | implemented | `Options.RadioFields`; `widgets.go`; checks `E135`/`E157`. |
| A2 | `ViewOnSite` | implemented | `Options.ViewOnSite`; change view renders the link. |
| A2 | `GetQueryset` / `GetSearchResults` | implemented | `TypedHooks[T]` and `RegisterWith`; exercised by `hooks_test.go`. |
| A2 | `GetListDisplay`, `GetListFilter`, `GetSearchFields`, `GetOrdering`, `GetReadonlyFields` | implemented | Per-request hooks with static fallbacks; wired through changelist rendering, query building, forms and autocomplete (`dynamic_changelist_test.go`). |
| A2 | `GetFields`, `GetFieldsets`, `GetInlineInstances`, `GetForm`, `GetFormsets` | implemented | `Options.Get*` hooks; `dynamic.go`; tests in `dynamic_test.go`. |
| A2 | `ResponseAdd` / `ResponseChange` / `ResponseDelete` | implemented | `Options.Response*`; change/add/delete views. |
| A2 | `MessageUser` | implemented | `Options.MessageUser`; `messages.go`; tests in `options_test.go`. |
| A2 | `LogAddition` / `LogChange` / `LogDeletion` | implemented | `Options.Log*`; `logging.go`. |
| A2 | `ConstructChangeMessage` | alternative | `Options.ChangeMessage` builds the history message from before/after values. |
| A2 | Permission hooks and object-level checks | implemented | `Options.Has*Permission`; `permissions.go`; negative permission matrix. |
| A3 | `FormfieldForForeignKey`, `FormfieldForManyToMany`, `FormfieldForChoiceField`, `FormfieldForDbField` | implemented | `Options.FormfieldFor*`; `dynamic.go`; tests in `hooks_test.go`. |
| A3 | `FormfieldOverrides` by type and field | alternative | `Options.FieldOverrides` keys on schema type or Go field name and customises attributes/widgets. |
| A3 | `LabelForField`, `DisplayForField`, `DisplayForValue` | implemented | `display.go`. |
| A3 | Admin date/time widget | implemented | `forms.Date`/`forms.DateTime`; `modelform.go` mapping; field overrides can replace the widget. |
| A3 | Split datetime widget | implemented | `forms.SplitDateTime` and `Options.SplitDateTimeFields` render separate date/time inputs and combine them in validation; `forms_test.go`/`timefield_test.go`. |
| A3 | File and image widgets | implemented | `forms.File`/`forms.Image`; streaming uploads; file checks `E328`. |
| A3 | Autocomplete widget | implemented | `autocompleteWidget` and the permission-checked autocomplete endpoint; checks `E130`-`E132`. |
| A3 | Filtered multi-select widget | implemented | `FilterHorizontal`/`FilterVertical` multi-select rendering in `widgets.go`. |
| A3 | Raw-id widget | implemented | `RawIdFields` numeric relationship inputs; checks `E128`/`E129`. |
| A3 | Fieldset `collapse` | implemented | `renderFieldsWith` emits `<details>` when the class contains `collapse`. |
| A3 | Fieldset `wide` / `extrapretty` | implemented | `renderFieldsWith` emits the classes on fieldsets and ships `.module.wide`/`.module.extrapretty` layout CSS (`fieldsetCSS`). |
| A3 | Fieldset `tab` | implemented | Contiguous `tab` fieldsets render an accessible tablist/tabpanel group with progressive enhancement, keyboard navigation, CSS and no dependencies (`TestFieldsetTabsAndLayoutClasses`). |
| A3 | `prepopulated_fields` JavaScript without dependencies | implemented | `prepopulatedScript` is inline and dependency-free. |
| A4 | `TabularInline` / `StackedInline` | implemented | `TabularInlineFor`/`StackedInlineFor`; `inlines.go`; inlines tests. |
| A4 | `extra`, `min_num`, `max_num`, `can_delete` | implemented | `Inline.Extra`/`MinNum`/`MaxNum`/`CanDelete`; `forms.FormSet.SetLimits`; checks `E140`/`E141`/`E179`. |
| A4 | `can_delete_extra` | implemented | `Inline.CanDeleteExtra` and `FormSet.SetCanDeleteExtra`; extra rows omit the checkbox and ignore submitted deletes. |
| A4 | `show_change_link` | implemented | `Inline.ShowChangeLink`; check `E247`; change links in `inlines.go`. |
| A4 | `fk_name` | alternative | The parent field is an explicit argument to `InlineFor[T](parentField, fields...)`. |
| A4 | Custom formset type | alternative | `CustomInline` render/save hooks replace the formset with fully custom behavior (`CustomInlineOptions`). |
| A4 | `get_extra`, `get_max_num`, `get_min_num`, `get_queryset` | implemented | `Inline.GetExtra`/`GetMinNum`/`GetMaxNum` and `Queryset`, plus the typed `InlineQueryset[T]` helper. |
| A4 | Per-inline `formfield_for_*` | implemented | `Inline.FormfieldForDbField`/`ForeignKey`/`ManyToMany`/`ChoiceField`, applied to every inline row form. |
| A4 | Per-inline permissions | implemented | `Inline.Permission`; checks `E195`/`E270`/`E312`/`E313`; `TestInlinePermissions`. |
| A4 | Read-only inlines | implemented | `InlineFor` read-only rendering; `EditableInlineFor` for editing. |
| A4 | Nested inlines | implemented | `Inline.Nested` child inlines are validated, bound recursively, rendered per parent row and saved through `renderInlineFormSet`/`saveInlineFormSet`; nested validation rolls back atomically (`TestNestedAdminInlinesRenderAndSave`). |
| A4 | Inline validation, deletion and limits | implemented | Formset binding, management errors, `SetLimits`, `SetCanDelete`; inline tests. |
| A5 | `ActionFunc` helper | implemented | `actions.go` with `ActionRequiresConfirmation`, `ActionPermission`, `ActionLog`, `ActionBatchSize`. |
| A5 | `ActionsOnTop` / `ActionsOnBottom` | implemented | Options fields; changelist placement in `views.go`. |
| A5 | Selection counter | implemented | Accessible `.action-counter` status is updated by the dependency-free changelist script as rows are checked or select-all is toggled; `TestChangelistJSEnhancements`. |
| A5 | `GetActions` / `GetAction` | implemented | Per-request `Options.GetActions` and `Options.GetAction` hooks feed rendering, selection, confirmation and execution (`TestDynamicActionHooksAndSelectionCounter`). |
| A5 | Action confirmation | implemented | `Action.RequiresConfirmation`; confirmation page; check `E211`. |
| A5 | Dry-run actions | implemented | `Action.Preview` plus the confirmation-page `Dry run` button and `_dryrun` handling; previews never execute or log. |
| A5 | Action logging | implemented | `Action.LogAction`/`LogMessage`; history entries; checks `E182`/`E203`/`E331`. |
| A5 | Batched execution | implemented | `Action.BatchSize`; check `E185`; batching tests. |
| A5 | Structured history diffs | implemented | `history.go` records per-field before/after diffs in the change message. |
| A5 | Per-object and global history views | implemented | `historyView` and `adminHistory`; golden `history.html`. |
| A5 | History filters | implemented | Global history filters by app, model, actor, action and object text. |
| A5 | Revert from history | implemented | `LogEntry.Snapshot` stores pre-change values; per-object history exposes a POST revert for add/change/delete with permission checks. |
| A5 | Audit entries for bulk actions | implemented | Bulk actions log one concise history entry per selected object in `history.go`. |

Summary: **64** options audited, **59** implemented,
**5** alternative API, **0** partial and
**0** explicitly out of scope. No option is unclassified.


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

Implemented additionally (unreleased): social OAuth2/OIDC login providers
(Google, GitHub, generic OIDC) with PKCE/state cookies and domain policies;
email verification tokens/storage/view; a standard-library LDAP backend
(simple bind, subtree search, `ldap://`, `ldaps://`, StartTLS, direct-DN
binding and optional user creation); and a SAML 2.0 service-provider subset
(HTTP-Redirect AuthnRequest, HTTP-POST signed Response/Assertion with
XMLDSig/C14N verification, audience/issuer/condition/InResponseTo checks,
replay protection, SP metadata and login handlers).

Missing/divergent: none for the documented directory/SAML scope. LDAP includes
simple and SASL (`PLAIN`/`EXTERNAL`) binds, RFC 2696 paged search, referral
chasing, RFC 3062 password modify and schema introspection. SAML includes
SP-initiated SSO, Single Logout, encrypted assertions/NameIDs, SOAP artifact
resolution and IdP metadata import; see `docs/scope_and_exclusions.md` for the
explicit protocol limits.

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

The `shell` command supports multi-value assignments, TTY line editing, history
navigation, Tab completion and per-line evaluation limits; `showmigrations
--graph` prints dependency edges, leaves, missing dependencies and branches
without a database.

Intentional divergence: Foundry exposes the documented option subset rather
than mirroring every Django command flag.

## Backends and HTTP

Implemented: PostgreSQL wire protocol/SCRAM/pooling/transactions; native SQLite
pager/B-tree/overflow/journal/freelist/IR SELECT/writes/indexes; HTTP router,
views, static server, sessions, CSRF, test client, and a production `serve`
command with TLS 1.2+, graceful shutdown, configurable timeouts and static-file
mounting.

SpatiaLite subset: SQLite geometry BLOB codec (start/end markers, SRID, MBR,
classes 1-7 with Z/M/ZM), GeometryField storage/scanning and SQL functions
GeomFromText/MakePoint/AsText/AsEWKT/ST_SRID/ST_GeometryType/X/Y/ST_Intersects/
ST_Contains/ST_Within/ST_Disjoint/ST_Touches/ST_Equals/ST_Overlaps/ST_Crosses/
ST_Covers/ST_CoveredBy/ST_Distance/ST_DWithin/ST_Area/ST_Length/ST_Perimeter/
ST_IsEmpty/ST_NumGeometries, wired into ORM spatial lookups on SQLite.

Raster: PostGIS `RasterField`/`gis.Raster` with raster HEXWKB encoding/decoding
(1BB/2BUI/4BUI/8BSI/8BUI/16BSI/16BUI/16BF/32BSI/32BUI/32BF/64BF), pixel access,
mutation, geotransform, bounds and band statistics; out-db bands and advanced
map algebra use raw PostGIS SQL.

Scope notes: the SQLite engine implements a native FTS5 virtual-table subset
(`CREATE VIRTUAL TABLE ... USING fts5`, `MATCH` terms/phrases/prefixes/boolean
operators, incremental-shadow-index rebuilds and `DROP TABLE` cleanup), with
`bm25()`, `snippet()`, `highlight()`, configurable `unicode61`/`ascii`/`porter`
tokenizers and portable ranking in `search.SQLiteRanked`/`PortableRanked`;
FTS3/4 and other virtual-table modules are not implemented. GIS covers
PostGIS geometry/point fields, spatial lookups and the in-database raster
subset (including `Resample`/`MapBand`/`OverlayBands`), SpatiaLite BLOB and
SQL-function subsets on SQLite and native MySQL spatial columns/functions;
topology, R*Tree indexes and compressed/tiny SpatiaLite classes are out of
scope. Oracle, SQL Server and CockroachDB are not shipped backends. SQLite window SQL is validated against
the sqlite3 oracle and
external-schema constraints are preserved. PostgreSQL prepared statements,
core arrays/UUID/network/JSON/date-time types, hstore/citext/ltree and
pgvector `Vector` and PostGIS `Geometry` values (EWKB/SRID with Point,
MultiPoint, MultiLineString, MultiPolygon and GeometryCollection parsing with
Z/M coordinates, type codes, dimensions, bounding boxes, area/length,
distance, convex/non-convex polygon union, overlapping MultiPolygon and
polygon-only GeometryCollection union, rectilinear multi-intersection union,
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
generated for all 664 identifiers. `i18n.PluralCategory`,
`PluralCategoryDecimal`, `PluralCategoryFloat` and `PluralCategoriesFloat`
evaluate the generated CLDR cardinal rules with the full n/i/v/w/f/t/e/c
operands. `tools/genpluralrules.py` emits
`i18n/zz_plural_rules_cldr.go`; `TestPluralCategoryMatchesCLDRSamples` checks
all 5,715 `@integer` samples and `TestPluralCategoryMatchesCLDRDecimals` checks
all 4,631 `@decimal` samples across 225 locales, including `fil`, `pt-PT`, the
Indic zero/one languages and the `many` category for
`fr`/`pt`/`es`/`it`/`ca`. `formats/zz_locales_numbers_cldr.go` supplies native
digits, percent patterns, compact suffixes and exponent markers, backing
`PercentFormat`, `ScientificFormat`, `CompactFormat` and `Ordinal`.

## Guides and examples

The tutorial, admin guide, customization guide, production guide and
1.x→2.0 migration guide live in `docs/`. `examples/blog`, `examples/saas` and
`examples/custom-admin` are separate modules built and tested in CI.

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
- PostgreSQL supports pg_trgm `%`/`%>`/`%>>` operators, `<->` distance,
  `similarity`/`word_similarity`/`strict_word_similarity` expressions and
  GIN/GiST index options in migrations.
- PostgreSQL supports pgvector `VectorField`, `<->`/`<=>`/`<#>` distances,
  `VectorDistance`/`NearestNeighbors` helpers and HNSW index options.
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
- PostGIS union handles self-tangent rings, multiple shared vertices,
  partially covered holes, overlapping MultiPolygons and polygon-only
  GeometryCollections, with a `ST_Union` oracle test in CI.
- i18n exposes CLDR plural categories (including decimal operands) and
  per-locale gettext ordering for Arabic, Slavic, Baltic, Celtic, Semitic and
  Asian families. Formats covers 664 locale identifiers with native digits,
  percent/scientific/compact/ordinal output: hand-curated Django-parity
  entries plus every CLDR 49 locale with Gregorian date data, generated by
  `tools/genlocales`.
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
- GIS adds a SpatiaLite BLOB geometry codec and SQL-function subset on
  SQLite (`GeomFromText`, `AsText`, predicates, distance/measures, ORM spatial
  lookups).
- GIS adds PostGIS raster values (`gis.Raster`, `RasterField`) with HEXWKB
  codec, pixel statistics, geotransform/bounds, forms/admin integration and
  SQLite/MySQL TEXT fallback.
- SQLite adds a native FTS5 virtual-table subset with a shadow inverted index,
  `MATCH` query evaluation, write/delete reindexing, persistence,
  `bm25()`/`snippet()`/`highlight()`, `unicode61`/`ascii`/`porter` tokenizers
  and `search.SQLiteRanked`; FTS3/4 remain out of scope.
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
