# Foundry roadmap

This document records Foundry's roadmap, completed milestones and release
criteria. Earlier sections preserve the original `v1.0.0` plan; the status
summary below tracks the current release line (`v3.21.0`).

## Status (v3.21.0)

The documented core scope, the v1.0.0 release checklist and the v1.1.0
closure criteria below are complete.

- v3.21 adds a reloading `runserver`, a debug toolbar, passkeys, Docker files for new projects and reverse relations in templates, and fixes `loaddata` silently dropping unknown fields.
- v3.20 closes the main Django parity gaps across the ORM, admin, forms, templates, routing and auth, adds custom management commands and `foundry.NewHandler`, speeds up SQLite reads and hardens security defaults.
- v3.19 adds template fragment caching, keyset cursor pagination, request-scoped ORM DataLoader, automatic cgroup memory limits, per-user session version revocation and online migration helpers (`CONCURRENTLY` indexes, lock/statement timeouts, batched backfill).
- v3.18 closes the F1–F10 performance backlog: compiled templates, lazy CSRF/cacheable pages, shared request state, cached scan plans/batching, tiered/byte-bounded cache, PgBouncer/pool backpressure/read replicas, distributed presence/SSE replay/singleton leases/graceful drain, query observer/slow-query/N+1 metrics and allocation-regression benchmarks.
- v3.17 adds a pooled Redis RESP2 client (ACL/TLS/DB, pipelining, Pub/Sub, Lua scripts, stats), atomic shared cache rate-limit windows, scoped Redis cache clearing, `channels.RedisBroker` and distributed locks.
- v3.16 completes the PostgreSQL/ORM/HTTP performance pass: binary results, pipelined batches, shared type catalog, copy-on-write queries, streaming `ForEach`, window pagination, parallel/batched prefetch, bounded gzip pools, cache singleflight, lazy cookie sessions, precompressed static assets, retry helpers and diagnostics dashboards.
- v3.15.1 fixes the PostgreSQL connection-pool deadline race when a request context is cancelled.
- v3.15 closes the broader migration, ORM/SQLite/MySQL, session/cache, auth, admin, WebSocket and response-writer bug-fix audit batch.
- v3.14 closes the PostgreSQL migration and realtime bug-fix batch: numeric
  default normalization in migration autodetection, session streaming proxy
  hijack safety, single WebSocket Close frames, Django-style `on_delete`
  translation, cross-app migration dependencies, auth migration prerequisites,
  and nullable foreign key DDL without `serial`/`bigserial` implicit
  `NOT NULL`.

- The admin check family is complete against the Django 5.2 matrix in
  `docs/admin_parity.md` (83 audited checks: 36 covered, 35 compile-time type
  guarantees, 5 documented divergences, 7 framework-specific n/a). New
  `admin.E*` identifiers require a matrix change or a reported bug; there is
  no open-ended numbering target.
- The CLDR catalog covers all 657 CLDR identifiers plus the project's extra
  curated locales (664 total). Every locale carries date/time patterns,
  number grouping (including Indian 3,2 grouping) and currency code, symbol,
  placement and precision.
- CLDR plural rules are generated from `supplemental/plurals.json` by
  `tools/genpluralrules.py` and evaluated by a small rule engine. The
  implementation is validated against all 5,715 CLDR integer samples across
  225 locales, including `fil`, `pt-PT`, `is`, the Indic one-for-zero
  languages and the integer-reachable `many` category for
  `fr`/`pt`/`es`/`it`/`ca`.
- The Admin 2.0 A2–A5 option lists are audited option by option in
  `docs/parity_audit.md`: 64 options classified as 59 implemented, 5
  alternative APIs, 0 partial and 0 explicitly out of scope. No option is
  unclassified.
- Post-1.1.2 engine work: SQLite executes raw `SELECT` (including `HAVING`,
  subqueries, recursive and non-recursive CTEs and derived tables) and raw
  `CREATE`/`DROP INDEX`; PostgreSQL exposes `Pool.Stats()`, pg_trgm operators,
  pgvector distance/nearest-neighbor expressions and GIN/GiST/HNSW index
  options, the polygon/multi-polygon union is validated by a PostGIS oracle, and
  positive multi-level FK lookups compile to JOINs; migrations have a
  dependency-ordered lint (`migrate --lint`), a deep squash optimizer and a
  `showmigrations --graph` view with cycle/branch detection. The interactive
  shell supports multi-value returns, TTY line editing/autocompletion and
  evaluation limits; the admin and forms handle `TimeField` and split
  date/time inputs end to end; changelist display/filter/search/ordering and
  read-only fields can be computed per request, and inlines support dynamic
  extra/limit/queryset hooks, per-inline formfield hooks and
  `CanDeleteExtra`. Admin actions support dry-run previews and history entries
  can be reverted from stored snapshots. Admin chrome supports themes,
  logos/favicons and RTL, sensitive fields are masked across lists, read-only
  values and history, and i18n covers decimal plurals, native digits,
  percent/scientific/compact and ordinal formats. Quality gates include a
  68% coverage floor, nightly continuous fuzzing with cached corpora and a
  broad benchmark smoke suite. Admin, customization, production and migration
  guides are published, with multi-tenant and custom-admin examples. The 2.0
  preparation deprecates the legacy `InBulk` helpers and the obsolete
  `ErrWithoutRowID` sentinel, with compatibility tests and migration notes.
