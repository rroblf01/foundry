# Changelog

## 3.21.0 - 2027-01-01

Developer experience (reload, debug toolbar, deployable new projects),
passkeys, and fixes for two problems in 3.20.0: relations inside template
filters rendered empty, and `loaddata` dropped unknown fields silently.

### Upgrading from 3.20

- `loaddata` now fails on a field the model does not have.
- With `Debug`, `runserver` rebuilds and restarts on source changes
  (`--noreload` disables it).

### Changes

- Add `deploy/demo`, a public demo of the blog example that resets itself, and its `seeddemo` command.
- Add `tools/bench_django`, a reproducible comparison with Django, and its results in the benchmark page.
- **Behaviour change:** `loaddata` reports fields a model does not have, and accepts column and Django-style names (`pub_date`). It used to drop them silently, creating empty rows.
- Add `contrib/passkeys`: sign in with WebAuthn passkeys, with pages to register, use and delete them. `auth.ConfirmPassword` checks a password again under the login rate limit.
- Add `contrib/debugtoolbar`: with `Debug`, a panel at the foot of each page lists the ORM queries, templates, timing and likely N+1 or repeated queries. New projects include it.
- `startproject` writes a `Dockerfile`, a `compose.yaml` with PostgreSQL and a `.env` with random secrets; its settings read `FOUNDRY_DATABASE_URL`.
- `runserver` rebuilds and restarts the project when its sources change, as Django's reloader does (with `Debug`; `--noreload` disables it). While a change does not compile, the previous build keeps serving.
- ORM: `GroupBy(...).Count()` counts the groups; it counted the rows.
- Templates: relations are followed inside filters and comparisons too (`{{ post.Author.Name|upper }}` rendered empty in 3.20.0).
- Templates follow reverse relations: `{% for book in author.book_set.all %}`, a `related_name` in place of `book_set`, and `.count`.
- SQLite: hand-written SQL can use `EXISTS` and `NOT EXISTS`.

## 3.20.0 - 2026-12-31

Django parity across the ORM, admin, forms, templates and routing, SQLite
performance, security hardening and fixes found by building a whole project on
PostgreSQL, MariaDB, MySQL and SQLite.

### Upgrading from 3.19

Check these before upgrading; each is described in full below.

- Templates render times in the request's language and time zone (`DisableL10N`
  restores ISO text); `date`, `time`, `floatformat`, `cycle` and `urlencode`
  behave as in Django.
- The API writes `DateField` and `TimeField` values as `2006-01-02` and
  `15:04:05`.
- API nested writes are opt-in; the audit middleware ignores `X-Forwarded-For`
  unless `TrustForwardedFor` is set; unsafe requests with a foreign `Origin` are
  rejected (`CSRFTrustedOrigins`).
- Deactivated users hold no permissions; a `User` built in code needs
  `IsActive: true`. Cookie sessions of earlier releases are rejected once.
- `redirects.Middleware` only redirects requests the application answers with
  404; a redirect for a path that has a view no longer applies.
- Required form widgets carry the HTML `required` attribute, so browsers block
  an empty submission (`Form.OmitRequiredAttribute` restores the old output).
- A model's `Validate() error` method now runs, and `ModelForm` runs
  `Meta.Validators`.
- Editable admin inlines include their other foreign keys, and model forms show
  model defaults.
- Run `migrate` to create the custom permissions of `Meta.Permissions` and the
  tables of contrib apps.

### Changes