- v3.12 closes the remaining admin surface: per-button save/delete/close
  controls, mapped ordering for callable columns, tabbed/wide/extrapretty
  fieldsets and nested admin inlines.
- v3.13 hardens production readiness: PostgreSQL 14-17, PostGIS 14-17,
  MariaDB 10.11/11 and MySQL 8.0/8.4 CI matrices; MinIO/S3Mock, Mailpit,
  OIDC, SAML, OpenLDAP, Redis and Memcached integration jobs; a production
  TLS/container smoke test; `Database.DSN`/Options fixes; MySQL foreign-key
  and job-queue DDL/locking fixes; migration leaf dependencies; streaming
  read fast paths without slowing ordered queries; and broad security
  regression coverage.
- v3.11 closes the admin parity block: typed date/all-values/custom changelist
  filters with typed hooks, the live selection counter and dynamic action
  hooks.
- v3.10 closes the GIS block: PostGIS geometry/point fields, migrations,
  spatial lookups, WKT parsing and forms/admin registration.
- v3.9 closes the PostgreSQL-field, content-type, static-manifest and
  multi-database routing block.
- v3.8 closes the remaining generic-view and template-library block: date
  archives, date detail, RedirectView and real `{% load %}`.
- v3.7 closes the delivery/observability block: OTLP traces/metrics, readiness
  checks and Docker/systemd/Kubernetes recipes.
- v3.6 closes the testing block: MySQL/MariaDB isolated test databases,
  MySQL-compatible migration DDL and generic model factories.
- v3.5 closes the admin UX block: accessible autocomplete combobox and
  auto-applying changelist filters with a clear-filters affordance.
- v3.4 closes the MySQL completeness block: TLS transport modes,
  `caching_sha2_password` RSA full authentication and MySQL 8 CI coverage.
- v3.3 closes the migrations completeness block: fake/fake-initial runs,
  cross-process locking and single-migration optimization.
- v3.2 closes the ORM completeness block: set operations, `None`, chunked
  iteration, `Explain` and `SelectForUpdateOf`.
- v3.1 adds the remaining Django contrib apps (sites, redirects, flatpages,
  humanize, sitemaps, syndication) and completes the built-in template tag and
  filter set.
- v3.0 closes the ecosystem layer: MySQL/MariaDB backend, realtime channels
  (hub/SSE/WebSocket), plugin registry and cookbook/ecosystem documentation.
- v2.4 adds the security/SaaS layer: Argon2id/scrypt/bcrypt, TOTP, OAuth2/
  OIDC, object permissions, audit logging and tenant helpers.
- v2.3 adds application services: persistent jobs/workers with retries and
  schedules, S3 storage, SendGrid/Mailgun/Postmark email backends and
  portable/PostgreSQL search.
- v2.2 adds the JSON API layer: serializers, ViewSet CRUD, router,
  pagination/filters/search/ordering, JWT/static tokens and OpenAPI.
- v2.1 closes the DX gap: generic CRUD views, pagination, `{% static %}`,
  context processors, custom tags/filters and admin select-all.
- The 2.0.0 release published the module as
  `github.com/rroblf01/foundry/v2` and froze the exported API; 1.1.x stayed
  available on the unsuffixed path. The 3.0 line moved to
  `github.com/rroblf01/foundry/v3`.
- Post-1.0.0 hardening includes global request rate limiting, per-request CSP
  nonces, direct-to-storage streaming uploads and streaming multipart binding
  in forms and the admin.

The original planning notes below are kept as historical context for optional
post-1.1 work. They are no longer an open checklist for the 1.0 line.

### v1.1.x closure criteria

1. `docs/admin_parity.md` lists every Django 5.2 admin check with a Foundry
   equivalent, a compile-time guarantee, a documented divergence or n/a.
2. All supported locales pass the strict currency and date/number integrity
   tests.
3. The release gate in `docs/release_checklist.md` passes, including the
   PostgreSQL 16 matrix, the PostGIS oracle, fuzzing and the admin
   golden/a11y/perf checks.
4. The A2–A5 option surface has a per-option status and evidence in
   `docs/parity_audit.md`, enforced by `TestAdminSurfaceAudit`.
5. `v1.1.2` is tagged and CI is green on the release commit.

---

# Phase A — Admin 2.0

Status: the A1 architecture is implemented and the A2–A5 option lists are
audited in `docs/parity_audit.md`; the notes below are historical targets.

## A1. Multi-site architecture

Current state: the admin registry is a package-level map and `DefaultSite` is
process-wide configuration.

Target:

- `AdminSite` owns its registry.
- `NewSite(title)` creates an independent site.
- `RegisterOn[T](site, options)` registers into a site; `Register[T]` keeps
  using `DefaultSite`.
- `Site.URLs()` returns handlers bound to that site and its base path.
- `Site.Registered`, `Site.Lookup`, `Site.Unregister`, `Site.Reset`.
- `BasePath` controls the mount prefix (`/admin/` by default).
- Dashboard, changelist, model views, history, autocomplete and actions resolve
  the site from the request context, not from a global.
- `DefaultSite` remains a drop-in replacement for existing projects.

Acceptance:

- Two sites can serve different registries in the same process.
- Existing `Register`, `URLs`, `SetSite`, `Unregister` keep working.
- Tests cover registration isolation and dashboard isolation.

## A2. Full `ModelAdmin` surface

Options to add:

- `ListDisplayLinks`, `ListMaxShowAll`, `ShowFullResultCount`, `SortableBy`.
- `EmptyValueDisplay` globally and per column.
- `ListDisplay` callables with short description, ordering field, boolean
  rendering and empty value.
- Typed list filters: all-values, related, choices, boolean, date, custom.
- `SearchFields` operators (`=`, `^`, `@`, `__`).
- `SaveAs`, `SaveOnTop`, `SaveAsNew`, `ShowSave*`, `ShowDelete`, `ShowClose`.
- `PrepopulatedFields`, `FilterHorizontal`, `FilterVertical`, `RadioFields`.
- `ViewOnSite`.
- `GetQueryset`, `GetSearchResults`, `GetListDisplay`, `GetListFilter`,
  `GetSearchFields`, `GetOrdering`, `GetReadonlyFields`, `GetFields`,
  `GetFieldsets`, `GetInlineInstances`, `GetForm`, `GetFormsets`.
- `ResponseAdd/Change/Delete`, `MessageUser`, `LogAddition/Change/Deletion`,
  `ConstructChangeMessage`.
- `HasView/Add/Change/DeletePermission` and object-level hooks.

## A3. Forms, widgets and fieldsets

- `FormfieldForForeignKey`, `FormfieldForManyToMany`,
  `FormfieldForChoiceField`, `FormfieldForDbField`.
- `FormfieldOverrides` by type and field.
- Read-only field helpers: `LabelForField`, `DisplayForField`,
  `DisplayForValue`.
- Widgets: admin date/time, split datetime, file, autocomplete,
  filtered multi-select and raw-id.
- Fieldset `collapse`, `wide`, `extrapretty` and `tab` classes.
- `prepopulated_fields` JavaScript without external dependencies.

## A4. Inlines

- `TabularInline` and `StackedInline` types.
- `extra`, `min_num`, `max_num`, `can_delete`, `can_delete_extra`.
- `show_change_link`, `fk_name`, custom formset.
- `get_extra`, `get_max_num`, `get_min_num`, `get_queryset`.
- Per-inline `formfield_for_*`.
- Per-inline add/change/delete permissions.
- Read-only inlines.
- Nested inlines as a documented Foundry extension.
- Validation, deletion and limits for every row.

## A5. Actions and history

- `ActionFunc` helper with description and permissions.
- `ActionsOnTop`, `ActionsOnBottom`, selection counter.
- `GetActions`, `GetAction`, confirmation, dry-run and logging.
- Batched execution for large selections.
- History with structured diffs, per-object and global views, filters.
- Optional revert from history using stored snapshots.
- Audit entries for bulk actions.

## A6. Admin checks

Cover the full `admin.E*` family: list display/links/editable, filters,
search, ordering, fields/fieldsets, readonly, raw-id, autocomplete,
filter-horizontal/vertical, radio fields, date hierarchy, prepopulated fields,
inlines, actions, forms/formsets, view-on-site and conflicting options.

Each check has a test and an actionable message.

## A7. UX, theme, accessibility and i18n

- Responsive CSS, dark mode and design tokens.
- Configurable colours, logo, favicon and extra CSS/JS.
- Breadcrumbs, empty states, pagination, badges, alerts and dialogs.
- Keyboard navigation, ARIA labels, focus states, skip links and contrast.
- Localized admin strings and RTL support.
- HTML golden tests.

## A8. Performance and scale

- Query budgets for changelists: `select_related`, `prefetch_related`,
  optimized counts.
- Efficient pagination (keyset cursor pagination shipped as `QuerySet.PageByCursor` in v3.19).
- Autocomplete debounce, minimum characters, pagination and permission
  filtering.