- **Behaviour change:** `redirects.Middleware` is a 404 fallback, like Django's `RedirectFallbackMiddleware`: it no longer redirects before the view runs, nor queries the database on every request.
- Contrib: WebSocket upgrades work behind `flatpages.FallbackMiddleware`.
- Add `foundry.RegisterCommand` (with `foundry.Command` and `foundry.CommandEnv`): projects can define their own management commands.
- i18n: `LocaleMiddleware{Bundle: i18n.DefaultBundle}` in the settings now uses the catalogs loaded later, not the initial empty bundle.
- Sessions: `Flush` sends the response; without `Accept: text/event-stream` the session middleware held streamed responses (SSE included) in memory until the handler returned.
- MariaDB: fix removing a check constraint, which used MySQL's `DROP CHECK`.
- MySQL 8: fix `UPDATE` and `DELETE` filtered by a `DateTimeField` (`Incorrect datetime value`).
- Sessions: the database store works on MySQL and MariaDB, indexes the session key, deletes expired sessions in one query and no longer swaps the global database while it runs.
- `loaddata` stores the values as the fixture has them (Django's raw save): `auto_now_add` and `auto_now` timestamps were replaced by the loading time, and `false` or `0` by the field's default. Add `orm.WithRawSave` and `orm.ApplyDefaults`.
- Auth: `HasPerm` also accepts Django's `"app.codename"` form.
- API: `DateField` and `TimeField` are serialized as `2006-01-02` and `15:04:05`, not as timestamps.
- Auth: `migrate` creates the permissions of `Meta.Permissions` and follows `Meta.DefaultPermissions`; both were ignored.
- Admin: editable inlines now include their foreign keys (other than the parent one), such as the product of an order line; they were left out.
- Forms: model forms show the model's default values, and a formset ignores an extra row submitted as it was shown.
- Templates follow model relations as in Django: `{{ post.Author.Name }}`, `{{ post.Author }}` and `{% for tag in post.Tags.All %}` used to render nothing.
- `orm.FullClean` also checks uniqueness, like Django's `validate_unique`.
- A model's `Validate() error` (without context) is no longer silently ignored.
- Fix the doubled "foundry:" prefix in configuration errors.
- Add `foundry.NewHandler(settings)`: the handler with the whole middleware stack, to test a project or serve it yourself.
- `help`: keep the summaries readable when a command has a long usage line.
- `sqlmigrate`: print the index statements for SQLite instead of a comment.
- SQLite: raw SQL accepts the `||` concatenation operator.
- SQLite: reads use indexes. Equality and `IN` filters on an indexed column no longer scan the table, joins on equal columns no longer compare every pair of rows, and long rows are read directly by primary key.
- Admin: fix `SearchFields` paths through relations (`"Author__Name"`, many-to-many included), which were documented but rejected at registration.
- Auth: add `createsuperuser --noinput`, reading `FOUNDRY_SUPERUSER_USERNAME`, `_EMAIL` and `_PASSWORD`.
- CLI: add `sqlflush`.
- `dumpdata`: add `--exclude`/`-e` (`fixtures.DumpOptions.Exclude`) and accept `--indent 2`, `--output FILE` with separate values.
- `check`: add `--tag`, `--list-tags`, `--fail-level` and `Settings.SilencedSystemChecks`.
- Admin: prefill add forms from the query string and `Options.GetInitial`.
- Admin: add a password change page and "Change password" / "View site" (`AdminSite.SiteURL`) header links; add `auth.ChangePassword`.
- Admin (behaviour change): the dashboard and sidebar list only models the user has permissions on, and the changelist hides **Add** and actions the user may not use. Add `Options.HasModulePermission` and `User.AllPermissions`.
- Flatpages: add `FallbackMiddleware`, the counterpart of `FlatpageFallbackMiddleware`.
- Contrib: add ready-made admin registrations `sitesadmin`, `redirectsadmin` and `flatpagesadmin`. A redirect with an empty `NewPath` now answers 410 Gone (it was ignored).
- Admin: add `Options.SearchHelpText` and `Options.ShowFacets` (filter counts; changelists with filters now offer a "Show counts" link).
- Sitemaps: add `sitemaps.Routes` (sitemap index and per-section files), `Section`/`NewSection` and pagination at 50,000 URLs; root-relative locations are now made absolute.
- Add `Settings.MediaRoot`/`MediaURL` (served by `runserver` with `Debug`), `X-Frame-Options` and `ensure_csrf_cookie` view decorators, `Form.Customize`, `i18n.Noop`, and translation of form labels, help texts and choices.
- Templates: `{% now %}` uses the request language and time zone (it always used `LANGUAGE_CODE`).
- Root package: add aliases for `validators`, `signing`, view decorators and `DateOnly`/`TimeOnly`.
- Forms: add `NullBooleanField`, `SelectDateWidget`, `MultiValueField`, per-field `ErrorMessages` and `FormSet.Clean`/`NonFormErrors`. Formsets now read the `_date`/`_time` inputs of split fields.
- **Behaviour change:** `ModelForm` runs `Meta.Validators` in `IsValid` and puts model validation errors on the form; a `URLField` without scheme gets `https://`; nullable boolean fields render as an unknown/yes/no select.
- **Behaviour change:** as in Django, `messages.Add` ignores debug messages unless `Settings.MessageLevel` is `"debug"` or the request calls `messages.SetLevel(r, messages.Debug)`.
- Templates: add `{% debug %}` and relative `{% include %}`/`{% extends %}` paths.
- Routing: add `RePath` (re_path), `Reverse`/`ReverseLazy`, `I18nPatterns` with `SetLanguage`, per-route `.CSRFExempt()`, `Settings.Languages`, `i18n.Languages()` and `{% get_available_languages %}`. `Router.Redirect` keeps the request language.
- **Behaviour change:** `{{ value }}` of a `time.Time` follows the request language and time zone; `DateField` and `TimeField` values use `DATE_FORMAT`/`TIME_FORMAT` and are not converted to another zone (also by the `date` filter). `{% localize off %}`, `unlocalize` and the new `Settings.DisableL10N` print ISO text. `{% if %}` compares times with `<`, `>` and `==`. Adds `timezone.DateOnly`/`TimeOnly`.
- ORM: `F()` follows forward relations (`F("author__name")`) in filters, expressions and updates.
- ORM: fix `author__id__gt`, `author__pk__in` and similar lookups testing for equality and ignoring the operator.
- SQLite: fix `Update` and `Delete` failing when the filter or the new value needs a subquery (`Exists`, `pk__in` subqueries).
- CLI: add `createcachetable [--database] [--dry-run] [table ...]` for the database cache backend.
- ORM: `Constraint.Accessor` turns a composite foreign key into a relation for filters, ordering, `Values` and `GroupBy`, with `LoadRelated` to load the object.
- ORM: fix a filter through a reverse relation behind a foreign key (`author__books__title`) breaking later filters on the same chain.
- ORM/migrations: expression indexes (`Index.Expressions`) and expression unique constraints (`Constraint.Expressions`) on PostgreSQL, MySQL 8 and the SQLite engine; MariaDB rejects them. The SQLite engine also reads and enforces `CREATE INDEX` on expressions.
- SQLite: rows with NULL in a unique index were rejected as duplicates by single-row writes.
- ORM: `GroupBy` and aggregates follow relations (`author__name`, `Sum("items__price")`); add `QuerySet.Having` and `CountDistinct`. Grouped queries can be ordered by aggregate names, grouped fields and fields a grouped key determines.
- ORM: fix `Agg.Where` producing invalid SQL (`FILTER`) on MySQL and MariaDB.
- SQLite: fix ordering grouped queries by an aggregate and `IN` on an aggregate in `HAVING`.
- Jobs: reserving a job and recording its result are retried after a deadlock, which MySQL and MariaDB could report under concurrent workers.
- ORM: `OrderBy`, `Values`, `ValuesList` and `Pluck` follow relations (`author__name`) and accept `pk`.
- ORM: `BulkCreate` accepts `BulkOptions` (`BatchSize`, `IgnoreConflicts`, `UpdateFields`/`UniqueFields` upsert) and batches large inputs; the native SQLite engine supports `INSERT ... ON CONFLICT`. Explicit primary keys are no longer overwritten.
- ORM/migrations: declare multi-column foreign keys with `orm.Constraint{Fields, To, ToFields, OnDelete}` (`migrations.ForeignKeyConstraint`).
- SQLite: enforce table-level (composite) `FOREIGN KEY` constraints with `ON DELETE`/`ON UPDATE`; they were silently discarded by `CREATE TABLE`. Renaming a table or index now keeps index SQL, partial conditions and table constraints intact.
- ORM/migrations: partial indexes (`Index.Condition`), descending index columns (`"-Field"`) and conditional unique constraints (`Constraint.Condition`) on PostgreSQL and SQLite.
- Migrations: fix `CreateIndex` with `Using`, `OpClasses` or `Concurrently` generating invalid Go; `RenameField` now follows the column in indexes and unique constraints.
- ORM: `F` expressions nest and gain `Div`/`Mod`; add `QuerySet.Contains`; export `foundry.Index` and `foundry.Constraint`. The native SQLite engine now keeps integer arithmetic integral (`7 / 2` is `3`).
- MySQL: fix a syntax error for querysets with an offset and no limit (`Offset(n)`).
- Views: `CreateView`, `UpdateView` and `FormView` redisplay the form when saving returns an `*errs.ValidationError` (model or `OnValid` validation) instead of answering 500.
- Email: add `Message.Attach` and `Message.AttachFile`.
- Views: add `web.FileResponse`, `Router.Redirect` (by route name), `web.SetSignedCookie`/`Request.SignedCookie` and `views.GetListOr404`.
- Routing: add `Router.Resolve` and `Request.URLName`. `web.Include` now panics on an invalid pattern, as `Patterns` does, instead of dropping the route.
- Forms: add `URL`, `Slug`, `UUID`, `Decimal`, `JSON`, `MultipleChoiceField` and `Hidden` fields; radio, checkbox, textarea, password and hidden widgets; `MinValue`/`MaxValue`; and a `validators` package with Django's validators. Forms render in templates without `|safe` (`{{ form }}`, `{{ form.as_p }}`, `{% for field in form %}`, `{{ form.email }}`). A `Clean` hook returning an `*errs.ValidationError` attaches its messages to the fields.
- Forms: `JSONField`s were left out of model forms; `SetPrefix` was ignored when reading submitted data; `HasChanged` reported untouched fields without initial value, dates and lists as changed.
- Messages: `{{ message }}`, `{{ message.tags }}`, `{{ message.level_tag }}` and extra tags (`messages.Add(r, level, text, "css-class")`).
- Pagination: `Paginator.GetPage` and `ElidedPageRange`; `{% for x in page_obj %}`, `page_obj.has_previous`, `has_other_pages` and `object_list` work in templates.
- Templates: `{% trans %}`, `{% blocktranslate %}` and `_()` use the i18n catalogs in the request's language without any wiring (`Engine.Translate`/`TranslatePlural` still take precedence). Add `context` and `noop`, `{% language %}`, `{% localize %}`, `{% localtime %}`, `{% timezone %}`, `{% get_current_language %}`, `{% get_current_timezone %}`, the `localize`, `unlocalize`, `utc` and `timezone` filters, and `{% load humanize %}`.
- Templates (behaviour change, as in Django): `date`, `time` and `floatformat` use the request's language and time zone, and accept `YEAR_MONTH_FORMAT` and `MONTH_DAY_FORMAT`.
- `makemessages` now extracts `{% blocktranslate %}` (only `{% blocktrans %}` was found) and `_("...")`, with the same message ids the engine looks up.
- Templates: add `{% partialdef %}`/`{% partial %}` (and `"page.html#name"`), `{% get_media_prefix %}`, and `name=value` arguments (`templates.Kwargs`) and `as name` for custom tags.
- Templates (behaviour change, as in Django): `{% cycle ... as name %}` prints its value unless `silent` and `{% cycle name %}` advances it; `urlencode` keeps `/` and writes `%20` instead of `+`; `{% url ... as name %}` no longer fails on an unknown route; a zero `time.Time` renders as nothing.
- Templates: fix `forloop` inside `{% cache %}`, `floatformat` with `g`/`u`, `add` with numeric strings and lists, `yesno` with two choices and no value, `stringformat:"d"` with floats, `first`/`last`/`random` on strings and `pluralize` on lists.
- Auth: `HasPerm` and `HasObjectPermission` deny deactivated users, superusers included. A `User` built in code needs `IsActive: true`.
- Auth: add `Group.String()` and `User.HasPerms`.
- Contrib: `migrate` now creates the tables of `sites`, `redirects`, `flatpages`, `contenttypes` and the admin history when those packages are imported; before, the first three had no way to be created and new projects needed `installadmin`. Add `migrations.CreateModelTables`/`RegisterModelPrerequisite`.
- Admin: add `TypedHooks.Columns` (computed columns that receive the object), `BeforeSave`/`AfterSave`/`BeforeDelete` (`save_model`, `delete_model`), `admin.RequestUser(ctx)` and preserved changelist filters after add/change/delete; `forms.ModelForm` gains `BeforeSave`.
- CLI: `startapp` also works as a project command (`go run . startapp name`); the migration history table no longer gets model permissions.
- Migrations: add `makemigrations --dry-run`; `sqlmigrate` accepts a unique name prefix.
- Admin and ModelForm: default labels are humanised like Django (`FirstName` → "First name"), and boolean columns show Yes/No on SQLite and MySQL instead of 1/0.
- runserver: with `Debug`, serve static files straight from `StaticFilesDirs` and app `static/` directories (no `collectstatic` needed).
- startproject: generated projects show "Log in" to anonymous visitors again (the navigation treated them as logged in) and use `middleware.Common` (APPEND_SLASH); `middleware.Common` no longer buffers flushed or hijacked responses.
- Admin: add `admin.RegisterAuth()`, Django-style Users and Groups admin (password confirmation on add, optional new password on change, group/permission selectors limited to superusers); `startproject` enables it. Forms gain `Form.AddField`.
- Admin: delete confirmations (single object and "Delete selected") list cascaded objects with counts, and `PROTECT`/`RESTRICT` references show a "Cannot delete" page instead of a server error.
- Admin: foreign key columns and read-only foreign keys show the related object's `String()` without `ListSelectRelated`.
- Admin: add `VerboseNamePlural` (model `Meta` and `admin.Options`); the admin now honours `Meta.VerboseName`, shows plurals in lists and navigation, uses the object's `String()` in history, and reports "The post “Title” was added successfully.".
- Migrations: generated files put one field per line and are no longer marked `DO NOT EDIT`; fixed invalid Go being generated for indexes with `Using`, `OpClasses` or `Concurrently`.
- Cache: the file cache locks across processes on Windows too.
- **Breaking:** the audit middleware records the connection address; `X-Forwarded-For` is only used with `MiddlewareOptions.TrustForwardedFor`.
- Tenancy: resolver failures answer 500 without the error text, and `ScopeStrict` matches no rows without a tenant.
- SSE: a client reconnecting after a server restart receives every retained event. Event IDs no longer start at 1.
- Jobs and audit: `Install` rewrites timestamps stored by earlier releases so that they sort correctly.
- Redis and PostgreSQL: channel brokers and `Pool.Listen` subscribe again after a lost connection instead of going silent; pooled Redis connections closed by the server are replaced; `Client.Subscribe` returns once the subscription is confirmed; a cancelled `PubSub.Receive` no longer corrupts the stream; `Lock.Unlock` can be retried after an error.

### Important

- The built-in SQLite engine wrote integers between 2^31 and 2^47 (millisecond timestamps, large identifiers, `DurationField`) with the wrong record type, leaving the row unreadable. Rows written by earlier versions with such values stay damaged: restore them from a backup.

### Security

- API: nested writes are opt-in per relation and field (`Serializer.AllowNested`); they could modify any related column. Restricted serializers no longer erase excluded fields or many-to-many links, failed authentications are throttled and multipart temporary files are removed.
- GraphQL: query cost, errors and value nesting are bounded and fragment cycles rejected; mutations require a POST with a content type a browser cannot send cross-site unasked.
- Deeply nested geometries no longer crash the process; image resizing has a pixel limit; S3 no longer overwrites objects when the existence check fails.
- SAML claims are read only from the assertion's own statements; content injected inside the signature could impersonate any user.
- `__iexact` lookups treat `%` and `_` literally. They allowed signing in as another account through social, SAML, LDAP or `EmailBackend` logins.
- Social login requires a verified email address (`AllowUnverifiedEmail` opts out).
- LDAP authentication refuses SASL EXTERNAL, which accepted any password.
- Pages carrying a CSRF token are no longer stored by the page cache.
- Decompressed SAML messages are limited to 1 MiB; the login limiter ignores the case of the username; logout empties the whole session.
- Social and SAML sessions now persist, and the SAML state cookie survives the provider's POST (`auth.SAMLCSRFExempt` covers CSRF).
- Fixed password change with a custom user model, relative links in account emails (`Settings.SiteURL`), ID tokens without an email, password reset with a duplicated address and LDAP filter and password encoding.

### Fixed (jobs, cache, channels, search, audit)

- Jobs: stale or concurrent workers no longer overwrite or double-count a job (`ErrClaimLost`), results are recorded during shutdown, releasing a singleton no longer reports a false lost lease, and schedules need at least 1 s.
- Cache: distinct keys no longer collide; namespace and prefix `Clear` no longer wipe other data (the file backend no longer deletes unrelated files); file and database backends are safe under concurrent use. Keys with spaces, control characters or `~`, or over 250 bytes, are stored under new names.
- Cache: fixed stale tagged and tiered entries, `Incr` after `Set` on Redis and memcached, memcached TTLs over 30 days and `GetOrSet` waiters after a panic.
- Channels: SSE no longer drops events under concurrent publishing, across instances or after a restart; fixed Redis presence expiry, `CountPrefix` on SQLite and WebSocket disconnects on non-JSON data.
- Search: fixed `MySQLRanked` arguments and the ranking of nullable text fields.
- Audit: correct time ordering and filtering, entries survive client disconnects, `Install` works on MySQL, and `IgnoreForwardedFor` stops trusting `X-Forwarded-For`.

### Fixed (api, graphql, files, gis)

- API: PATCH with many-to-many values; JSON, array and hstore fields; large integers; XML text and `<field name>` lists; filters by JSON name; cursor pagination without the key field; no write happens before a `?format=` error.
- GraphQL: field merging, directives on fragment spreads, null propagation, argument defaults, surrogate pairs and `ModelObject` values.
- Files: S3 signing of reserved characters, failed multipart completion, empty uploads, concurrent saves, empty in-memory files and URL escaping.
- GIS: WKT Z/M coordinates and Multi* geometries round-trip.

### Added

- Django test tools: `AssertTemplateUsed`/`AssertTemplateNotUsed`, `AssertInHTML`, `AssertJSON`, `testclient.AssertHTMLEqual`/`AssertJSONEqual`, `testcase.AssertFormError`, `testcase.OverrideSettings` and `testcase.CaptureOnCommitCallbacks`.
- The `diffsettings` (secrets masked) and `findstatic` management commands.
- Generated columns (`generated=` tag), Django's `GeneratedField`, on SQLite, PostgreSQL, MySQL and MariaDB; the built-in SQLite engine now computes them.
- `BulkCreate` assigns the right primary keys on MySQL and MariaDB.
- `DurationField` and other defined integer types are stored correctly on SQLite, MySQL and MariaDB.

### Fixed

- The test client now sends cookies set by a redirecting response to the next page, and repeats the method and body on 307 and 308 redirects, as browsers and Django do.
- Self-referencing relations: `Exists`, `Subquery` and `AggregateOf` compared the inner rows with themselves; the SQLite engine now also lets a table alias hide the table name.
- `Filter(reverse, nil)` and `Filter("relation__field__isnull", true)` now match rows without related objects, as in Django.
- `Update`/`Delete` filtered by an annotation with `__in` or `__range` (SQLite), and through a self relation (MySQL error 1093).
- `PrefetchWith` follows the parent queryset's database and no longer loses rows when the prefetch queryset uses `Only()`.
- `__week`, `__week_day`, `__day_of_year` and `__iso_year` on MySQL and MariaDB.
- Forms and admin: nullable pointer fields show their value instead of a memory address; boolean model fields are no longer required; saving an untouched form keeps seconds and the digits of string decimal fields.
- MySQL/MariaDB report matched rows, so saving an unchanged object no longer fails with "object does not exist".
- After `auth.Install`, saving a model no longer runs `CREATE TABLE` and a full permission sync on every save (on MySQL it committed the open transaction).
- Pointer fields: templates and `Filter` now read through them (templates printed addresses and `{% if %}` comparisons were wrong). Emptying an optional field in a `ModelForm`, the admin or the API now stores `NULL` instead of keeping the old value, a nullable `time.Time` at zero is stored as `NULL`, and partial API updates of models with date fields no longer fail.
- Migrations: models that reference each other can now be migrated on PostgreSQL and MySQL; reverting a squashed migration also forgets the ones it replaces (the next `migrate` used to skip creating its tables); MySQL can drop foreign key columns.
- `flush` empties self-referencing tables on MySQL/MariaDB and mutually referencing tables on SQLite.
- `Values`/`ValuesList` return `bool` and `time.Time` for boolean and date/time fields on every backend, and the MySQL driver returns numbers and dates with their Go types instead of bytes. This fixes admin change links pointing to id 0 on MySQL/MariaDB, and the admin list on SQLite and MySQL showing booleans as `1`/`0` (with `list_editable`, unchecked boxes were shown checked and saved as true).
- SQLite engine: indexes with large or very uneven keys could be written as a malformed database (`PRAGMA integrity_check` failed, or an insert panicked or failed with `incremental write fallback`). A database already affected can be repaired with `sqlite3 file.db REINDEX`.
- Migrations: renaming a model no longer deletes many-to-many links; the implicit join tables and their columns are renamed (new `AlterJoinTable` operation).
- Sessions: `SetExpiry` and `SessionCookieAge` are now enforced by `CacheStore`, and signed cookie sessions carry their own expiry so a copied cookie stops working. Cookie sessions issued by earlier versions are rejected once, so those users log in again.
- Custom template tags receive the pending messages instead of the internal lazy value. `templates.Lazy` is now a struct with `Get` and `Peek`; `messages.Peek` is new.


- `migrate` and `flush` now create the content types and model permissions (`migrations.RegisterPostMigrate`); `flush` keeps the migration history.
- Fix: `migrate` now creates the admin history table; the admin index of a new project answered with a 500 error.
- Fix: server errors and recovered panics are now logged; previously `ServerError` discarded the error. Admins receive them by e-mail when `Debug` is off.
- Settings: add `LogLevel`, `LogFormat`, `Logger` and the session cookie settings; `SessionCookieSecure` now also applies to managers created before `Configure`.
- ORM: add `Alias`/`Annotated` with `AggregateOf` relation aggregates, and `orm.Prefetch` with a custom queryset and target field for reverse and many-to-many relations.
- Fix (PostgreSQL): a handled duplicate in `M2M.Add`, `GetOrCreate` or `UpdateOrCreate` inside a transaction no longer aborts it, and `Commit` of an aborted transaction now returns an error instead of silently discarding the data.
- Templates: add `querystring`, `resetcycle` and `get_static_prefix`; `join` keeps `safeseq` items safe and `linebreaks` does not re-escape safe input.
- Templates: fix `forloop` and `{% cycle ... as %}` being ignored when only used inside `{% if %}`.
- ORM: add `OrderBy("?")`, `QuerySet.Reverse` and `M2M.Set`.
- Views and auth: generic views also expose model-named context variables and `ListView`/`DetailView` take extra context; messages are only consumed when displayed; add `auth.LoginRedirectURL`/`LogoutRedirectURL`; login now rotates the CSRF token.
- Forms: required widgets now carry the HTML `required` attribute (not in formsets; see `Form.OmitRequiredAttribute`). Fixed parsing of `datetime-local` values with seconds, booleans such as `True`, `NaN`/`Inf` floats and malformed e-mail addresses; password inputs now keep their attributes.
- Add the `flush` and `sendtestemail` commands, `email.MailAdmins`/`MailManagers` with `Settings.Admins`, and `Session.SetExpiry`.
- URLs: add namespaces (`Router.Namespace`), keyword arguments in `Reverse` and `{% url %}`, and `RegisterConverter`.
- Templates: add `blocktranslate`, named date formats and the `escapeseq`, `iriencode`, `random` and `unordered_list` filters; `slice`, `slugify`, `floatformat`, `urlize`, `truncatechars`, `truncatewords` and time rendering now behave as in Django.
- ORM: add `orm.FullClean` (Django's `full_clean`) and `orm.Display` (`get_FOO_display`).
- ORM: a relation tag that starts with `on_delete=` no longer panics; the `ForeignKey` type is inferred, matching the README example.
- ORM: filter across reverse relations (`posts__title`), chain date transforms (`created__year__gte`), use `pk` as a lookup, pass querysets or `ValuesQuery` to `__in`, and add `orm.Exists`. SQLite `Update`/`Delete` now work with filters that need subqueries.
- Migrations: `makemigrations` detects renamed fields and models and, once confirmed (interactively or with `--rename`), keeps their data instead of dropping and recreating them.
- Add the `signing` package, the counterpart of `django.core.signing`: `Sign`/`Unsign`, timestamped values with expiry, `Dumps`/`Loads`, key rotation and `RandomSecretKey`.
- Testing: add `Response.AssertContains`/`AssertNotContains`/`AssertStatus`/`AssertRedirects` and `testcase.AssertNumQueries`.
- Migrations: `migrate <app> <migration|zero>` moves an app forwards or backwards to a migration, reverting dependents (`migrations.MigrateTo`).
- Templates/auth: `{{ user }}` is available in templates behind the authentication middleware (`templates.RegisterContextProcessor`, `auth.ContextProcessor`), with `User.IsAuthenticated`/`IsAnonymous`/`GetFullName`/`String`.
- Views: add `web.RequireMethods`/`RequireGET`/`RequirePOST`/`RequireSafe`, `CacheControl`, `NeverCache`, `VaryOnHeaders`, `VaryOnCookie`, `auth.UserPassesTest` and `auth.StaffMemberRequired`.
- Forms: add `Form.CleanField` (Django's `clean_<field>`) and `Form.Clean`; ModelForms now validate slug, URL, UUID and positive integer fields.
- Templates: accept common Django syntax that failed or rendered nothing: `{% load static i18n tz l10n cache %}`, filters inside `{% if %}`, negative literals, `_("...")`, `{% for ... reversed %}`, loops over maps (`.items`/`.keys`/`.values`) and strings, `as name` on `url`/`firstof`/`now`/`widthratio`/`trans`/`static`, `{% with x as y %}`, `{% ifchanged %}...{% else %}` and snake_case attribute access (`page.has_next`).
- CSRF (security): unsafe requests carrying an `Origin` header must match the request host or `Settings.CSRFTrustedOrigins` (Django's `CSRF_TRUSTED_ORIGINS`). Deployments whose proxy rewrites `Host` need to list their public origin.
- Messages: adding a message no longer overwrites unread ones, and `Get` includes messages added during the same request.
- Test client: a query string or fragment written in the path is no longer escaped into the path.
- SQLite: support `SAVEPOINT`/`RELEASE`/`ROLLBACK TO`, so nested `Atomic` blocks work on the default database, and make each statement inside a transaction atomic.
- ORM: add `orm.OnCommit`/`foundry.OnCommit` (Django's `transaction.on_commit`); callbacks of a rolled-back savepoint are discarded.
- Signals: `QuerySet.Delete` now sends `pre_delete`/`post_delete` for each row when receivers are connected, and `M2MChanged` is actually sent by `Add`/`Remove`/`Clear`.
- ORM: `Exclude` and negated `Q` keep rows with NULL in the tested column, as Django does.
- ORM: `Values`, `GroupBy`, `Only`, `F` and similar now reject relation paths such as `Author__Name` instead of silently using the foreign key.
- Forms: model choice selects, and ModelForm/admin choice selects without a default, now start with a blank `---------` option as in Django, so an optional relation no longer submits the first row; textareas get `maxlength`. New `forms.EmptyLabel` option.
- Templates (security): `truncatechars_html`/`truncatewords_html` no longer emit untrusted input unescaped; they now keep and close HTML tags like Django.
- ORM: `Update`/`Delete` now reject querysets with `Limit`/`Offset` instead of silently writing every matching row, and `Count` respects the slice, as in Django.

## 3.19.0 - 2026-12-29

- Templates: add opt-in fragment caching with `{% cache key timeout [tags...] %}{% endcache %}`, `Engine.FragmentCache`/`FragmentCachePrefix`, tag invalidation via `Engine.InvalidateFragmentTag`, local singleflight and namespaced keys for `TieredCache`.
- ORM: add `PageByCursor` keyset pagination with opaque ordering-checked cursors for non-null scalar orderings, and `Loader[T]` request-scoped identity map/batching (`Load`, `LoadMany`, `Prime`, `Invalidate`, `Clear`).
- Auth/sessions: add optional `SessionVersioning` backed by cache/Redis with `CacheSessionVersionStore`, `RevokeUserSessions` and `RevokeSession`; login stores and checks the per-user version across replicas.
- Migrations: add PostgreSQL `CREATE INDEX CONCURRENTLY` support (`Concurrently` on index operations/IndexDef), non-atomic migration auto-detection, `--lock-timeout`/`ApplyOptions.LockWait`, `--statement-timeout`/`ApplyOptions.StatementTimeout`, and `BatchedBackfill`.
- Runtime: `serve` reads finite cgroup v2/v1 memory limits and applies a 90% Go soft memory limit unless `GOMEMLIMIT`/`GOGC` is set.
- Docs: add fragment cache, cursor pagination, loader, session revocation, online migration helpers and post-v3.18 review notes; rebuild English and Spanish documentation sites.

## 3.18.0 - 2026-12-28

- Templates/CSRF/HTTP: compile template expressions to closures, cache promoted field-access plans, pool loop frames and write scalar values without extra boxing; make CSRF tokens/cookies lazy so anonymous pages without forms emit no `Set-Cookie`/`Vary: Cookie`; avoid session `Vary: Cookie` when no session was used; add shared `web.RequestState`, pooled router recorders and lower-allocation middleware pipeline.
- ORM: add cached scan plans and fast joined-row attachment, `Batch`/`NewBatchQuery`/`Pluck` APIs, `SetDatabaseAlias`-aware `ReadReplicaRouter` with health checks, fallback, read-after-write routing, `WithPrimaryRead`, `RoutedContext`, `AtomicOn` and `AtomicWrite`.
- PostgreSQL: add PgBouncer-safe `prepared_statements=unnamed|disabled` modes, `acquire_timeout`, `max_waiting`, `idle_timeout`/idle reaper, pool timeout/saturation stats, `ErrPoolTimeout`/`ErrPoolSaturated` mapped to HTTP 503 via `errs.ErrOverloaded`, and connection lifecycle observer events.
- Cache: add `LocMemCache.MaxBytes` byte budgets with LRU eviction/byte stats, `TieredCache` L1/L2 promotion and failure fallback (`StrictL2`), Redis Pub/Sub invalidation (`SubscribeInvalidation`) and distributed `GetOrSet` with Redis locks while keeping local singleflight first.
- Observability: add database query observer (`orm.SetQueryObserver`/`foundry.SetQueryObserver`) with redacted SQL shapes, pool wait timing and connection lifecycle; add `middleware.SlowQuery` with slow logs, optional rate-limited EXPLAIN callback and N+1 detection; export cache bytes/entries/evictions and DB pool wait/in-use/idle/max gauges through Stats and OTLP; add opt-in `templates.Engine` render stats.
- Realtime/jobs: add `channels.Presence` implementations (in-memory, Redis, SQL) with TTL heartbeats and prefix counters, peer-targeted `MemberRoom`/`PublishMember`, SSE replay ring buffer with monotonic IDs and `Last-Event-ID` reconnect, `jobs.Singleton` leases with fencing tokens (in-memory, DB, Redis), and `web.Drain`/`foundry.ReadinessHandlerWithDrain` for graceful shutdown of readiness, SSE and WebSocket streams.
- Benchmarks/tests: add template include/detail, middleware anonymous GET, ORM `auth.User`/`Listing` `SelectRelated`+`Only`, and cache L1/L2/invalidation microbenchmarks with `TestAllocationBudgets` regression limits and release/improvements documentation.

## 3.17.0 - 2026-12-28

- Redis: add a standard-library RESP2 client (`redis` package) with pooled connections, ACL username/password auth, TLS, database selection, client name, timeouts, pipelining, Pub/Sub, Lua scripts (`Script`) and pool/command `Stats()`.
- Redis cache: refactor `cache.RedisCache` onto the pooled client, support `redis://`/`rediss://` entries and connection options in `Settings`, pipeline `GetMany`/`SetMany`/`DeleteMany`, use scoped `SCAN`+`DEL` instead of `FLUSHDB` in `Clear`, and add atomic `IncrementWindow` (Lua `INCRBY`+`PEXPIRE`).
- Limits: `middleware.RateLimit`, `api.Throttle` and auth login limits use the atomic fixed-window helper so shared Redis/Memcached limits no longer store a serialized zero before incrementing.
- Realtime: add `channels.RedisBroker` implementing Pub/Sub fan-out for SSE/WebSocket hubs across instances.
- Locks: add `redis.Client.TryLock` with token-checked Lua unlock/extend helpers for short-lived distributed coordination.
- Observability: expose Redis client pool/command stats through `Stats()`; existing `observability.StatsHandler` providers accept `RedisCache` and `redis.Client` automatically.

## 3.16.0 - 2026-12-28

- Performance: PostgreSQL driver reuses a bounded 64 KiB read buffer, decodes `DataRow` in one pass, uses binary result format for common scalar OIDs with text fallback, shares the `pg_type` catalog per pool, and exposes `QueryBatch`/`ExecBatch` pipelining. Custom `TypeDecoder` callbacks receive owned copies.
- Performance: ORM fast scanner supports integer foreign keys and nullable pointers (including `SelectRelated`); `QuerySet` chains are copy-on-write; `ForEach` streams callbacks, `Paginate` uses `COUNT(*) OVER ()`, `PrefetchRelated` runs bounded-concurrently with batched M2M loads, and `PrefetchReverse` batches reverse-FK children.
- Performance: `middleware.GZip` uses a bounded writer pool (`GZip.PoolSize`, default 8); cache middleware coalesces concurrent misses, honors `Vary: Accept-Encoding`, and `cache.GetOrSet` shares in-flight computations. Template render state is pooled and filter lookups precompute lowercase keys.
- Sessions decode signed cookies lazily; `api.Throttle` bounds and cleans in-memory windows; `staticfiles collectstatic --precompress` writes `.gz` siblings and `web.StaticServer` negotiates `br`/`gzip` while preserving `ReaderFrom`/sendfile.
- ORM: add `Filter("Relation__in", values)`, `AtomicRetry`/`AtomicRetryPolicy`/`IsRetryable` for serialization/deadlock retries, and `RetryPolicy`.
- Observability: add `observability.StatsHandler` (runtime heap/GC, DB pool, cache hit rates, metrics) and `Stats()` counters for `LocMemCache` and MySQL pools.

## 3.15.1 - 2026-12-28

- PostgreSQL: wait for the context cancellation watcher to exit before clearing the socket deadline and returning a connection to the pool, preventing cancelled requests from poisoning reused connections with a stale timeout.

## 3.15.0 - 2026-12-27

- Migrations: skip cross-application dependency inference for tables owned by migration prerequisites, so foreign keys to `auth.User` no longer emit a nonexistent `auth.0001_initial` dependency.
- Testcase/migrations: coordinate table-owning migration prerequisites with automatic schema detection; `testcase.New` skips models whose tables are created by prerequisites (including `auth_user` and the other auth tables), and migration execution skips duplicate `CreateModel`/`CreateJoinTable` operations for prerequisite-owned tables.

- Migrations: generate compilable default literals (including conditional `time` imports, typed numbers and byte slices); enforce `NOT NULL` on `AddField` across backends; skip prerequisites for `--fake`; include dependency closures in `migrate <app>`; seed `sqlmigrate` preview state from prior migrations and render field/index/table SQL; avoid dropping unmanaged or prerequisite-owned tables; clean removed-field indexes and support `RenameIndex` on unapply; preserve `ReverseSQL`, index method/operator classes, `Replaces` and `Atomic` during optimization/squash; propagate dependencies to `--run-python` and squashed migrations.
- ORM/query/SQLite/MySQL: enforce SQLite `NOT NULL` and `CHECK` constraints (including raw SQL `CREATE TABLE` preservation), three-valued NULL comparisons, `FILTER` on `COUNT(*)`, set-operation ordering/limits, MTI `auto_now` columns, composite-relation nested lookup rejection, typed/blob defaults, MySQL DDL for field/index/constraint changes and compiler support for `LIKE`/JSON/date expressions and `ORDER BY NULLS FIRST/LAST`, and MySQL joined `UPDATE`/`DELETE` subqueries.
- Sessions/middleware/realtime/admin/auth: preserve non-success status codes through gzip, bypass cache for cookie/authorized requests with `Vary: Cookie`, rotate session keys on login, persist cache-session generation across TTL expiry, align auth prerequisite tables with model constraints, skip prerequisites on fake runs, unblock WebSocket handlers when the hub closes, filter global admin history by view permissions, and preserve the full union of response-writer optional capabilities.

## 3.14.0 - 2026-12-26

- Migrations: normalize field default values during autodetection so generated untyped literals such as `Default: 0` compare equal to typed schema defaults (for example `int64` for `BigIntegerField`), preventing `makemigrations` from repeatedly emitting identical `AlterField` migrations.
- Sessions/WebSocket: prevent the streaming session middleware from writing a final HTTP response after the handler hijacks the connection (for example a WebSocket upgrade), and let middleware wrappers intercept `http.Hijacker` instead of bypassing the wrapped writer.
- Channels/WebSocket: send at most one Close frame per connection: `Conn.ReadMessage` echoes a client Close without `Conn.Close` immediately sending a second one, and `Conn.Close` skips the frame when `WriteMessage(OpClose, ...)` already sent it.
- Migrations/ORM: translate Django-style `on_delete` values into valid SQL actions (`PROTECT` → `RESTRICT`, `SET_NULL` → `SET NULL`, `SET_DEFAULT` → `SET DEFAULT`, `DO_NOTHING` → `NO ACTION`) in the query compiler, migration executor, previews and SQLite alter paths, and accept `DO_NOTHING` in system checks.
- Migrations: infer cross-application dependencies from foreign-key and join-table operations when generating migrations, so migrations that reference another app's tables are ordered after that app's target migrations.
- Migrations/Auth: register auth table setup as a migration prerequisite so `migrate` creates `auth_user` and the other auth tables before pending migrations, allowing foreign keys to `auth.User` on fresh PostgreSQL databases.
- Migrations/ORM: use base integer types (`bigint`/`integer`/`smallint`) instead of PostgreSQL `serial`/`bigserial` pseudo-types for foreign key and one-to-one columns, preserving nullable foreign keys without implicit `NOT NULL`; legacy migrations with serial relation types are normalized during compilation and autodetection.
- Uploads/HTTP robustness: report oversized request bodies as HTTP 413 in CSRF verification, CRUD/form views, admin forms and API endpoints instead of a misleading CSRF 400/403; preserve `*http.MaxBytesError` chains; clean up temporary upload files when streaming multipart parsing fails part-way; lower multipart in-memory buffering and spool uploaded files larger than 1 MiB to temporary disk files; remove the API JSON decoder's undocumented 10 MiB cap; serve production static files outside session/CSRF/auth middleware while retaining security headers and host validation. Documentation now includes the Django 6.1 + Daphne comparison benchmark in both languages.
- Security/host validation: enforce `Settings.AllowedHosts` in the production `serve` handler and the development server, returning HTTP 400 for disallowed `Host` headers; debug mode falls back to local hosts and entries support exact names, `.example.com` suffixes and `*`.
- Forms and server-rendered front end: add `Form.AsP`, `AsUl` and `AsTable`, single-field row helpers (`FieldP`/`FieldUl`/`FieldTable`), exported `BoundField`/`BoundFields`, `NonFieldErrors` and `forms.DefaultCSS` with accessible light/dark form and CRUD styles; template expressions now resolve pointer-receiver methods such as `form.BoundFields`.
- CRUD: add `views.CRUD[T]`/`CRUDOptions[T]` composing list/detail/create/update/delete with pagination, `?q=` search, configurable lookup keys and redirects, plus `views.DefaultCRUDTemplates` accessible starter templates.
- Scaffold/production: `foundry startapp <app> --crud` generates a working Item model, migration, admin registration, CRUD router, templates and stylesheet, wiring generated projects automatically; generated `settings.go` reads `FOUNDRY_*` environment variables, `main.go` loads the hashed static manifest, `urls.go` mounts `/healthz` and `/readyz`, and the README documents production builds.
- Browser E2E and CI: the blog example gains a public CRUD at `/posts/` and Playwright/axe now covers its lifecycle, validation, search, delete confirmation and CSRF rejection; CI verifies `-tags production` builds, excludes `runserver`/`shell` from production binaries and runs the external-service integration matrix on GitHub Actions. Documentation and parity notes were refreshed for already-shipped XML/YAML/GraphQL, SAML/LDAP, FTS5 and GIS features.
- Verification and security hardening: fix `loaddata` format auto-detection and XML/YAML fixture serialization of nullable time fields, install content types from `admin.Install`, include `installadmin` in generated project quickstarts, coerce numeric GraphQL ID variables, reject backslash/control-character login `next` open redirects, block static-directory symlink escapes, cap `Common` middleware response buffering, detect oversized multipart uploads, and bound XML/YAML/GraphQL/LDAP/SAML nesting plus GraphQL fragment cycles and resolver panics.
- Middleware: add `GZip`/`GZipMiddleware`, `Conditional`/`ConditionalGetMiddleware` and `Common`/`CommonMiddleware` for gzip negotiation, automatic ETags/304 conditional GETs and trailing-slash/WWW redirects.
- Admin: support page layout overrides via `AdminSite.PageTemplate`/`Templates`, custom routes via `AdminSite.AddRoute`/`RequireStaff`, and editable generic inlines via `GenericInlineFor`/`GenericTabularInlineFor`/`GenericStackedInlineFor`.
- Contenttypes: add embedded `GenericForeignKey` (`Set`/`Get`/`Clear`/`IsSet`) and typed `GenericRelation[T]` (`All`/`Count`/`Add`) for generic relations across registered models.
- Fixtures: add XML and YAML `dumpdata`/`loaddata` formats (`--format=json|xml|yaml`, auto-detection on load) with a dependency-free YAML codec.
- API: add JSON/XML/YAML content negotiation (`?format=`/Accept), XML/YAML request bodies, a browsable HTML API, and a dependency-free `graphql` package with queries, mutations, variables, fragments, directives, HTTP serving and `ModelObject[T]` helpers.
- SQLite: extend FTS5 with `bm25()`, `snippet()`, `highlight()`, column weights and `unicode61`/`ascii`/`porter` tokenizers (`remove_diacritics`, `tokenchars`, `separators`), persisted with the virtual table.
- ORM/forms/API/migrations: support `ForeignKey`/`OneToOne` relations targeting composite primary keys with canonical tuple keys, relation filters, `SelectRelated`/`PrefetchRelated`/`Related`, form/admin choices, API key arrays and migration metadata.
- GIS: add native MySQL spatial columns/functions/value binding, extra SpatiaLite functions (`ST_Transform`, `ST_Union`, `ST_Intersection`, `ST_Envelope`, `ST_Centroid`, `ST_MakeEnvelope`, `ST_Translate`, `ST_Scale`, `ST_NumPoints`, `ST_Dimension`) and PostGIS raster `Resample`/`MapBand`/`OverlayBands` helpers.
- Auth: add SAML Single Logout helpers/handlers, encrypted assertions/NameIDs, SOAP artifact resolution and IdP metadata parsing; add LDAP SASL (`PLAIN`/`EXTERNAL`), paged search, referral chasing, RFC 3062 password modify and schema introspection.
- Production: add the `production` build tag to exclude development-only management commands (`runserver`, `testserver`, `test`, `dbshell`, `shell`) from production binaries; the Docker build now uses it.
- Admin/forms/API bug fixes: return validation errors instead of HTTP 500 for
  unique constraint conflicts, ignore empty extra inline rows on save and
  render usable inline `MAX_NUM_FORMS` defaults, show related labels in
  foreign-key filters, redirect `/admin/login/` back to the admin by default,
  make deleted-object history and revert reachable from the global history,
  and warn when an action runs with no selected rows.
- Admin history: keep bulk-action messages concise per object instead of
  repeating the full selected-ID list in every history entry.
- Admin/auth UI: redesign the built-in admin chrome and login page with a
  responsive Django-inspired layout, sidebar model navigation, breadcrumbs,
  visible filter labels, cards, forms, inline formsets, alerts and a light/dark
  palette while preserving all existing admin features.
- Documentation: publish the English documentation directly under `/en/`
  (`site/en/`) without per-version directories, version landing page, version
  manifest or version banner.

## 3.13.0 - 2026-12-21

- Production readiness: expand GitHub Actions to a PostgreSQL 14-17 matrix
  (pgvector, pg_trgm, hstore, citext, ltree), MariaDB 10.11/11 and MySQL
  8.0/8.4 matrix, PostGIS 14-17 matrix, dedicated S3Mock + MinIO storage,
  SMTP/OIDC/SAML/LDAP, Redis/Memcached cache, TLS production-server smoke,
  accessibility and fuzz jobs. Add `TEST_REQUIRE_SERVICES` so missing
  integration dependencies fail instead of skipping, expand
  `docker-compose.yml` with every dependent service and add
  `tools/integration.sh`/Make targets. Fix MinIO-compatible endpoint URL
  signing (leading slash for presigned URLs), emit table-level MySQL foreign
  keys so `ON DELETE CASCADE` works on MySQL 8, isolate MySQL test tables,
  make `auth`/`admin` install DDL valid on MySQL/MariaDB, honor `Database.DSN`
  and driver-specific `Options` without leaking PostgreSQL startup parameters,
  and cover the production deployment configuration with a local scaffold
  project. The runtime container image now copies application templates and
  static assets and is smoke-tested with migrations, `/healthz`, `/readyz`,
  `/blog/` and login routes in CI.
- Performance: reproducible `tools/bench_http.py` measurement on the 20-post
  SQLite blog (AMD Ryzen 5 3600, Go 1.27.5, `wrk -t4 -c100 -d10s`) recorded
  138,788.55 req/s (0.92 ms avg, 4.31 ms p99, 23.5 MiB idle / 40.0 MiB peak
  RSS) for `/healthz` and 33,396.74 req/s (3.04 ms avg, 8.22 ms p99, 24.8 MiB
  idle / 40.9 MiB peak) for `/blog/`. Ordered SQLite reads stay on the faster
  evaluator while unordered projections/aggregates stream, and pager refreshes
  avoid redundant header reads when the file metadata is unchanged.
- Production validation and fixes: generate migration dependencies on prior
  app leaves (fixing false `showmigrations --graph` branches), make job queue
  DDL and `FOR UPDATE SKIP LOCKED` reservation compatible with MySQL/MariaDB,
  keep SQLite ordered queries on the faster evaluator while retaining
  streaming for unordered projections/aggregates, cache SQLite pager mtime
  checks, and add CSRF JSON/query-token and static path-traversal regression
  tests. Add local full-stack and upgrade/backup-restore exercises, MySQL job
  load tests, expanded CI matrices and production container smoke coverage.
- SQLite/performance: add direct rowid lookup fast paths for primary-key
  UPDATE/DELETE statements and point SELECT streaming plus streaming
  ungrouped COUNT/SUM/AVG/MIN/MAX aggregates and bounded multi-row INSERT
  batches, avoiding full-table scans. On the 5,000-row incremental benchmark
  point SELECT is ~30 µs, UPDATE ~136 µs and INSERT ~490 µs; deletes average
  ~2.8 ms because removing a leaf's last row falls back to the verified full
  rebuild while ordinary row deletes take ~0.5 ms. Make database cache
  increments/adds concurrency-safe (including MySQL deadlock retries and
  VARCHAR cache keys) and add real Redis/Memcached/PostgreSQL/MySQL cache and
  PostgreSQL job-worker load tests plus a CI protocol job covering all local
  protocol containers and shared-cache backends.
- Tests/integrations: add env-gated real protocol integration suites for SMTP
  delivery (Mailpit), S3-compatible upload/download/presigned/multipart
  (S3Mock), OAuth2/OIDC discovery + PKCE login (mock-oauth2-server), SAML 2.0
  SP-initiated login (SimpleSAMLphp) and LDAP search/bind/direct-DN
  authentication (OpenLDAP), with reproducible container commands in the
  testing guide and LDAP fixture data.
- SQLite concurrency/performance: standalone readers now use shared POSIX
  advisory locks while writers keep exclusive locks, so concurrent readers do
  not block each other and readers wait for in-flight write transactions;
  normal writes skip the schema autoindex scan when no repair is needed. Add an
  incremental B-tree write path for common rowid-table row inserts/updates/
  deletes and index updates/splits (with verified fallback for FK/overflow/
  WITHOUT ROWID/bulk shapes), plus streaming evaluation for simple single-table
  SELECT/COUNT queries to avoid materializing every decoded row. Add deep-tree
  integrity, overflow-fallback, streaming and benchmark coverage; on 20k-row
  tables single inserts improve from ~130 ms to ~0.4 ms and single-row
  updates/deletes from ~150 ms to ~14 ms.
- Migrations: add cross-backend PostgreSQL/MySQL tests for implicit
  many-to-many join tables, cascade deletes, uniqueness, unapply and optimizer
  preservation; add explicit-through coverage.
- Scaffold/docs: `startapp` models template documents `foundry.Register[T]()`;
  sync Spanish API/M2M/SQLite guidance and rebuild the checked-in Spanish and
  versioned English documentation sites.
- SQLite engine: fix multi-page index B-tree construction and interior page
  headers so real SQLite clients see valid indexes; represent column `UNIQUE`
  constraints, non-integer primary keys and composite primary keys as explicit
  unique indexes (with primary-key metadata preserved in the schema SQL)
  instead of mismatched autoindexes; refresh schema, page cache, file size and
  header state when another connection commits; and speed up `LIKE` matching
  and index-key comparisons. External processes can now create or update
  tables while an application server keeps running without stale schema/page
  errors.
- Migrations: detect and generate implicit many-to-many join tables
  (`CreateJoinTable`/`DeleteJoinTable`) with foreign keys, cascade deletes,
  composite uniqueness and target indexes; include them in state replay,
  unapply, preview, lint and fake-initial checks.
- Forms/admin: model choice and M2M select widgets now label related rows
  with `String()`, `Meta.NaturalKey` or readable name fields instead of raw Go
  struct formatting.
- Scaffold/CSRF: `startapp` links its migrations package and prints the full
  module import path for `InstalledApps`; generated `.gitignore` and README
  match the project binary and routes; `middleware.CSRF`/`csrf.ProtectWithExempt`
  support exempting stateless bearer-token API paths, documented in the API
  guide.
- Security: `middleware.RateLimit` and `contrib/auth` login/password-reset
  limiters can use a shared `cache.Cache` backend (`RateLimit.Cache`,
  `auth.SetRateLimitCache`) so limits apply across instances; cache failures
  fall back to per-process counters.
- Realtime: `channels.Hub` can connect to a `channels.Broker`;
  `channels.PostgresBroker` bridges rooms across instances with PostgreSQL
  `LISTEN/NOTIFY`. Local delivery stays immediate and broker errors are
  isolated.
- Jobs: add running-job leases (`Queue.Lease`, `DefaultLease`),
  `RecoverStale`, worker heartbeats and compare-and-swap schedule firing so
  crashed workers and duplicate scheduler instances are handled.
- API: add cursor/no pagination, shared-cache throttling, versioned routers
  and `X-API-Version` headers, multipart uploads, nested `ForeignKey`/
  `OneToOne`/M2M writes, M2M serialization and `MaxBodyBytes`.
- Files: add standard-library image resizing/thumbnails (`files.Resize`,
  `files.Thumbnail`, `files.ResizeOptions`), S3 presigned URLs and multipart
  uploads (`S3Storage.PresignedURL`, `UploadMultipart`, automatic multipart
  above `MultipartThreshold`).
- Auth: add social OAuth/OIDC login (`SocialProvider`, `GoogleProvider`,
  `GitHubProvider`, `NewOIDCSocialProvider`, `SocialLoginHandlers`) with signed
  state cookies, PKCE, domain restrictions and optional user creation; add
  email verification tokens, storage, notifier and `VerifyEmailView`; add a
  standard-library LDAP backend (`LDAPBackend`, `LDAPConfig`,
  `RegisterLDAPBackend`) supporting simple bind, subtree search, `ldap://`,
  `ldaps://`, StartTLS and direct-DN binding; and a SAML 2.0 SP subset
  (`BuildSAMLAuthnRequest`, `ParseSAMLResponse`, `SAMLMetadata`,
  `SAMLLoginHandlers`) with XMLDSig/C14N verification, condition/audience/
  InResponseTo validation, replay protection and signed assertion/response
  handler flow.
- ORM/migrations: add multi-table inheritance for embedded concrete parent
  models: child `<parent>_ptr_id` primary-key foreign key (ON DELETE CASCADE),
  automatic parent JOIN for queries/filters/ordering/values, parent+child
  insert/update/delete and bulk queryset update/delete, schema inheritance flags
  and parent-before-child migration autodetection.
- Docs/scope: add `docs/scope_and_exclusions.md` and `docs/concurrency.md`,
  formally documenting multi-table inheritance, native SQLite FTS, SAML and
  GIS raster/SpatiaLite boundaries; add ORM context-cancellation tests.
- Search: add configurable PostgreSQL text-search dictionaries
  (`PostgresRankedConfig`/`PostgresCountConfig`), MySQL full-text helpers,
  native SQLite FTS5 virtual-table support (`CREATE VIRTUAL TABLE ... USING
  fts5`, `MATCH` terms/phrases/prefixes/boolean operators, shadow inverted
  index maintained on writes/deletes and dropped with the table),
  `search.SQLiteRanked`, portable `search.PortableRanked` and `search.Rank`.
- GIS/SQLite: add SpatiaLite BLOB geometry codec (start/end markers, SRID,
  MBR, Point/LineString/Polygon/multi/collections with Z/M/ZM), automatic
  `Geometry.SetDatabaseValue` detections and `GeometryField` SQLite storage,
  plus built-in SQL functions `GeomFromText`/`MakePoint`/`AsText`/`AsEWKT`/
  `ST_SRID`/`ST_GeometryType`/`X`/`Y` and spatial predicates/distance/area/
  length functions wired into ORM spatial lookups on SQLite.
- GIS: add PostGIS raster subset (`db/postgres.Raster`,
  `contrib/gis.RasterField`/`Raster`, 1BB..64BF pixel types, HEXWKB
  encode/decode, SetDatabaseValue/MarshalText, pixel access/mutation,
  geotransform, bounds and band statistics, ModelForm/admin integration and
  SQLite/MySQL TEXT fallback).
- Admin: add CSV import/export helpers (`ExportCSV`, `ImportCSV`,
  `ExportCSVHandler`, `ImportCSVHandler`) with validation, dry-run, update and
  stop-on-error options.
- Docs/process: add `SECURITY.md`, `CONTRIBUTING.md`, `CODE_OF_CONDUCT.md`
  and `docs/versioning.md`; update README status/list, API, services and
  realtime guides.

## Documentation and verification (unreleased)

- Add a versioned English documentation site (`mkdocs.en.yml`, `docs/index.md`,
  `mkdocs_en_hooks.py`, `tools/build_docs_en.py`): builds release directories
  into `site/en/<version>/` with a per-page version banner, version landing
  page, `versions.json`, `/latest/` redirect and preserved historical version
  directories. Both sites are rebuilt by `make docs-build` and GitHub Pages CI.
- Add `docs/audit_and_ecosystem.md` and tests that separate reproducible
  repository evidence from external actions (independent security audit,
  community channels/ecosystem growth) that require maintainer/user action.
- Add `docs_en_test.go` validating the English configuration, navigation pages,
  banners, version metadata and CI/Makefile wiring.

## Documentation (unreleased)

- Rebuild the Spanish documentation with MkDocs and Material for MkDocs:
  Markdown sources live in `docs-es/`, configuration in `mkdocs.yml`, pinned
  dependencies in `requirements-docs.txt`, and the local virtual environment
  lives in `.venv-docs/`. The site now includes built-in Spanish search,
  expanded examples for every guide, explicit files-to-create/modify sections,
  a documentation editing guide and a self-contained offline build.
- GitHub Pages workflow now installs the Python docs environment, builds with
  `mkdocs build --strict` and validates the generated site with Go tests.
- Expand the Spanish documentation with ten reference pages: installation and
  CLI, configuration, migrations, web/routing/middleware, security, i18n and
  time zones, internal architecture, practical recipes, quick reference and
  FAQ/troubleshooting. Add navigation sections, portada cards, cross-links and
  stricter source/site coverage in `site_test.go`; fix outdated examples
  (`form.IsValid`, `views.Redirect`, generator `startapp`, i18n template setup).

## Security fixes (unreleased)

- Security: `csrf.Protect` now reads `csrfmiddlewaretoken` from
  `multipart/form-data` bodies. File-upload forms were previously rejected with
  `403` because only URL-encoded bodies were parsed. `Form.BindStreamingRequest`
  and `FormSet.BindStreamingRequest` fall back to the already parsed multipart
  form when CSRF has consumed the body.
- Security tests: add an end-to-end generated-project exercise covering SQL
  injection in login, public lookups, admin search/filters/ordering, CSRF on
  login and admin mutations, stored/reflected XSS, session tampering and open
  redirects.
- Realtime security: reject cross-origin browser WebSocket handshakes by
  default (`AllowedOrigins`, `CheckOrigin` and `UpgradeWithOptions` provide
  explicit policy), and normalize CR/CRLF in SSE data so payloads cannot inject
  forged fields.
- API security: OpenAPI/API JSON responses use standard HTML-safe escaping and
  `X-Content-Type-Options: nosniff`; add JWT algorithm/issuer/expiry, permission,
  OpenAPI exposure and API filter/ordering security tests.
- API docs: add an optional embedded Swagger UI via
  `Router.SwaggerUIHandler`/`SwaggerUIOptions`. `Enabled` is false by default
  and controls whether the UI and its assets are served; the handler otherwise
  returns 404. Assets are self-hosted and served through the same route with no
  CDN dependency.

## 3.12.0 - 2026-12-15

- Admin form controls: `Options.ShowSave`, `ShowSaveAndContinue`,
  `ShowSaveAndAddAnother`, `ShowDelete` and `ShowClose` toggle the save,
  continue, add-another, delete and cancel controls. `_continue` and
  `_addanother` submissions redirect to the change/add pages on both add and
  change forms.
- Changelist ordering: `Options.DisplayOrderFields` maps virtual
  `DisplayFuncs` columns to model fields for sorting, and `ListDisplay` now
  accepts virtual columns backed by `DisplayFuncs` while `ListRows` skips
  them when querying the ORM.
- Fieldsets: `wide`/`extrapretty` layout CSS plus accessible `tab` groups with
  ARIA tablist/tab/tabpanel markup, keyboard navigation and no external
  dependencies.
- Nested admin inlines: `Inline.Nested` child inlines are validated, rendered
  inside each parent row and saved recursively with atomic rollback on nested
  validation errors.
- Docs, parity audit counts, roadmap, release checklist and admin HTML
  goldens updated.

## 3.11.0 - 2026-12-15

- Admin filters: `ListFilter` now renders typed selects for boolean, choice,
  relation, date-range (`today`, `past7`, `month`, `year`, ISO dates) and
  distinct all-values fields, falling back to text/number/date inputs with a
  `400` response for invalid values. The obsolete date fields-as-text warning
  (`admin.E322`) was removed.
- Custom changelist filters: `Options.CustomFilters` and per-request
  `GetCustomFilters` accept `Filter` definitions with `Field`/`Lookup`,
  `Choices`, `Input` and `TypedHooks.ApplyFilter` for fully typed filtering.
- Admin actions: live `.action-counter` selection status in the changelist and
  per-request `GetActions`/`GetAction` hooks for rendering, confirmation,
  previews and execution.
- Docs/admin guide/parity audit/release checklist updated; admin HTML goldens
  regenerated.

## 3.10.0 - 2026-12-14

- `contrib/gis`: `GeometryField`/`PointField` map to PostGIS `geometry(Point,
  srid)`/`geometry(Geometry, srid)`; WKT/EWKT/EWKB parsing, constructors and
  `SetDatabaseValue` scanning; `srid` model tag.
- Spatial lookups: `within`, `contains`, `intersects`, `disjoint`, `equals`,
  `overlaps`, `touches`, `crosses`, `covers`, `coveredby`, `bbcontains`,
  `bboverlaps`, `distance_lt/lte/gt/gte` and `dwithin` via `orm.Distance`.
- Forms/admin expose geometry fields as text inputs accepting EWKT/WKT/EWKB;
  migrations emit PostGIS column types and SQLite/MySQL fallbacks.
- `docs/gis.md`, contrib/README/roadmap/release checklist updated to 3.10.0.

## 3.9.0 - 2026-12-14

- `contrib/postgres`: `ArrayField`, `HStoreField` and `RangeField` Go values
  (`Array`, `HStore`, `IntRange`, `DateTimeRange`), PostgreSQL encoding and
  scanning, migration SQL types, and `ArrayContains`/`ArrayOverlap`/
  `HStoreContains`/`RangeContains` lookups.
- `contrib/contenttypes`: `django_content_type` model, `Install`, idempotent
  `Sync`, `Get` and `ForModel`.
- `contrib/staticfiles`: `--hashed`/`--manifest` content-addressed copies,
  `staticfiles.json`, `Manifest` loading/URL lookup and `{% static %}`
  integration.
- ORM multi-database routers: `RegisterRouter`, `ReadDatabaseFor`/
  `WriteDatabaseFor`, `Routed`, `CreateRouted`/`SaveRouted`/`DeleteRouted`,
  `CreateOn`/`SaveOn`/`DeleteOn` and `SetDatabaseAlias`.
- Docs/tests, README, roadmap and release checklist updated to 3.9.0.

## 3.8.0 - 2026-12-14

- Generic views: `RedirectView`, `ArchiveIndexView`, `YearArchiveView`,
  `MonthArchiveView`, `DayArchiveView`, `TodayArchiveView` and `DateDetailView`
  with numeric `DateValue` archive entries, `AllowEmpty`/`AllowFuture`, date
  validation and lookup conversion.
- Templates: real `{% load %}` with `Engine.RegisterLibrary`, full and
  `from <library>` imports, per-template scoping for loaded tags/filters and
  parse-time errors for unknown libraries/members.
- DateTime lookups normalize values to the stored UTC layout, fixing archive
  `__lte` comparisons.
- Docs/tests, README, roadmap and release checklist updated to 3.8.0.

## 3.7.0 - 2026-12-14

- Observability: `observability.Exporter` for OTLP/HTTP JSON traces and
  metrics, `middleware.Tracing`/`Metrics` adapters, W3C `traceparent`
  propagation, request counters and latency histograms, buffered retry on
  flush failure.
- Health: `ReadinessHandler` with named dependency checks, JSON results and
  503 on failure; `LivenessHandler`; `web.Adapt` for standard handlers. The blog
  example exposes `/healthz` and `/readyz`.
- Deployment: multi-stage non-root `Dockerfile`, `.dockerignore`, hardened
  systemd unit and env example, Kubernetes namespace/configmap/secret/
  serviceaccount/deployment/service/migrate Job/ingress/HPA/PDB/kustomization.
- New `docs/deployment.md` and `docs/observability.md`; README, roadmap and
  release checklist updated to 3.7.0.

## 3.6.0 - 2026-12-14

- `testcase.WithMySQL`, `WithMySQLAdmin` and `WithMySQLFromEnv` create and drop
  a temporary MySQL/MariaDB database per test, synchronise the schema there and
  clean up automatically.
- Migrations now emit MySQL-compatible DDL: `bigserial`→`BIGINT
  AUTO_INCREMENT`, `timestamptz`→`DATETIME(6)`, `bytea`/`jsonb`/`uuid`
  mappings and `BIGINT`/`INT` serial handling.
- Generic `testcase.Factory[T]` with sequences, defaults, overrides,
  `Build`/`Create`/`CreateMany`, `Reset` and `Set` reflection helper.
- `docs/testcase.md`; CI `mysql`/`mysql8` jobs run `./testcase` with
  `TEST_MYSQL_ADMIN_URL`; Compose root-host access added.
- Version bumped to 3.6.0.

## 3.5.0 - 2026-12-14

- Admin UX: autocomplete is now an accessible combobox/listbox with debounced
  fetch, keyboard navigation, live status, `aria-*` state and labelled remove
  buttons. Hidden inputs and server-side validation are unchanged.
- Changelist filters auto-apply on change with the Apply button as fallback,
  expose `filter-select` metadata, and add a Clear filters link when a search
  or filter is active.
- Layout CSS for the suggestions, selected state and filter controls; admin
  goldens regenerated.
- Docs/admin guide, README, roadmap, release checklist and examples updated to
  3.5.0.

## 3.4.0 - 2026-12-14

- MySQL/MariaDB: TLS transport (`disable`, `prefer`, `require`/`skip-verify`,
  `verify-ca`, `verify-full`, custom `TLSConfig`, DSN `tls=`/`servername=`)
  and `caching_sha2_password` full authentication with RSA public-key
  exchange (PKIX/PKCS#1 PEM, optional configured `PublicKey`, cleartext over
  TLS).
- Real MySQL 8 integration test covering caching_sha2 full auth over plaintext
  RSA and TLS, a MariaDB TLS test, fake-server unit tests for the protocol
  flows, and a dedicated `mysql8` CI job + Compose service.
- Docs updated in `docs/testing.md` and `docs/production.md`.

## 3.3.0 - 2026-12-14

- Migrations: `migrate --fake` and `migrate --fake-initial` with in-memory
  state application, `foundry_migrations` recording and table detection across
  SQLite/PostgreSQL/MySQL.
- Migration runs now acquire a database row lock (`foundry_migration_lock`),
  replace stale locks by TTL and return `ErrLocked` for concurrent runs.
- New `optimizemigration <app> <name> [--check]` command that optimizes a
  single migration in place, keeps a `.bak` backup and reports non-serializable
  operations.
- MySQL/MariaDB recorder uses `BIGINT AUTO_INCREMENT` and `DATETIME(6)`.
- New `docs/migrations.md`; README, roadmap, release checklist and examples
  updated to 3.3.0.

## 3.2.0 - 2026-12-14

- ORM set operations: `QuerySet.Union`, `Intersection` and `Difference` with
  `all` support, compiled to SQL on PostgreSQL/MySQL and evaluated by the
  SQLite engine.
- `QuerySet.None` empty queryset, `Iterator(ctx, chunkSize...)` chunked
  streaming (also preserving the existing `Value()` API) and `SelectForUpdateOf`
  for PostgreSQL table-level locking.
- `QuerySet.Explain(ctx, analyze)` returning database plan rows on PostgreSQL
  and MySQL; SQLite reports `ErrNotSupported`.
- New `docs/orm.md`; README, release checklist, roadmap and examples updated to
  3.2.0.

## 3.1.0 - 2026-12-14

- Contrib apps: `sites` (Site model + current-site middleware), `redirects`
  (model + middleware), `flatpages` (model + view + login redirect) and
  `humanize` template filters.
- Feeds and SEO: `sitemaps` XML/handler and `syndication` RSS 2.0/Atom 1.0
  documents and handlers, with XML escaping.
- Templates: new `{% now %}`, `{% firstof %}`, `{% cycle %}`, `{% widthratio %}`,
  `{% templatetag %}`, `{% ifchanged %}`, `{% filter %}`, `{% lorem %}` and
  `{% regroup %}` tags; new `addslashes`, `center`, `dictsort`, `divisibleby`,
  `escapejs`, `filesizeformat`, `get_digit`, `json_script`, `linebreaks`,
  `linenumbers`, `make_list`, `phone2numeric`, `safeseq`, `slice`, `slugify`,
  `stringformat`, `striptags`, `timesince`, `timeuntil`, HTML truncation,
  `urlize` and `wordwrap` filters.
- New `docs/contrib.md`; views/templates, ecosystem, README and release
  checklist updated to 3.1.0.

## 3.0.0 - 2026-12-14

- **Module path:** published as `github.com/rroblf01/foundry/v3`; all imports,
  examples and scaffolding use the `/v3` suffix. This is the only required
  migration.
- **Removed deprecated APIs:** `orm.InBulk`/`QuerySet.InBulk`/`foundry.InBulk`
  (use `InBulkBy`/`InBulkKeys`) and `sqlite.ErrWithoutRowID`. See
  `docs/migration_2.x_to_3.0.md`.
- Databases: new `db/mysql` backend implementing the MySQL/MariaDB wire
  protocol with `mysql_native_password`, text queries, transactions and a
  blocking connection pool. `EngineMySQL`/`mariadb` settings, `orm`, `checks`,
  `dbshell`, Docker Compose and a CI MariaDB job are wired.
- Realtime: `channels` provides rooms/hub, Server-Sent Events and a
  dependency-free RFC 6455 WebSocket server with JSON envelopes.
- Plugins: `plugins.Registry` with unique plugins, ordered `Init`,
  start/stop lifecycle, middleware, routes and event hooks.
- Ecosystem: `docs/realtime.md`, `docs/plugins.md`, `docs/cookbook.md`,
  `docs/ecosystem.md`, MySQL testing/production notes and updated release
  checklist.
- Version bumped to 3.0.0.

## 2.4.0 - 2026-12-14

- Passwords: Argon2id, scrypt and bcrypt hashers with Django-compatible
  verification, `DefaultAlgorithm`/`SetDefaultAlgorithm` and `NeedsRehash`.
  Argon2id/BLAKE2b/scrypt/Blowfish/bcrypt are vendored under `internal/` with
  the Go Authors' BSD license; no external dependencies were added.
- MFA: RFC 6238 TOTP with SHA1/SHA256/SHA512, configurable digits/period/skew,
  provisioning URLs and RFC 4226/6238 vector tests.
- OAuth2/OIDC: authorization-code flow, PKCE helpers, discovery, JWKS caching,
  RS256 ID-token verification (`iss`/`aud`/`exp`/`nonce`) and UserInfo.
- Authorization: object-permission checker registry and `User.HasObjectPerm`.
- Audit: append-only `audit.Log` table with filters/pagination and mutating
  request middleware.
- Tenancy: request-scoped tenants, header/subdomain resolvers, middleware and
  ORM `Scope`.
- New `docs/security_saas.md` guide and `THIRD_PARTY_NOTICES.md`; README,
  roadmap, release checklist and scaffolding updated to 2.4.0.

## 2.3.0 - 2026-12-14

- Jobs: persistent `jobs.Queue` (SQLite/PostgreSQL), worker with exponential
  retries and max attempts, and periodic schedules (`AddSchedule`,
  `Scheduler`). PostgreSQL uses `FOR UPDATE SKIP LOCKED`.
- Storage: `files.S3Storage` implementing `files.Storage` with in-house AWS
  Signature Version 4, streaming uploads, prefixes, session tokens and
  MinIO-compatible path-style endpoints.
- Email: `email.SendGrid`, `email.Mailgun` and `email.Postmark` backends with
  text/HTML, CC/BCC, Reply-To and attachments.
- Search: portable `search.Filter` plus PostgreSQL `PostgresRanked` and
  `PostgresCount` using `to_tsvector`/`plainto_tsquery`/`ts_rank` with
  schema-validated fields.
- New `docs/services.md` guide; README, roadmap, release checklist and
  scaffolding updated to 2.3.0.

## 2.2.0 - 2026-12-14

- New `api` package: reflection-based `Serializer[T]` reusing `ModelForm`
  validation, `ViewSet[T]` CRUD, `Router` with collection/detail routes,
  pagination (`page`, `page_size`), exact filters, `search`, `ordering`,
  permissions and JSON error envelopes.
- Authentication: HS256 `JWTAuth` (issue/verify with `sub`/`iat`/`exp`/`iss`),
  `StaticTokenAuth`, `RequireAuth` and `PrincipalFromContext` without external
  dependencies.
- OpenAPI 3.0 document and JSON handler generated from registered ViewSets,
  including model schemas, query parameters and `bearerAuth`.
- New `docs/api.md` guide; README, roadmap, release checklist and scaffolding
  updated to 2.2.0.

## 2.1.0 - 2026-12-14

- Generic CRUD views: `CreateView`, `UpdateView`, `DeleteView` and `FormView`
  with model-form binding, 404 handling, redirects and extra context.
- Pagination: `Paginator`, `Page`, `PageFromRequest`, `PaginateSlice` and
  `PaginatedListView` with `page_obj`, `paginator` and `is_paginated` template
  values.
- Templates: `{% static %}`, request context processors
  (`Engine.ContextProcessors`), `Engine.RenderRequest`, custom inline tags
  (`RegisterTag`) and custom filters (`RegisterFilter`) with
  `templates.SafeString` for trusted markup.
- Admin: changelist select-all checkbox and a dependency-free indeterminate
  selection script. Goldens regenerated.
- New `docs/views_and_templates.md` guide; README and scaffolding updated to
  2.1.0.

## 2.0.0 - 2026-12-14

- **Module path:** published as `github.com/rroblf01/foundry/v2`; all imports,
  examples and scaffolding use the `/v2` suffix required by Go modules. This
  is the only breaking change in the release.
- **API freeze:** the 2.x line follows semantic versioning. Deprecated
  `InBulk`/`QuerySet.InBulk`/`foundry.InBulk` and `sqlite.ErrWithoutRowID`
  remain available through 2.x and are scheduled for removal in 3.0.
- Includes everything through 1.1.20: guides and runnable examples,
  deprecation policy, recursive SQLite CTEs (`WITH RECURSIVE`,
  `UNION`/`UNION ALL`), and MultiPolygon/GeometryCollection union in PostGIS.
- `foundry.Version` and the scaffolder default to 2.0.0.

## 1.1.20 - 2026-12-14

- SQLite raw `SELECT`: `WITH RECURSIVE` CTEs, `UNION`/`UNION ALL` between
  selects, column aliases on recursive CTEs, and join/filter/order on the
  recursive result. Recursion is iterative, deduplicates `UNION` rows and
  fails with `ErrNotSupported` after 1,000 iterations.
- Query IR/compiler: `WithRecursive` and `Union`/`UnionAll` round-trip so the
  same select can be compiled for PostgreSQL.
- Tests compare recursive queries against the `sqlite3` CLI oracle (number
  sequences, tree traversal, deduplication and `LIMIT`/`OFFSET`).
- PostGIS union: overlapping `MultiPolygon` and polygon-only
  `GeometryCollection` values are flattened, merged part by part (containment
  and iterative overlap union), and normalised back to `Polygon`/`MultiPolygon`.
  The PostGIS oracle covers both collection kinds.

## 1.1.19 - 2026-12-14

- API freeze preparation: deprecate `orm.InBulk`, `QuerySet.InBulk` and
  `foundry.InBulk` in favor of `InBulkBy`/`InBulkKeys`, and
  `sqlite.ErrWithoutRowID` now that `WITHOUT ROWID` is supported.
- Compatibility tests keep the deprecated `InBulk` forms working and enforce
  their `Deprecated:` documentation; the migration guide and release
  checklist describe the 2.0 freeze policy.

## 1.1.18 - 2026-12-14

- Documentation: admin, customization, production and 1.x→2.0 migration
  guides, linked from README and enforced by `TestRequiredGuidesExist`.
- Examples: `examples/saas` (tenant-scoped admin) and
  `examples/custom-admin` (themed site, masking, dry-run action), both built
  and tested in CI.

## 1.1.17 - 2026-12-14

- Quality: `tools/check_coverage.sh` enforces a 68% floor (configurable via
  `COVERAGE_MIN`) in CI.
- Quality: scheduled `fuzz-nightly` workflow with cached corpus and failure
  artifacts, plus form-binding and decimal-plural fuzzers.
- Quality: benchmark suite for ORM create/filter/aggregate/first, form
  binding, squash optimization and migration graphs; CI runs the smoke set.

## 1.1.16 - 2026-12-14

- i18n: `PluralCategoryDecimal`, `PluralCategoryFloat` and
  `PluralCategoriesFloat` with CLDR n/i/v/w/f/t/e/c operands; the decimal
  fixture covers 4,631 `@decimal` samples across 225 locales.
- Formats: `PercentFormat`, `ScientificFormat`, `CompactFormat` and
  `Ordinal`, CLDR percent placement/precision, compact scale patterns and
  native numbering-system digits for all 664 locale identifiers.

## 1.1.15 - 2026-12-14

- Admin theming: `AdminSite.Theme` palette, `Logo`, `Favicon`, `Language` and
  `Direction` (RTL styles); theme CSS overrides the defaults and custom CSS
  still wins.
- Admin masking: `Options.SensitiveFields` masks changelist/related/read-only
  values, removes sensitive values from history messages and omits them from
  history snapshots; unknown sensitive fields are rejected at registration.

## 1.1.14 - 2026-12-14

- Admin actions: `Action.Preview` dry runs, a confirmation-page preview,
  `_dryrun` handling that never executes or logs, and an explicit error when
  an action has no preview.
- Admin history: `LogEntry.Snapshot` captures pre-change values; per-object
  history adds a permission-checked POST revert for add/change/delete, with
  decoded date/time/bool/integer snapshots and a new revert audit entry.

## 1.1.13 - 2026-12-14

- Admin inlines: `CanDeleteExtra` hides the delete checkbox on extra rows and
  ignores submitted extra-row deletes; `FormSet.SetInitialForms` distinguishes
  existing from extra rows.
- Admin inlines: dynamic `GetExtra`, `GetMinNum`, `GetMaxNum` and `Queryset`
  hooks, plus the typed `InlineQueryset[T]` helper.
- Admin inlines: per-inline `FormfieldForDbField`, `FormfieldForForeignKey`,
  `FormfieldForManyToMany` and `FormfieldForChoiceField` hooks.

## 1.1.12 - 2026-12-14

- Admin: per-request changelist hooks `GetListDisplay`, `GetListFilter`,
  `GetSearchFields`, `GetOrdering` and `GetReadonlyFields`, with static
  fallbacks. Dynamic read-only fields are removed from add/change forms and
  rendered as read-only values; autocomplete and relation filters use the
  dynamic display/search fields.

## 1.1.11 - 2026-12-14

- Forms: `SplitDateTime` renders separate `Name_date`/`Name_time` inputs,
  parses and validates them as one value, and supports initial values.
- Admin: `SplitDateTimeFields` enables the widget per `DateTimeField` on
  add/change forms, with registration validation and an end-to-end save test.

## 1.1.10 - 2026-12-14

- Admin and forms: first-class `TimeField` support. `forms.Time` parses
  `15:04`, `15:04:05` and fractional seconds, renders `type="time"` with
  `step="1"`, maps from ModelForm, and works in admin read-only values and
  `ListEditable` (including save/validation). Removed the obsolete `E329`
  warning and regenerated the check catalog (227 checks).

## 1.1.9 - 2026-12-14

- Shell: assign multiple return values (`a, b := fn()`), with Go-style error
  propagation and `_` targets.
- Shell: TTY line editor with cursor movement, home/end, delete/backspace,
  kill-word/line, persistent history navigation, Tab completion over symbols
  and commands, Ctrl-C/Ctrl-D handling, and a non-TTY fallback.
- Shell: per-line AST step, nesting and configurability via `Options.MaxSteps`.

## 1.1.8 - 2026-12-14

- Migration squash optimizer folds adjacent/undisturbed `RenameModel`,
  `RenameField`, repeated `AlterField` and `AddField`+`AlterField` pairs,
  rename chains and index renames; elidable `RunPython` is removed. A pair is
  only dropped when no intervening operation touches the same model/field.
- New `migrations.BuildGraph` plus `showmigrations --graph [app]`: prints the
  dependency graph without a database, lists leaves and reports missing
  dependencies; cycles and multi-leaf branches are detected.

## 1.1.7 - 2026-12-14

- ORM: positive multi-level foreign-key lookups (`a__b__c__field`) now compile
  to `INNER JOIN`s with reusable aliases instead of nested subqueries.
  `Exclude`, `Q`/`FilterQ` and relation-operator lookups keep the subquery
  path. `Update`/`Delete` use a primary-key subquery (or a resolved `IN` list
  on SQLite) so joined filters remain writable.
- Regression tests compare JOIN and subquery results on SQLite and PostgreSQL;
  the depth benchmark shows ~35x lower latency on a 3-level chain.

## 1.1.6 - 2026-12-14

- PostgreSQL pgvector: `VectorField` schema support, `<->`/`<=>`/`<#>` distance
  expressions, `orm.VectorDistance` and `QuerySet.NearestNeighbors`, plus
  HNSW index creation.
- CI uses the `pgvector/pgvector:pg16` service and enables both `pg_trgm` and
  `vector`; driver and ORM tests cover the three metrics and the index.

## 1.1.5 - 2026-12-14

- PostgreSQL `pg_trgm`: `%`, `%>` and `%>>` lookups, `<->` distance and
  `similarity`/`word_similarity`/`strict_word_similarity` expressions via
  `orm.TrigramSimilar`, `TrigramWordSimilar`, `TrigramStrictWordSimilar`,
  `TrigramDistance`, `Similarity`, `WordSimilarity`, `StrictWordSimilarity`
  and `QuerySet.OrderByExpr`.
- Migration indexes accept `Using` (`gin`, `gist`, ...) and per-column
  `OpClasses`; the PostgreSQL compiler emits `USING gin (col gin_trgm_ops)`.
- CI enables `pg_trgm`; driver, ORM and migration tests cover operators,
  ordering and GIN indexes.

## 1.1.4 - 2026-12-14

- SQLite raw SQL: support `HAVING`, scalar and `IN`/`NOT IN` subqueries,
  non-recursive CTEs (including chained CTEs and column aliases) and derived
  tables in `FROM`/`JOIN`.
- Query IR and PostgreSQL compiler: CTEs and derived tables.
- PostGIS union: add a 100-case randomized oracle against `ST_Union` and
  `ST_SymDifference`, covering partial overlaps of non-convex polygons.

## 1.1.3 - 2026-12-14

- SQLite: execute raw `SELECT` statements (projection, `WHERE`, joins,
  aggregates, `GROUP BY`, `ORDER BY`, `DISTINCT`, parameterised
  `LIMIT`/`OFFSET`) and raw `CREATE INDEX`/`DROP INDEX`.
- PostgreSQL: add `Pool.Stats()` with open/idle/in-use counts and
  acquire/wait metrics.
- Migrations: add dependency-ordered lint with destructive, irreversible and
  backfill rules, exposed as `migrate --lint`.

## 1.1.2 - 2026-12-14

- Audit the Admin 2.0 A2–A5 option surface against the code and record every
  option's status and evidence in `docs/parity_audit.md` (64 options: 44
  implemented, 4 alternative APIs, 3 partial, 13 out of scope).
- Add `TestAdminSurfaceAudit` so the audit stays complete and classified.

## 1.1.1 - 2026-12-14

- Replace the hand-written plural switch with a generated CLDR rule table and
  a small evaluator (`tools/genpluralrules.py`,
  `i18n/zz_plural_rules_cldr.go`).
- Validate plural categories against all 5,715 CLDR `@integer` samples across
  225 locales (`i18n/testdata/cldr_plural_samples.txt`,
  `TestPluralCategoryMatchesCLDRSamples`), fixing Bosnian, Cornish, Manx,
  Northern Sami, Scottish Gaelic, Marathi and other families.

## 1.1.0 - 2026-12-14

- Close the admin check family against the Django 5.2 matrix in
  `docs/admin_parity.md`; add `E345` for unknown `ListFilter` fields and
  `TestAdminParityMatrix` for documentation integrity.
- Generate CLDR currency data for all 664 supported locales, including the
  105 curated locales that previously had no symbol, and require strict
  currency integrity in the locale tests.
- Complete CLDR cardinal plural rules for integer counts: `fil`, `pt-PT`,
  Indic zero/one languages, `hy`, and the `many` category for `fr`, `pt`,
  `es`, `it` and `ca`.
- Document the v1.1.0 closure criteria in `docs/roadmap.md` and the release
  checklist.

## 1.0.40 - 2026-12-13

- Add admin checks `E342`-`E344` for invalid `inputmode`, empty `autocomplete`
  and invalid `dir` values in `FieldOverrides`.

## 1.0.39 - 2026-12-13

- Add admin checks `E339`-`E341` for empty `aria-describedby`/`aria-labelledby`
  and invalid `aria-hidden` values in `FieldOverrides`.

## 1.0.38 - 2026-12-13

- Add admin checks `E336`-`E338` for empty `role` and invalid or positive
  `tabindex` values in `FieldOverrides`.

## 1.0.37 - 2026-12-13

- Add admin checks `E334`/`E335` for whitespace-only `title` and `alt`
  values in `FieldOverrides`.

## 1.0.36 - 2026-12-13

- Add admin checks `E332`/`E333` for whitespace-only `class` and
  `placeholder` values in `FieldOverrides`.

## 1.0.35 - 2026-12-13

- Add admin check `E331` for delete actions without a permission.

## 1.0.34 - 2026-12-13

- Add admin checks `E329`/`E330` for editing `TimeField` in the changelist and
  exact-text searches on numeric fields.
- Add CLDR currency symbols, codes, placement and decimal precision, with
  `formats.CurrencyFormat`.

## 1.0.33 - 2026-12-13

- Add admin checks `E327`/`E328` for exact-text searches on boolean and
  file/image fields.
- Add Indian-style secondary number grouping (3,2) to curated and generated
  locales.

## 1.0.32 - 2026-12-13

- Add admin checks `E325`/`E326` for sorting duration/time and file/image
  fields in `SortableBy`.

## 1.0.31 - 2026-12-13

- Add admin checks `E323`/`E324` for exact-text searches on duration/time and
  date/datetime fields.

## 1.0.30 - 2026-12-13

- Add admin check `E322` for `ListFilter` on date/datetime fields compared as
  text.
- Add a CLDR pattern token validation test across every supported locale.

## 1.0.29 - 2026-12-13

- Add admin check `E321` for `ListFilter` on duration/time fields, which are
  compared as text.

## 1.0.28 - 2026-12-13

- Add admin check `E320` for empty `DisplayLabels` values.
- Add `BindStreamingRequest` to forms/formsets and admin, backed by
  `MultipartReader` and temporary-file `UploadedFile` values.

## 1.0.27 - 2026-12-13

- Add admin check `E319` for inline extra rows combined with a fixed
  `MinNum == MaxNum` row count.

## 1.0.26 - 2026-12-13

- Add admin checks `E317`/`E318` for very large `ListPerPage` and
  `ListMaxShowAll` values.

## 1.0.25 - 2026-12-13

- Add admin checks `E315`/`E316` for add/delete permissions on actions that do
  not log additions/deletions.

## 1.0.24 - 2026-12-13

- Add admin checks `E313`/`E314` for editable inlines gated by a view
  permission and add actions gated by a non-add permission.

## 1.0.23 - 2026-12-13

- Add admin check `E312` for inline permissions that are not `view_` or
  `change_`.

## 1.0.22 - 2026-12-13

- Add admin checks `E310`/`E311` for delete/change actions whose permission
  uses a different prefix.

## 1.0.21 - 2026-12-13

- Add admin checks `E308`/`E309` for sorting JSON/binary and TextField columns
  in `SortableBy`.

## 1.0.20 - 2026-12-13

- Add admin checks `E306`/`E307` for sorting a `DisplayFuncs` column by its
  raw value and sorting a relation by its raw ID.

## 1.0.19 - 2026-12-13

- Add admin checks `E304`/`E305` for `disabled` combined with `required` or
  `readonly` in `FieldOverrides`.

## 1.0.18 - 2026-12-13

- Add admin checks `E302`/`E303` for `id` overrides and empty `aria-label`
  values in `FieldOverrides`.

## 1.0.17 - 2026-12-13

- Add admin checks `E299`-`E301` for `name`, `type` and `value` attributes in
  `FieldOverrides`, which can break form binding or control semantics.

## 1.0.16 - 2026-12-13

- Add admin check `E298` for `Inline.Style` on a non-editable inline, where it
  has no effect.

## 1.0.15 - 2026-12-13

- Add admin checks `E295`/`E296` for SVG data URIs and `srcdoc` attributes in
  `FieldOverrides`.

## 1.0.14 - 2026-12-13

- Add admin check `E294` for raw JSON/binary fields in `ListDisplay` without
  a `DisplayFuncs` renderer.

## 1.0.13 - 2026-12-13

- Add admin checks `E292`/`E293` for dangerous URL schemes and CSS
  `expression()` in `FieldOverrides` attributes.

## 1.0.12 - 2026-12-13

- Add admin check `E291` for `javascript:` values in `FieldOverrides`
  attributes.

## 1.0.11 - 2026-12-13

- Add admin check `E290` for inline event-handler attributes in
  `FieldOverrides`.

## 1.0.10 - 2026-12-13

- Add admin check `E289` for `PrepopulatedFields` sources that are not text
  fields.

## 1.0.9 - 2026-12-13

- Add admin checks `E286`-`E288` for whitespace-only display labels and empty
  or whitespace-containing `FieldOverrides` attribute names.

## 1.0.8 - 2026-12-13

- Add admin checks `E282`-`E285` for whitespace-only fieldset and field
  classes/descriptions.

## 1.0.7 - 2026-12-13

- Add admin checks `E280`/`E281` for an inline listing its parent foreign key
  and an empty custom inline with no model, render function or fields.

## 1.0.6 - 2026-12-13

- Add admin checks `E278`/`E279` for `ReadOnlyFields` outside an explicit
  `Fields` or `Fieldsets` declaration, where they are never rendered.

## 1.0.5 - 2026-12-13

- Add admin checks `E276`/`E277` for plain contains searches on non-text
  fields and `CanDelete` on inlines with a fixed row count.

## 1.0.4 - 2026-12-13

- Add global fixed-window rate limiting middleware and wire it into `serve`
  with `--rate-limit`, `--rate-window` and `--rate-limit-trust-proxy`.
- Add per-request CSP nonces with `{{nonce}}`/`$NONCE` substitution and
  `middleware.CSPNonce`.
- Add `files.StreamToStorage` and `files.StreamMultipart` for direct-to-storage
  uploads without in-memory buffering.

## 1.0.3 - 2026-12-13

- Add admin checks `E274`/`E275` for an unreachable show-all cap and field
  overrides on list-editable columns.

## 1.0.2 - 2026-12-13

- Add admin check `E273` for columns that are both `ListEditable` and
  `DisplayFuncs`, where the changelist editor ignores the display function.

## 1.0.1 - 2026-12-13

- Add admin checks `E269`-`E272` for explicit lookup suffixes in
  `SearchFields` and action/inline permissions that target another model or
  use a non-standard prefix.

## 1.0.0 - 2026-12-13

- Freeze the public API for the documented v1.0.0 scope.
- Ship the complete admin surface, checks catalog, accessibility suite,
  golden HTML tests, negative permission matrix, query budgets and the
  one-million-row benchmark.
- Cover all 657 CLDR locales (540 generated + 117 curated) with an integrity
  test over the committed CLDR locale list.
- Validate the PostGIS union against a PostGIS oracle in CI.
- Document the release gate in `docs/release_checklist.md` and the security
  review in `docs/security_review.md`.

## 3.21.0 - 2027-01-01

Developer experience (reload, debug toolbar, deployable new projects),
passkeys, and fixes for two problems in 3.20.0: relations inside template
filters rendered empty, and `loaddata` dropped unknown fields silently.

### Upgrading from 3.20

- `loaddata` now fails on a field the model does not have.
- With `Debug`, `runserver` rebuilds and restarts on source changes
  (`--noreload` disables it).

### Changes

- CLI: add `createcachetable [--database] [--dry-run] [table ...]` for the database cache backend.

- Add independent admin sites with isolated registries, route namespaces and
  base paths while keeping the package-level default-site API.
- Add admin `ListDisplayLinks`, `EmptyValueDisplay`, `SortableBy` and
  `ActionsOnTop`/`ActionsOnBottom`.
- Add `docs/roadmap.md` with the complete Foundry 1.0 and Admin 2.0 plan.
- Add admin radio widgets, prepopulated fields, SaveAs/SaveOnTop, collapsible
  fieldsets, typed boolean/choice filters and `ListMaxShowAll`.
- Add admin checks for list links, sortable columns, radio fields,
  prepopulated fields and actions.
- Add admin list display labels/callables and horizontal/vertical many-to-many
  filter widgets; expose `forms.Field.ModelOptions`.
- Add inline `Extra`, `MinNum`, `MaxNum`, `CanDelete` and `ShowChangeLink`.
- Add admin search operators (`=`, `^`, `@`) with validation for prefixed
  search fields.
- Add admin permission hooks (`HasView/Add/Change/DeletePermission`) with
  object-level checks, `ActionFunc`/batch sizes and a filterable global history
  view.
- Add secure session/CSRF cookie settings, deploy checks W012/W016 and
  configurable login rate limiting.
- Add typed `RegisterWith` queryset/search hooks, tabular/stacked inline
  helpers and admin label/display helpers.
- Parse and execute `CREATE TABLE ... WITHOUT ROWID` directly, and support
  `ON DELETE SET DEFAULT` foreign-key actions.
- Add admin `ViewOnSite`, response add/change/delete hooks and a custom change
  message hook.
- Add admin success notifications through the messages middleware, with a
  `MessageUser` override hook.
- Add responsive admin theming with CSS variables and automatic dark mode.
- Add dynamic admin hooks: `GetFields`, `GetFieldsets`, `GetForm`,
  `GetInlineInstances` and `GetFormsets`.
- Add `FormfieldForDbField`, `FormfieldForForeignKey`,
  `FormfieldForManyToMany` and `FormfieldForChoiceField` hooks.
- Replay and checkpoint valid SQLite write-ahead logs on open, including
  checksum and salt validation.
- Read and write UTF-16LE/UTF-16BE SQLite databases.
- Serialize SQLite writes across processes with advisory file locks on POSIX.
- Add `middleware.RequestID` and structured `middleware.AccessLog`.
- CI now runs PostgreSQL integration tests, coverage, benchmark smoke tests
  and short fuzzing runs.
- Add SQLite parser and record-decoder fuzz targets.
- Add PostgreSQL binary `COPY ... FROM STDIN` helpers and typed value encoder.
- Add admin checks for inline limits and repeated fieldset fields.
- Support multiple assignment in the interactive shell.
- Reverse `AlterOrderWithRespectTo` during migration unapply.
- Add metrics and panic-recovery middleware.
- Add an admin changelist benchmark and include it in the CI smoke test.
- Improve admin accessibility with column scopes and ARIA labels.
- Add `LogAddition`, `LogChange` and `LogDeletion` admin hooks.
- Add nested JSON lookups (`Data__key__nested`) for SQLite and PostgreSQL.
- Add PostgreSQL `LISTEN`/`NOTIFY` support with a dedicated listener
  connection.
- Add admin checks for repeated list columns, duplicate inlines and unnamed
  actions; raise the changelist benchmark to 10000 rows.
- Add `foundry.HealthHandler` and tracing middleware hooks.
- Add cross-app ordered rollback with `migrate --rollback N`,
  `UnapplySteps` and `UnapplyLast`.
- Add typed many-to-many reverse relations (`RelatedM2M`) and pgvector
  `Vector` text codecs.
- Show permission-aware delete links on admin change pages.
- Add `ShowFullResultCount` with probe pagination and duplicate-option admin
  checks `E146`–`E160`.
- Add an in-process metrics registry with Prometheus text exposition.
- Support SQLite `ON UPDATE` foreign-key actions (`CASCADE`, `SET NULL`,
  `SET DEFAULT`, `RESTRICT`) and preserve them across table rewrites.
- Add typed PostGIS `Geometry` EWKB/SRID values alongside the text fallback.
- Support self-referential SQLite `ON UPDATE` actions by applying cascades to
  the in-memory row set before rewriting the table.
- Validate admin action names with check `admin.E161`.
- Parse PostGIS Point, LineString and Polygon EWKB into structured geometry
  values.
- Add SQLite `VACUUM` (schema/data/index/trigger/view-preserving rebuild) and
  `ANALYZE` with `sqlite_stat1` statistics.
- Add explicit PostgreSQL query cancellation through `Pool.Cancel`.
- Parse PostGIS MultiPoint, MultiLineString, MultiPolygon and
  GeometryCollection EWKB, and add admin checks `E162`/`E163`.
- Expose PostGIS Z/M coordinates and dimension flags on `Geometry`/`Point`.
- Add Pashto, Sindhi and Central Kurdish CLDR format data (104 locales).
- Add an admin skip link, main landmark, focus styling and accessibility
  structure tests.
- Add admin checks `E164`/`E165` for editable/link and read-only/prepopulated
  conflicts, plus `E166`-`E172` for non-editable/relation list editing,
  non-M2M filter widgets and Fields/Fieldsets/Exclude conflicts.
- Expand HTTP-level admin accessibility coverage and document it in
  `docs/testing.md`.
- Add admin checks `E173`-`E179` for prepopulated targets, excluded/read-only
  conflicts, empty search entries and negative inline limits.
- Expose `Geometry.Dimensions` and `Geometry.BoundingBox`.
- Add admin checks `E180`-`E182` for duplicate action labels, empty editable
  inlines and invalid action log kinds, plus `E183`-`E189` for filters,
  date-hierarchy and widget overlaps.
- Expose the PostGIS geometry type code and topological helpers (`IsEmpty`,
  `IsCollection`, `Is3D`, `NumGeometries`, `NumPoints`).
- Add Malagasy, Maori, Samoan and Tongan CLDR format data (108 locales).
- Add admin checks `E190`-`E192` for search prefixes and prepopulated
  source/exclude/read-only conflicts.
- Add PostGIS `Area`, `Length`, `Contains`, `Distance` and `Intersects`
  helpers.
- Add admin checks `E193`-`E196` for prepopulated targets/sources and
  permission codenames.
- Add PostGIS SRID transform (4326/3857), basic intersection and true union
  of overlapping convex polygons.
- Add admin checks `E197`-`E200` for empty fieldsets, repeated prepopulated
  sources and whitespace-only labels, plus `E201`-`E203` for exclude/readonly
  conflicts, malformed searches and empty log messages.
- Improve PostGIS distance to use segment-to-segment geometry.
- Add admin checks `E204`-`E206` for relation search fields, empty
  prepopulated sources and empty targets.
- Reject partial polygon-hole intersections explicitly while returning empty
  for geometries fully inside holes.
- Add admin checks `E207`/`E208` for unknown nested search fields and
  prepopulated relation sources, plus `E210`-`E212` for deep search paths,
  unconfirmed deletes and TextField filters.
- Extend polygon union to simple non-convex polygons with two boundary
  intersections, and clip polygon holes exactly during intersection.
- Add admin checks `E213`-`E216` for readonly/widget conflicts, `E217`-`E220`
  for form/prepopulated and widget overlaps, and four more CLDR locales
  (112 total).
- Union rectangles with more than two boundary intersections via rectilinear
  boundary tracing.
- Add admin checks `E221`/`E222` for M2M filters/searches, `E223`/`E224` for
  relation targets and nested relation search paths, `E225`-`E229` for
  unsupported filter/search fields and excluded widgets, and `E230` for
  searching inside JSON/binary fields.
- Add eight more CLDR locales (124 total) and document the manual browser
  accessibility smoke test.
- Add admin checks `E231`-`E233` for nested JSON/binary search paths, unique
  fields in the changelist and editable `DateHierarchy` fields.
- Add admin checks `E234`-`E236` for label/function keys and `ListSelectRelated`
  entries outside `ListDisplay`, plus `E237`-`E239` for unmatched
  `FieldOverrides` keys and negative page sizes.
- Add admin checks `E240`-`E242` for empty, unknown and many-to-many
  `Ordering` entries, plus `E243`-`E245` for sortable callables and
  whitespace-only fieldset names/fields.
- Add admin checks `E246`-`E248` for invalid inline styles, change links
  without a target admin and delete checkboxes on read-only inlines.
- Add admin checks `E249`-`E251` for unresolved `ListDisplay` columns, bulk
  actions that log additions and extra rows on read-only inlines.
- Support self-tangent rings, multiple shared vertices and holes partially
  covered by the other polygon in the PostGIS union, and validate the union
  against a PostGIS oracle in CI.
- Add a one-million-row changelist benchmark, a two-query changelist budget
  test, table-driven negative permission tests and golden HTML tests for the
  admin views.
- Fix delete/history object display to use `String()` or a stable label instead
  of printing the raw Go struct with pointers.
- Add `docs/release_checklist.md` and a committed CLDR locale list that proves
  all 657 CLDR locales have complete date data (540 generated + 117 curated).
- Add `docs/admin_checks.md`, a complete catalog of the `admin.E*` checks kept
  in sync by `TestAdminCheckCatalog`, with `tools/genadminchecks.py` to
  regenerate it.
- Add admin checks `E252`-`E256` for whitespace-only display labels, a
  show-all cap below the page size, and inline row limits on read-only inlines.
- Add admin checks `E257`/`E258` for text search operators on non-text fields
  and change links on custom inlines without a model.
- Add admin checks `E259`-`E263` for nil display functions, empty field
  overrides, repeated inline fields and overrides on read-only or excluded
  fields.
- Add admin checks `E264`/`E265` for M2M changelist columns and links without
  a `DisplayFuncs` renderer.
- Add admin checks `E266`-`E268` for `editable=false` fields and file/image
  fields in `ListEditable` or `ListFilter`.
- Add admin checks `E269`/`E270` for explicit lookup suffixes in
  `SearchFields` and inline permissions that target another model.
- Add admin checks `E271`/`E272` for action permissions that target another
  model or use a non-standard prefix.
- Generate CLDR date, time, number, month and weekday data for every locale
  with date data (664 locale identifiers in total), preserving the curated
  Django-parity entries.
- Add a Playwright + axe accessibility smoke suite in `tools/a11y` and run it
  in CI against the blog example.
- Move the admin skip link before the header, keep the messages list semantic
  under a `role="status"` wrapper and give filter controls accessible names.
- Add the `installadmin` management command and document it in the example
  quick start.
- Generalise PostGIS polygon union to non-rectilinear outlines with an
  arbitrary number of boundary crossings by stitching outside boundary arcs.
- Support holes in the general union: untouched holes are preserved, covered
  holes are filled, and shared edges or single touching vertices are merged
  without spurious seams.
- Split union boundaries at vertices lying on the other polygon's edges, so
  partial collinear overlaps and real T-junction crossings produce the correct
  outline.

## 0.2.0 - 2026-12-12

- Add cache-store session invalidation through a generation counter.
- Verify SQLite unique and unique_together constraints are enforced by real
  indexes for migration-created tables.
- Add `migrate --plan/--unapply`, `showmigrations --plan` and
  `makemigrations --check`; unapply reverses schema and data operations using
  state snapshots.
- Add RunPython `Backward`, `Hints` and `Elidable`, `Noop`,
  `RunSQL.ReverseSQL`, squash optimization and `makemigrations --no-optimize`.
- Add cache namespaces, tag invalidation, key warnings and native atomic
  memcached/redis counters.
- Add `check --deploy`, `sqlsequencereset`, `remove_stale_contenttypes` and
  `testserver`.
- Add `orm.InBulkBy` for any comparable single-column primary key.
- Add `postgres.Config.TypeDecoders` and load the full `pg_type` catalog.
- Add `Makefile` and `docs/testing.md` with the reproducible release matrix.
- Cover PostgreSQL enum/custom types through text fallback, scope-close FTS and
  mark the documented core parity audit complete.
- Resolve PostgreSQL extension type OIDs at connection time and support
  hstore, citext and ltree values and hstore arrays.
- Add `makemigrations --run-python` stubs and reject partially applied
  squashed migrations instead of rerunning their operations.
- Add migration conflict detection for multiple unreconciled leaves and formal
  closure of FTS as out of scope for the core SQLite B-tree engine.
- Complete SQLite `AlterField` metadata updates for type, nullability and
  defaults while preserving existing column constraints; cover SQLite and
  PostgreSQL.
- Add migration dependency ordering with missing-dependency/cycle detection and
  per-migration atomic controls; SQLite rollbacks now refresh the schema cache.
- Preserve external-schema CHECK/UNIQUE constraints, defaults, foreign keys,
  references, COLLATE clauses, generated columns and WITHOUT ROWID clauses
  during SQLite table rewrites.
- Validate SQLite window-function SQL against the sqlite3 oracle and add
  `NULLS FIRST`/`NULLS LAST` ordering.
- Add PostgreSQL `COPY FROM STDIN`/`COPY TO STDOUT` with transaction support.
- Add a per-connection PostgreSQL prepared-statement cache.
- Add PostgreSQL core type coverage for arrays, networks, UUID, date/time,
  JSON and bytea.
- Add SQLite `WITHOUT ROWID` primary-table reads/rewrites and secondary-index
  maintenance.
- Add portable math SQL functions and runtime CLDR locale registration,
  completing the documented Phase 5 portable scope.
- Add `FILTER (WHERE ...)` support on window aggregates and the ordered-set
  `MODE` aggregate with SQLite/PostgreSQL tests.
- Add aggregate `FILTER (WHERE ...)` support through `Agg.Where`, with
  SQLite/PostgreSQL tests.
- Add `GroupByRollup`, `GroupByCube` and `GroupByGroupingSets` with SQLite and
  PostgreSQL tests.
- Add ordered-set percentile aggregates (`PERCENTILE_CONT`, `PERCENTILE_DISC`)
  with SQLite and PostgreSQL tests.
- Add numeric `RANGE` window frame offsets with SQLite/PostgreSQL tests.
- Add interval date arithmetic (`DateAdd`/`DateSub`) and `GROUPS`/`EXCLUDE`
  window frames with SQLite/PostgreSQL tests.
- Add boolean/bit aggregates (`BOOL_AND`, `BOOL_OR`, `EVERY`, `BIT_AND`,
  `BIT_OR`) and decade/century/millennium/timezone date parts and truncation
  with SQLite/PostgreSQL tests.
- Add `LEFT`/`RIGHT`, `REPEAT`, `STRPOS`, `ASCII`, `CHR`, `CONCAT_WS`,
  `SPLIT_PART`, `TRANSLATE`, `MD5`, `DATE_PART`, `DATE_TRUNC` and `ROWS`/`RANGE`
  window frames with SQLite/PostgreSQL tests.
- Add statistical aggregates (`STDDEV*`, `VARIANCE`, `VAR_*`), `LAG`/`LEAD`
  default values, an `Extract` expression and epoch/millisecond/microsecond
  date parts with SQLite/PostgreSQL tests.
- Add scalar SQL functions (string, numeric, null/comparison helpers), extended
  window functions (NTILE, FIRST_VALUE, LAST_VALUE, NTH_VALUE, CUME_DIST,
  PERCENT_RANK) and quarter/week date truncation with SQLite/PostgreSQL tests.
- Add a production `serve` command with TLS certificate/key flags, TLS 1.2
  minimum, configurable timeouts, graceful shutdown and static-file serving
  independent of debug mode.
- Add CLDR plural-category metadata with per-locale rules and gettext ordering,
  and expand localized date/time/number format data to 101 locales, including
  Cornish, Manx, Tigrinya, Oromo, Shona, Ganda, Akan and Ewe alongside the
  earlier locale additions.
- Complete streaming middleware coverage: preserve `http.Hijacker`,
  `http.Pusher` and `io.ReaderFrom` through router/session wrappers, and treat
  protocol upgrades as streaming.
- Add `UserModelAdapter` and `RegisterUserModel` so authentication, managers,
  password reset, sessions, commands and permission assignment can use a
  project-defined user model and table.
- Add streaming-aware middleware: SSE/`text/event-stream` requests bypass
  response buffering, preserve `http.Flusher`, save session cookies before the
  first streamed write and skip response caching.
- Make password-reset pages and emails overridable and localizable through
  i18n catalogs, including titles, labels, validation messages, subjects and
  bodies.
- Add `AllowAllUsersModelBackend`, `RemoteUserBackend` and
  `AllowAllUsersRemoteUserBackend`, plus unusable-password helpers for
  users created from trusted headers.
- Add middleware `process_view` hooks with route/handler metadata and
  short-circuit responses, plus reverse-order template-response hooks that
  can change template name, context, status and headers before rendering.
- Add locale-aware email templates with `{% trans %}`/`{% translate %}` tags
  and `trans`/`translate` template filters driven by the request context.
- Add queue-backed async email delivery with configurable workers/queue size,
  `Flush`, draining `Close`, cancellation and delivery-error collection.
- Localize form and formset validation messages through i18n catalogs, with a
  replaceable `forms.Translate` hook and context propagation in formsets.
- Add signal-triggered auth permission synchronization: model post-save
  signals now carry context/alias/connection metadata and auth connects them
  to idempotent content-type and permission creation.
- Add form field `disabled` semantics: ignore submitted values, clean and
  render initial values, bypass required validation and emit the disabled
  attribute.
- Add email `Reply-To` and generated/custom `Message-ID` headers, plus strict
  custom-header name/value validation with RFC 2047 encoding.
- Add per-field file upload validation (`upload_to`, extensions, max size and
  image dimensions) and email attachments, `fail_silently`, and SMTP batch
  delivery over one connection.
- Add password-reset rate limiting with configurable limit/window and
  UTC `last_login` updates through `User.UpdateLastLogin` on successful
  authentication only.
- Add auth HTTP group/permission management: list/create/edit groups,
  permission listing and user group/direct-permission assignment with
  codename checks.
- Add `UserManager` normalization/lookup/creation helpers and
  `UserLoggedIn`, `UserLoggedOut` and `UserLoginFailed` auth signals.
- Add `foundry.auth.EmailBackend` for email/password authentication and
  automatic content-type plus add/change/delete/view permission creation via
  `SyncPermissions`/`auth.Install`.
- Add admin field overrides/palettes and `AdminSite` labels with i18n-backed
  localization for the main admin chrome.
- Add admin bulk-action confirmation pages, optional action permissions and
  require `delete_<model>` plus confirmation for `delete_selected`.
- Add configurable `AdminSite` title, header, index title, ordering, CSS/JS and
  register/unregister helpers.
- Add a permission-aware recent-actions dashboard backed by `LogEntry`, with
  object links, actors, actions and change messages.
- Add admin inline permissions and `CustomInline` rendering/saving hooks, plus
  field-value diffs in change history messages.
- Complete Phase 1.3 query features: regex/iregex and date-part lookups,
  iterators, composite-key `InBulkKeys`, reverse relation helpers, nested
  `select_related` and M2M through models.
- Add window expressions (`ROW_NUMBER`, `RANK`, `DENSE_RANK`, `LAG`/`LEAD`,
  partitioned aggregates) and date `Trunc`, with SQLite evaluation and
  PostgreSQL compilation/tests.
- Add scalar ORM expressions: correlated `Subquery`/`OuterRef`, `Case`/`When`,
  `Cast`, `Coalesce`, general `Func` and `AnnotateExpressions`, with SQLite IR
  execution and PostgreSQL SQL compilation/tests.
- Add `orm.Manager[T]` for custom managers and model lifecycle hooks
  (`BeforeSave`, `AfterSave`, `BeforeDelete`, `AfterDelete`) plus model
  `Validate` integration in `orm.Validate`.
- Add abstract field inheritance via embedded structs and proxy models through
  `Meta.ProxyOf`, sharing the base table without creating a new one.
- Add `FilePathField` and `Meta.Managed`/`Meta.DbTablespace`; unmanaged models
  propagate through schema/migrations without creating database tables.
- Add `Meta.constraints` (check/unique), `GetLatestBy`,
  `Permissions`/`DefaultPermissions` and `OrderWithRespectTo`, propagated to
  schema and migration autodetection. Constraints are enforced on PostgreSQL
  and preserved on SQLite; `Latest`/`Earliest` use `GetLatestBy` by default.
- Add model field choices/`GetChoices`, `verbose_name`, `help_text`,
  `editable`, `db_index`, `db_default`, `unique_for_date/month/year` and
  `Meta.Validators`; ModelForm renders the metadata and enforces validators and
  unique-for rules.
- Load `.mo`/`.po` catalogs automatically from `LocalePaths` during startup and
  lazily on first translation, preferring compiled `.mo` files.
- Pass the `ListEditable` field list to `Options.Form` so custom admin forms
  also drive changelist editing.
- Preserve PO headers, comments, flags, fuzzy state and obsolete `#~`
  entries through loading, writing and makemessages merging; fuzzy entries
  stay out of compiled MO catalogs.
- Add widget `Media` bundles and custom field validators to forms.
- Add custom admin forms through `Options.Form` and `admin.NewForm`, allowing
  custom rendering and validation around the standard model form.
- Add `DurationField`, `GenericIPAddressField` and `IPAddressField` model/form
  fields, plus form HTML attributes (`Attrs`) and `HasChanged`/`Changed`.
- Add locale-aware plural selection for common gettext plural families
  (English/French, Russian/Polish/Czech, Arabic, Latvian and Lithuanian).
- Add management commands `changepassword`, `clearsessions`, `test`,
  `dbshell` and SQLite `inspectdb`, including password validation/session
  invalidation and generated model tags.
- Add ORM `SelectForUpdate` with PostgreSQL `NOWAIT`/`SKIP LOCKED` (SQLite
  no-op), `Defer`, and truncated `Dates`/`Datetimes`, with PostgreSQL lock
  integration tests.
- Add memcached (text protocol) and redis (RESP2) cache backends with
  `CacheServers`, expiration, bulk operations, `Touch`, `Incr`/`Decr` and
  `Clear`, tested against in-process protocol servers.
- Add `makemessages` extraction for `{% trans %}`/`{% blocktrans %}` templates
  and literal `i18n.Gettext`/`GettextContext`/`NGettext` calls, merging
  existing translations and writing canonical PO catalogs.
- Add GNU `.mo` catalog reading/writing, `Bundle.LoadMO`, `LocalePaths` and the
  `compilemessages` command with locale/exclude/verbosity options and gettext
  interoperability tests.
- Add `web.Hooks` (aliased as `foundry.Hooks`) with Django-style request,
  response and exception hooks. Responses are buffered so status, headers and
  body can be modified; short-circuits and handled panics are supported.
- Add admin `AutocompleteFields` for FK and M2M relations with a JSON search
  endpoint, related-admin `SearchFields` validation, hidden inputs for normal
  form validation and selected-label rendering. Unbound forms no longer
  validate or display required-field errors.
- Add admin `RawIdFields`: foreign keys render as numeric text inputs while
  keeping model-choice validation, and forms expose custom field widgets.
- Add pluggable authentication backends: registered factories, ordered
  `AuthenticationBackends` configuration or `SetBackends`, request-aware
  credentials, customizable `GetUser` restoration, session storage of the
  accepting backend and the default `ModelBackend`.
- Add admin `DateHierarchy`: year/month/day changelist navigation with
  localized month names, search/filter/order preservation and validation of
  malformed or impossible dates.
- Fix SQLite schema B-trees that span multiple pages: child pages now use the
  standard layout and the root keeps the 100-byte database header, preventing
  lost or duplicated rows after `sqlite_master` grows past one page.
- Add admin `ListSelectRelated`: foreign-key changelist columns display the
  related object's natural key or name label, loaded with one batched query per
  relation. Validate relation-only, non-nested fields at registration and via
  system checks.
- Add admin `ListEditable`: edit changelist rows in place with text, number and
  boolean widgets, validate every row, preserve submitted values on errors,
  save transactionally and record per-row change logs. Validate membership in
  `ListDisplay`, first-column exclusion, editable types and system checks.
- Add admin `Fields`, `Exclude` and `ReadOnlyFields`: control form field order
  and selection, remove fields entirely, and render text-only values (alone or
  inside fieldsets). Unselected fields are excluded from the model form and
  validated by registration and system checks.
- Add admin `Fieldsets`/`Fieldset`/`Field` support with named groups, CSS
  classes, descriptions, per-field classes and read-only values. Fields not
  listed in a fieldset are excluded from the model form. Add
  `forms.Form.FieldDiv`/`FieldDivWith` for rendering individual rows.
- Add `timezone` utilities (activation, context locations, `Now`,
  `Localtime`, `TemplateLocaltime`, `USE_TZ` conversion) and `formats` with
  localized date/time/number formatting for en, en-gb, es, fr and de.
  Template `date`/`time` filters now localize and a `localtime` filter was
  added.
- Add `sessions.NewCacheStore` for cache-backed sessions with JSON payloads,
  prefixes and configurable max age, plus cache middleware (`CacheMiddleware`,
  `PageCache`) that caches successful GET/HEAD responses while skipping
  cookies, private/no-store/no-cache and `Vary: Cookie` responses.
- Add password change views and URLs with current-password verification,
  configured validators, redirect to a success page and rotation of the
  current session auth hash while invalidating other sessions.
- Add `testcase` helpers for Django-style tests: temporary SQLite databases or
  isolated PostgreSQL schemas, automatic schema creation from registered
  models, fixture loading, schema/migration options and a transaction
  rollback helper. Add `orm.WithDatabase` to bind a connection to a context.
- Store a password-derived auth hash in sessions and invalidate existing
  sessions when the password changes or is reset; add
  `DBStore.DeleteUserSessions` with SQLite/PostgreSQL coverage.
- Add `Incr`/`Decr` across every cache backend, preserving existing timeouts
  and creating missing keys with the increment/decrement value.
- Add gettext-style `i18n`: PO catalog parsing, contexts, plural
  translations, fallback bundles, locale negotiation middleware and
  context-aware helpers.
- Add configurable security middleware: HSTS (including subdomains/preload),
  SSL redirects with exemptions/status/query preservation, nosniff,
  X-Frame-Options, Referrer-Policy and Content-Security-Policy, plus settings.
- Add file-based and database cache backends with expiration, bulk operations,
  `Touch`, `Clear`, settings location/table and SQLite/PostgreSQL tests.
- Add `makemigrations --empty`, `--merge` and `--squash`, generated dependency
  lists and `RegisterReplacing` so squashed migrations hide replaced ones and
  are skipped/recorded when their replacements were already applied.
- Add `AlterOrderWithRespectTo`, creating `_order`, its unique
  `(parent, _order)` constraint and migration state, with PostgreSQL/SQLite
  execution.
- Load existing rows into `InlineFormSet`, render hidden IDs, update them in
  place, preserve nested initial rows and delete marked children.
- Add `InlineFormSet` with parent foreign-key assignment, nested inline
  formsets, recursive binding/validation/rendering and child-before-grandchild
  saving.
- Load initial many-to-many selections in `ModelForm` and admin edit forms
  via `SetInitialModel`, so saving unchanged relations preserves them.
- Integrate `ModelChoiceField` with ModelForm ForeignKey/OneToOne fields,
  assign selected relations on save, include many-to-many fields and add
  `SaveM2M` with replace semantics.
- Add `ModelChoiceField` and `ModelMultipleChoiceField` with ORM queryset
  binding, required/invalid validation, model objects in cleaned data,
  rendering and custom choice labels.
- Add `AddIndex`, `RemoveIndex`, `RenameIndex`, `AlterModelTable`,
  `AlterModelOptions` and `SeparateDatabaseAndState` migration operations with
  state replay and PostgreSQL/SQLite execution.
- Add `RunPython` migrations that execute inside the migration transaction
  via `orm.WithTx`.
- Add `AddConstraint`/`RemoveConstraint` with `CheckConstraint` and
  `UniqueConstraint`, including SQLite CHECK preservation and PostgreSQL
  constraint DDL.
- Repair external SQLite `UNIQUE` constraints by creating explicit unique
  indexes and removing stale autoindexes for rowid tables.
- Make integer `AlterPrimaryKey` changes safe: materialize old rowid values and
  rekey rows when the new integer key becomes the rowid alias.
- Add `docs/parity_audit.md`, a concrete inventory of implemented and missing
  Django-core features.
- Preserve SQLite `UNIQUE` column and table constraints as real unique
  indexes when creating or rewriting tables; rename/drop maintain the indexes.
- Add natural keys to fixtures: `Meta.NaturalKey`, `--natural-foreign`,
  `--natural-primary`, and natural-key resolution in `loaddata`.
- Reset PostgreSQL sequences after fixture loading explicit primary keys.
- `loaddata` now updates existing primary keys instead of failing on reload.
- Record bulk admin actions in `LogEntry`: one entry per affected object with
  actor, action, selected IDs and transactional rollback if logging fails.
  Custom actions can set `LogAction` and `LogMessage`.
- Add the `AlterPrimaryKey` migration operation for PostgreSQL and SQLite,
  including autodetection and code generation.
- Preserve SQLite `NOT NULL`, `UNIQUE` and `DEFAULT` clauses when rewriting
  tables, and apply stored column defaults to omitted `INSERT` columns.
- Add JSON `dumpdata`/`loaddata`: model labels, primary keys, foreign keys,
  many-to-many values, app/model filters, dependency ordering and transactional
  restoration. Add runtime `orm.CreateAny`/`Ops.NewModel` support.
- Add `contrib/staticfiles` with filesystem and app-directory finders,
  `STATICFILES_DIRS`/`StaticRoot` collection, clear/dry-run/ignore options,
  first-finder collision handling and the `collectstatic` command.
- Add the `checks` package and wire `foundry check`: configuration, model,
  field and admin checks with levels, hints, tags and error-aware exit codes.
- Add the `testclient` package: in-process HTTP client with cookie jar,
  redirect following, form/JSON helpers, automatic CSRF token acquisition,
  session login/logout and response JSON/redirect helpers.
- Add the `cache` package: an in-memory backend with versioned/prefix keys,
  per-entry expiration, `Get`/`Set`/`Add`/`Delete`, bulk get/set/delete,
  `Touch`, `Has`, `GetOrSet`, deep-copied values and settings integration.
- Add admin change history: `LogEntry`, automatic add/change/delete records
  with actor and changed fields, a per-object history view and an `Install`
  helper for the history table.
- Add editable admin inlines with `EditableInlineFor`: create, update and
  delete related rows from the parent page, transactional parent+inline saves,
  inline validation errors, hidden primary keys and parent ownership checks.
- Extend `ModelFormSet` with `Prepare` and `SaveWithObjects` for updating
  existing rows and setting inline foreign keys.
- Add `FileField` and `ImageField` model fields, the `files` package with
  filesystem and in-memory storage, uploaded-file handling and image
  validation.
- Add multipart form binding, file widgets/enctype, and ModelForm file saving.
- Add formsets with management-form validation, add/delete support, prefixes
  and multipart/file binding; admin forms now accept multipart uploads.
- Add the `email` package: RFC 5322 encoding with multipart text/HTML,
  console, SMTP (STARTTLS/implicit TLS/PLAIN auth) and in-memory backends, and
  templated sending through Foundry's template engine.
- Wire password reset to email: `SendPasswordResetEmail` is the default
  `PasswordResetNotifier`, and email settings live in `conf.Settings`.
- Add Django-style password validators (`MinimumLength`, `CommonPassword`,
  `NumericPassword`, `UserAttributeSimilarity`), `ValidatePassword`,
  `SetPasswordValidated` and `CreateUserValidated`.
- Add signed, expiring password reset tokens plus request/confirm/complete
  views and `auth.URLs()`. `PasswordResetNotifier` is the hook for delivering
  the reset link until the email package lands.
- Add `AlterUniqueTogether` migrations: drop/add PostgreSQL `UNIQUE`
  constraints and create/drop enforcement indexes on SQLite, with
  autodetection and code generation.
- Update `AlterField` to add, change or remove foreign keys and `unique`
  constraints on PostgreSQL, and to rewrite `REFERENCES` and unique indexes on
  SQLite. `AddField` can now create a column with a foreign key.
- Fix SQLite column parsing so declared types no longer absorb constraints such
  as `REFERENCES`, which broke table rewrites after an `AlterField`.
- Add custom single-column primary keys (`primary_key` tag) and composite
  primary keys (`Meta.PrimaryKey`), with tuple identity for save/update/delete,
  refresh, unique enforcement, migration state, code generation and `PRIMARY
  KEY (...)` DDL on PostgreSQL and SQLite.
- Allow foreign keys to reference non-integer primary keys through `FK.Key`,
  resolving the referenced column type from the target model when generating
  migrations.
- Validate and cascade SQLite foreign keys by value rather than rowid, so string
  keys and self-referential rows work; preserve table-level primary keys across
  SQLite `ALTER TABLE` rewrites.
- Enforce `unique` fields and `Meta.UniqueTogether` in the ORM on both backends.
- Carry `unique_together` through migration state, code generation and DDL.
- Detect duplicate unique values inside bulk inserts.
- Add `Meta.Indexes` and `Field.index` metadata, `CreateIndex`/`DeleteIndex`
  migration operations, autodetection, code generation and PostgreSQL DDL.
- Add Django-style model signals (`pre_save`, `post_save`, `pre_delete`,
  `post_delete`, `m2m_changed`) with connect/disconnect and error propagation.
- Preserve `REFERENCES` clauses in SQLite schemas and enforce `ON DELETE
  CASCADE`, `SET NULL` and `RESTRICT`/`NO ACTION` in the engine.
- Implement native SQLite index B-trees: leaf/interior pages, overflow payloads,
  key ordering, unique checks, automatic rebuild after table writes and
  `DropIndex` with page freeing.
- Add `get_or_create`, `update_or_create`, `in_bulk`, `bulk_update`, `latest`
  and `earliest` to querysets, with package-level helpers.

## v0.1.0 — 2026-12-10

First public release. Foundry is a Django-inspired web framework for Go with no
third-party dependencies.

### Included

- **Core**: settings, application registry, management commands (`check`, `help`,
  `version`, `runserver`, `shell`, migrations, `createsuperuser`).
- **PostgreSQL**: wire protocol v3, SCRAM-SHA-256/MD5/cleartext auth, TLS, pooling,
  transactions, savepoints and context cancellation.
- **SQLite**: native reader and writer (pager, B-tree, records, overflow, rollback
  journal, freelist, table rewrites) plus an IR-based SELECT executor.
- **ORM**: declarative models from struct tags, querysets, lookups, Q/F, foreign
  keys, one-to-one, many-to-many, SelectRelated/PrefetchRelated, aggregates,
  annotations, bulk create, raw SQL, validations and transactions.
- **Migrations**: operation IR, autodetector, Go code generation, transactional
  executor, `foundry_migrations` recorder and management commands.
- **Templates**: Django syntax, inheritance, blocks, filters, autoescape, includes,
  `{% url %}` and `{% csrf_token %}`.
- **HTTP**: requests with path parameters, converters, named routes and reverse,
  views, shortcuts, generic views, debug error pages, static files and middlewares.
- **Forms**: fields, validation, rendering, ModelForm, CSRF, database and signed
  cookie sessions, and flash messages.
- **Auth**: users, groups, permissions, Django-format PBKDF2 hashes, login/logout,
  `createsuperuser`, `LoginRequired` and `PermissionRequired`.
- **Admin**: dashboard, searchable/filterable/paginated changelists, CRUD forms,
  read-only inlines, bulk actions and per-model permissions.
- **Scaffolding**: `startproject`/`startapp`, generated blog project, tutorial and
  benchmarks.

### Known limitations

- Read-only admin inlines, no change history or date hierarchy.
- SQLite `CREATE INDEX` and `WITHOUT ROWID` are not supported yet.
- The shell implements a Go subset and a plain line editor.
- No file/image fields, formsets or i18n yet.
- Single-writer SQLite engine (no POSIX file locking).