- Cached app list and permission lookups.
- Batched bulk actions.
- Benchmarks with one million rows.

## A9. Security

- Permission checks on every view, action, inline and autocomplete endpoint.
- CSRF, clickjacking, secure cookies.
- Session rotation on password change.
- Login rate limiting.
- Safe `next` handling.
- Sensitive field masking.
- Object-level permissions.
- Negative permission tests.

## A10. Tests

- Table-driven tests for every option.
- Check tests.
- Permission tests by role.
- Action, inline, filter, autocomplete and history tests.
- HTML golden files.
- Fuzzing for form binding and query parameters.
- Large-dataset performance tests.

---

# Phase B — Engine and ORM

## B1. SQLite

- WAL replay.
- UTF-16 databases.
- `CREATE TABLE ... WITHOUT ROWID` in the DDL parser.
- `SET DEFAULT` foreign-key action.
- Busy timeout and locking behaviour.
- `VACUUM`, `ANALYZE` and common PRAGMAs.
- Remaining subquery/expression gaps.
- Fuzzing for the reader and SQL parser.

## B2. ORM

- Nested lookups of arbitrary depth.
- Typed reverse-relation helpers.
- More complete subqueries and `Exists`.
- Generic `InBulk` or a clear deprecation path.
- Provider-specific SQL functions as opt-in.
- Better introspection and error messages.

## B3. Shell

- Multiple assignment.
- More literals, operators and calls.
- Completion and history.
- Safe evaluation and clear errors.

## B4. Migrations

- Full unapply for `AlterOrderWithRespectTo`.
- Ordered multi-app rollback.
- Deeper squash optimizer.
- Migration lint.
- Branch detection and merge helpers.

## B5. PostgreSQL

- Structured PostGIS `geometry`/`geography`.
- `vector`.
- `pg_trgm`.
- Binary `COPY`.
- `LISTEN/NOTIFY`.
- Query cancellation.
- Pool observability.

## B6. i18n (complete in v1.1.x)

- [x] All 657 CLDR locales plus curated extras.
- [x] Plural rules for integer counts across CLDR cardinal families.
- [x] Number, grouping, currency and date formats for every locale.
- [x] Dynamic external catalog loading (`i18n/autoload.go`).

---

# Phase C — Platform and release

## C1. Production

- Structured logs.
- Metrics.
- Request IDs.
- Tracing hooks.
- Global rate limiting.
- Streaming uploads.
- Secure cookie settings.
- CSP nonces.
- Health checks.

## C2. Quality

- GitHub Actions: vet, race, PostgreSQL, SQLite, fuzz, benchmarks.
- Coverage threshold.
- Continuous fuzzing.
- Comparative benchmarks.
- Security review.

## C3. Documentation

- Tutorial from zero.
- Admin guide.
- Customization guide.
- Production guide.
- 0.2 → 1.0 migration guide.
- Godoc reference.
- Examples: blog, multi-tenant SaaS, custom admin.

## C4. Releases

- `v0.3.0`: Admin 2.0.
- `v0.4.0`: engine and ORM.
- `v0.5.0`: production and observability.
- `v1.0.0`: frozen API, complete docs, green CI, published benchmarks.

---

# Timeline

| Weeks | Work |
|---|---|
| 1–2 | A1 multi-site, login/logout, URLs |
| 3–5 | A2 ModelAdmin surface |
| 6–7 | A3 forms/widgets/fieldsets |
| 8–9 | A4 inlines |
| 10–11 | A5 actions/history |
| 12 | A6 checks |
| 13–14 | A7 UX/theme/a11y/i18n |
| 15–16 | A8 performance, A9 security, A10 tests |
| 17–19 | B1–B4 engine/ORM |
| 20–21 | B5–B6 PostgreSQL/i18n |
| 22–24 | C1–C4 production, docs, release |

Total: roughly six months for the full scope; the admin alone is about four
months.

---

# Acceptance criteria

1. `gofmt`, `go vet` and `go test -race ./...` are clean.
2. The PostgreSQL matrix in `docs/testing.md` passes.
3. Admin checks pass for the example project.
4. Admin benchmarks stay within budget with one million rows.
5. Every admin view has negative permission tests.
6. Documentation and changelog are current.
7. No external dependencies.
8. `v1.0.0` is tagged with release notes.

---

# Risks

| Risk | Mitigation |
|---|---|
| Admin scope creep | Closed phases and an option checklist per phase |
| Go lacks decorators | Configurable structs and helper functions |
| Hand-written HTML/CSS | Internal components and golden tests |
| Large-table performance | Benchmarks from the first phase |
| Multi-site breaks compatibility | Delegating package-level API and deprecations |
| Admin security | Negative tests and audits |
