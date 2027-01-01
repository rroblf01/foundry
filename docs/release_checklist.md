# Release checklist and release history

This checklist records the release gate for the roadmap acceptance criteria and
the completed release history. Run the code-quality and production checks from
the repository root on the release commit.

## Code quality

- [x] `gofmt -l .` prints nothing.
- [x] `go vet ./...` passes.
- [x] `go test -race -count=1 ./...` passes.
- [x] `go mod tidy -diff` prints nothing and `TestNoExternalDependencies`
      passes.

## Production readiness (v3.12.x)

- [x] CI matrices cover PostgreSQL 14/15/16/17 with `pgvector`/`pg_trgm`/
      `hstore`/`citext`/`ltree`, PostGIS 14/15/16/17, MariaDB 10.11/11 and
      MySQL 8.0/8.4.
- [x] Dedicated CI jobs cover S3Mock + MinIO (including the bucket bootstrap
      and presigned/multipart paths), Mailpit SMTP, OAuth/OIDC, SAML 2.0,
      OpenLDAP, Redis, Memcached and PostgreSQL channels/jobs load tests.
- [x] `TEST_REQUIRE_SERVICES` makes missing CI dependencies fatal, and a
      production TLS `serve` smoke test verifies `/healthz`, `/readyz`, static
      and login routes plus graceful shutdown.
- [x] `docker-compose.yml`, `tools/integration.sh` and the deployment/DSN
      documentation cover every local integration service and production
      settings.

## Databases

- [x] PostgreSQL 16 matrix passes:

  ```sh
  TEST_DATABASE_URL='postgres://foundry:foundry@127.0.0.1:5433/foundry?sslmode=disable' \
    go test -count=1 -p 1 ./orm ./migrations ./forms ./contrib/admin \
    ./fixtures ./sessions ./cache ./testcase ./contrib/auth ./db/postgres \
    ./db/sqlite ./internal/query ./i18n
  ```

- [x] PostGIS union oracle passes:

  ```sh
  TEST_POSTGIS_URL='postgres://foundry:foundry@127.0.0.1:5434/foundry?sslmode=disable' \
    go test ./db/postgres -run TestGeometryUnionPostGISOracle -v
  ```

- [x] SQLite parser and record fuzzers run for at least 30 seconds without
      findings.

## Admin

- [x] `go test ./contrib/admin -run 'TestAdminCheckCatalog|TestAdminHTMLGolden|TestNegative|TestAdminChangelistQueryBudget'`
      passes.
- [x] `docs/admin_checks.md` matches the source (enforced by
      `TestAdminCheckCatalog`).
- [x] Negative permission tests cover changelist, add, change, delete, object
      history, autocomplete and bulk actions; inline visibility is covered by
      `TestInlinePermissions`.
- [x] Golden HTML covers dashboard, changelist, add, change, delete and object
      history (`UPDATE_GOLDEN=1` regenerates them intentionally).
- [x] Changelist query budget stays at two queries for a plain admin
      (`TestAdminChangelistQueryBudget`).
- [x] One-million-row benchmark completes and is recorded:

  ```sh
  go test ./contrib/admin -run '^$' -bench BenchmarkAdminChangelistMillion -benchtime=1x
  ```

- [x] Playwright + axe smoke suite passes against the blog example:

  ```sh
  cd tools/a11y
  npm ci
  npx playwright install --with-deps chromium
  A11Y_BASE_URL=http://127.0.0.1:8000 npm test
  ```

## Internationalization

- [x] `go test ./formats` passes, including `TestCLDRLocaleIntegrity`.
- [x] `formats.SupportedLocales()` reports at least 650 identifiers.
- [x] All 657 CLDR locales are covered (540 generated + 117 curated), enforced
      by `TestEveryCLDRLocaleHasData` and the committed CLDR locale list.

## Security

- [x] Negative permission matrix, CSRF/session tests, security-header tests and
      rate-limit tests pass.
- [x] `docs/security_review.md` records the review and the post-1.0.0 residual
      risks.

## Documentation and release

- [x] `README.md`, `CHANGELOG.md` and `docs/parity_audit.md` match the code.
- [x] `docs/roadmap.md` marks the completed phases.
- [x] CI is green on `main` for `test`, `fuzz`, `postgres`, `postgis` and
      `a11y`.
- [x] Tag `v1.0.0` with release notes and publish benchmarks.

## Post-1.0.0 production hardening

- [x] Global rate limiting middleware with `serve` flags and tests.
- [x] Per-request CSP nonces with `{{nonce}}`/`$NONCE` substitution.
- [x] `files.StreamToStorage`/`files.StreamMultipart` for large uploads.
- [x] Forms/formsets/admin `BindStreamingRequest` with temp-file uploads and
      `Close` cleanup.

## v1.1.x closure (post-1.0.0)

- [x] `docs/admin_parity.md` maps every Django 5.2 admin check to a Foundry
      check, a compile-time type guarantee, a documented divergence or n/a;
      `TestAdminParityMatrix` keeps the matrix and its counts in sync.
- [x] `admin.E345` covers unknown `ListFilter` fields (Django `E116`).
- [x] Every supported locale (664 identifiers, including all 657 CLDR
      locales) has a currency code, symbol, placement and precision, enforced
      by `TestCLDRLocaleIntegrity`, `TestEveryCLDRLocaleHasData` and
      `TestCuratedLocaleCurrencies`.
- [x] The Admin 2.0 A2–A5 surface is audited option by option in
      `docs/parity_audit.md` (64 options: 59 implemented, 5 alternative, 0
      partial, 0 out of scope), enforced by `TestAdminSurfaceAudit`.
- [x] CLDR plural rules are generated from `plurals.json`
      (`tools/genpluralrules.py` -> `i18n/zz_plural_rules_cldr.go`) and
      `TestPluralCategoryMatchesCLDRSamples` validates all 5,715 integer
      samples across 225 locales.
- [x] `docs/roadmap.md` records the closure criteria and no longer tracks an
      open-ended `admin.E*` numbering target.
- [x] `tools/check_coverage.sh` enforces the 68% coverage floor in CI.
- [x] `fuzz-nightly` runs longer fuzzers with a cached corpus.
- [x] Benchmark smoke covers ORM, forms, migrations, admin and templates.
- [x] Guides exist for admin, customization, production and 1.x→2.0
      migration, linked from README.
- [x] `examples/saas` and `examples/custom-admin` build and test in CI.
- [x] Deprecated APIs carry `Deprecated:` comments and replacement guidance
      (`InBulk`, `ErrWithoutRowID`), with compatibility tests.
- [x] The 1.x→2.0 migration guide lists deprecations and the API-freeze
      checklist.
- [x] SQLite raw `SELECT` executes recursive CTEs (`WITH RECURSIVE`,
      `UNION`/`UNION ALL`) with an oracle-tested evaluator and iteration
      bound.
- [x] PostGIS union normalises overlapping MultiPolygon and polygon-only
      GeometryCollection values and is checked against `ST_Union`.
- Tag `v1.1.2` only after the full gate passes on CI.

## v2.0.0 API freeze (historical)

- [x] At v2.0.0 the module path was `github.com/rroblf01/foundry/v2`; the
      current v3 line uses `github.com/rroblf01/foundry/v3`.
- [x] The v2.0.0 release recorded `foundry.Version` and the `startproject
      --version` default as `2.0.0`; the current line tracks `3.21.0`.
- [x] Deprecated APIs are retained through 2.x with a documented 3.0 removal.
- [x] `docs/migration_1.x_to_2.0.md` documents the import migration and the
      freeze policy.
- [x] `go build ./...`, `go vet ./...`, `go test -race ./...`, the coverage
      floor, PostgreSQL 16, PostGIS, fuzz and the example projects pass.
- [x] Tag `v2.0.0` with release notes and verify CI.

## v2.1.0 developer experience

- [x] `CreateView`, `UpdateView`, `DeleteView` and `FormView` cover the
      model-form CRUD lifecycle.
- [x] `Paginator`/`PaginatedListView` expose `page_obj`, `paginator` and
      `is_paginated`, with 404 for out-of-range pages.
- [x] `{% static %}`, context processors, `RegisterTag` and `RegisterFilter`
      are covered by `templates/extensions_test.go`.
- [x] Admin changelists render a select-all checkbox and enhancement script.
- [x] `docs/views_and_templates.md` documents the new layer.
- [x] Tag `v2.1.0` after the full gate (race, coverage, PostgreSQL, PostGIS,
      examples, a11y) passes on CI.

## v2.2.0 API layer

- [x] `api.NewSerializer[T]` covers scalar and foreign-key fields with
      `ModelForm` validation.
- [x] `ViewSet[T]`, `Router`, pagination (`page`/`page_size`), exact filters,
      `search` and `ordering` are covered by `api/api_test.go`.
- [x] `JWTAuth` (HS256), `StaticTokenAuth`, `RequireAuth` and permissions
      enforce bearer authentication.
- [x] `Router.OpenAPI` emits an OpenAPI 3.0 document and JSON handler.
- [x] `docs/api.md` documents the package and its limits.
- [x] Tag `v2.2.0` after the full gate (race, coverage, PostgreSQL, PostGIS,
      examples, a11y) passes on CI.

## v2.3.0 application services

- [x] `jobs.Queue`/`Worker`/`Scheduler` persist jobs, retry failures and run
      periodic schedules on SQLite and PostgreSQL.
- [x] `files.S3Storage` signs PUT/GET/HEAD/DELETE requests with SigV4, streams
      uploads and supports MinIO-style endpoints.
- [x] `email.SendGrid`, `email.Mailgun` and `email.Postmark` send text/HTML,
      CC/BCC, Reply-To and attachments.
- [x] `search.Filter` is portable; `search.PostgresRanked`/`PostgresCount` use
      PostgreSQL full-text search with schema-validated fields.
- [x] `docs/services.md` documents the package boundaries and limits.
- [x] Tag `v2.3.0` after the full gate (race, coverage, PostgreSQL, PostGIS,
      examples, a11y) passes on CI.

## v2.4.0 security and SaaS

- [x] `contrib/auth` verifies PBKDF2, Argon2id, scrypt and bcrypt, with
      `DefaultAlgorithm` and `NeedsRehash`.
- [x] TOTP passes the RFC 4226 and RFC 6238 vectors.
- [x] OAuth2/OIDC supports discovery, code exchange, PKCE and RS256 ID-token
      verification against JWKS/public keys.
- [x] Object permission checkers and `User.HasObjectPerm` are covered by
      tests.
- [x] `audit.Log` + middleware record and filter mutating requests.
- [x] `tenancy` provides context, resolvers, middleware and ORM scoping.
- [x] `docs/security_saas.md` and `THIRD_PARTY_NOTICES.md` are present.
- [x] Tag `v2.4.0` after the full gate (race, coverage, PostgreSQL, PostGIS,
      examples, a11y) passes on CI.

## v3.0.0 ecosystem

- [x] `db/mysql` passes the MySQL/MariaDB integration suite and ORM test.
- [x] `EngineMySQL`/`mariadb` is accepted by settings, `checks`, `dbshell`,
      Docker Compose and CI.
- [x] `channels` covers hub rooms, SSE streaming and WebSocket echo/upgrade.
- [x] `plugins` covers registration, init order, lifecycle, middleware, routes
      and hooks.
- [x] `docs/realtime.md`, `docs/plugins.md`, `docs/cookbook.md` and
      `docs/ecosystem.md` are present.
- [x] Tag `v3.0.0` after the full gate (race, coverage, PostgreSQL, PostGIS,
      MySQL, examples, a11y) passes on CI.

## v3.1.0 Django contrib and templates

- [x] `contrib/sites` resolves hosts and exposes the current site.
- [x] `contrib/redirects` serves permanent/temporary redirects and preserves
      query strings.
- [x] `contrib/flatpages` serves pages and redirects login-required pages.
- [x] `contrib/humanize` registers the Django humanize filters.
- [x] `contrib/sitemaps` and `contrib/syndication` emit valid XML/RSS/Atom.
- [x] Template tags/filters cover the common Django built-ins, with tests.
- [x] `docs/contrib.md` documents the packages.
- [x] Tag `v3.1.0` after the full gate passes on CI.

## v3.2.0 ORM completeness

- [x] `Union`/`Intersection`/`Difference` pass SQLite, PostgreSQL and MySQL
      tests.
- [x] `None` returns an empty queryset for All/Count/Exists/First.
- [x] `Iterator` streams chunks and keeps the existing `Value()` API.
- [x] `Explain` returns plan rows on PostgreSQL and MySQL and
      `ErrNotSupported` on SQLite.
- [x] `SelectForUpdateOf` emits `FOR UPDATE OF` on PostgreSQL.
- [x] `docs/orm.md` documents the semantics and backend differences.
- [x] Tag `v3.2.0` after the full gate passes on CI.

## v3.3.0 migrations completeness

- [x] `migrate --fake` and `--fake-initial` work on SQLite, PostgreSQL and
      MySQL with command-line flags and `ApplyOptions`.
- [x] Concurrent runs return `ErrLocked`; stale locks expire by TTL.
- [x] `optimizemigration` rewrites a single migration, writes a `.bak` and
      supports `--check`.
- [x] MySQL recorder DDL uses `BIGINT AUTO_INCREMENT` and `DATETIME(6)`.
- [x] `docs/migrations.md` documents the workflows and backend notes.
- [x] Tag `v3.3.0` after the full gate passes on CI.

## v3.4.0 MySQL completeness

- [x] TLS modes and custom TLSConfig work against fake and real servers
      (MariaDB `require`, MySQL 8 `require`, `verify-full` unit test).
- [x] `caching_sha2_password` full auth implements RSA key request/encryption
      and cleartext-over-TLS.
- [x] Fake protocol tests and real MySQL 8/MariaDB integration tests pass.
- [x] CI runs a dedicated `mysql8` job; Docs/testing/production updated.
- [x] Tag `v3.4.0` after the full gate passes on CI.

## v3.5.0 admin UX

- [x] Autocomplete renders combobox/listbox roles, keyboard navigation,
      debounced fetch, status region and labelled remove buttons.
- [x] Autocomplete endpoint still enforces view permission, target admin and
      the field allow-list; tests pass.
- [x] Changelist filters auto-submit with an Apply fallback and render Clear
      filters when active.
- [x] Admin goldens regenerated and all admin tests pass.
- [x] Tag `v3.5.0` after the full gate passes on CI.

## v3.6.0 testcase and factories

- [x] `testcase.WithMySQL`/`WithMySQLAdmin` create/drop isolated databases and
      run fixtures/transactions.
- [x] MySQL migration DDL handles auto-increment, timestamps, blobs, JSON and
      UUIDs.
- [x] Generic `Factory[T]` covers Build/Create/CreateMany/Reset/Set.
- [x] CI `mysql` and `mysql8` jobs run `./testcase`; docs updated.
- [x] Tag `v3.6.0` after the full gate passes on CI.

## v3.7.0 observability and deployment

- [x] OTLP/HTTP JSON traces include traceparent propagation, service resource
      and HTTP attributes; metrics include request sums and latency histograms.
- [x] Flush retries retain buffered data after exporter errors.
- [x] `ReadinessHandler` reports named checks and 503; `web.Adapt` bridges
      standard handlers.
- [x] Dockerfile, systemd unit and Kubernetes manifests parse and are
      documented.
- [x] The blog example exposes `/healthz` and `/readyz`.
- [x] Tag `v3.7.0` after the full gate passes on CI.

## v3.8.0 generic views and template libraries

- [x] RedirectView and archive/month/day/today/date-detail views pass tests,
      including empty/future/invalid-date branches.
- [x] `date_list` exposes numeric `DateValue` fields and `DateDetailView`
      converts integer lookup parameters.
- [x] `{% load %}` imports full libraries and `name ... from library`, is
      scoped per template and errors on unknown libraries/members.
- [x] DateTime lookup normalization fixes SQLite archive comparisons.
- [x] Tag `v3.8.0` after the full gate passes on CI.

## v3.9.0 PostgreSQL fields, content types, static manifests and routers

- [x] Array/HStore/Range values, migrations and lookups pass PostgreSQL tests.
- [x] `contrib/contenttypes` installs, syncs and looks up models.
- [x] `collectstatic --hashed` writes hashed copies/manifest and `{% static %}`
      resolves it.
- [x] Routers select read/write aliases; `SetDatabaseAlias` supports isolated
      multi-database tests.
- [x] Docs/tests and README/roadmap/release checklist updated.
- [x] Tag `v3.9.0` after the full gate passes on CI.

## v3.10.0 GIS

- [x] `GeometryField`/`PointField` schema types and migrations emit PostGIS
      geometry columns with SRID.
- [x] Geometry constructors/parsing and `SetDatabaseValue` scan WKT/EWKT/EWKB.
- [x] Spatial lookups (contains/within/intersects/distance/dwithin/...) pass
      against a real PostGIS oracle database.
- [x] ModelForm and admin registration expose geometry fields and save EWKT.
- [x] `docs/gis.md` documents fields, lookups, forms/admin and limits.
- [x] Tag `v3.10.0` after the full gate passes on CI.

## v3.11.0 admin parity

- [x] `ListFilter` covers boolean, choice, relation, date-range and distinct
      all-values selects, with text fallback and typed validation errors (400).
- [x] Custom filters support `Options.CustomFilters`, per-request
      `GetCustomFilters`, dynamic choices, lookup suffixes, input types and
      `TypedHooks.ApplyFilter`.
- [x] Changelist actions render an accessible live selection counter and honor
      per-request `GetActions`/`GetAction` hooks for rendering and execution.
- [x] `docs/admin_guide.md`, `docs/parity_audit.md`, changelog and roadmap
      updated; admin goldens regenerated.
- [x] Tag `v3.11.0` after the full gate passes on CI.

## v3.12.0 admin completion

- [x] `Options.ShowSave`, `ShowSaveAndContinue`, `ShowSaveAndAddAnother`,
      `ShowDelete` and `ShowClose` control form/delete controls; `_continue`
      and `_addanother` redirect correctly on add and change.
- [x] `Options.DisplayOrderFields` sorts `DisplayFuncs`/virtual columns by a
      model field, with validation and check integration.
- [x] Fieldsets support `wide`/`extrapretty` CSS and accessible progressive
      `tab` groups with keyboard navigation.
- [x] Admin inlines support `Inline.Nested` child inlines with recursive
      validation, rendering and atomic save/validation rollback.
- [x] Admin guide, parity audit, changelog, roadmap and HTML goldens updated.
- [x] Tag `v3.12.0` after the full gate passes on CI.

## v3.19.0 performance follow-up release

- [x] Add `{% cache %}` template fragments, `PageByCursor`, `orm.Loader[T]`, cgroup memory budget, session versioning/revocation and online migration helpers with SQLite/PostgreSQL integration tests.
- [x] Update docs/changelog/site, run `go test ./...`, targeted `go test -race`, `go vet`, `go mod tidy -diff`, rebuild docs sites, tag `v3.19.0` and publish.

## v3.18.0 performance release

- [x] F1–F4: compiled template expressions/field plans/loop pools, lazy CSRF/session `Vary`, shared `RequestState` middleware pipeline and cached ORM scan plans verified with tests and benchmarks.
- [x] F5–F6: ORM `Batch`/`Pluck` verified on SQLite and PostgreSQL; `LocMemCache.MaxBytes`/LRU, `TieredCache` promotion/fallback/Pub/Sub invalidation/distributed `GetOrSet` verified against Redis 7.
- [x] F7–F8: PgBouncer-safe prepared statements, pool acquire timeout/backpressure/503, idle reaper and replica routing; presence/SSE replay/singleton leases/graceful drain verified with SQLite/PostgreSQL/Redis and HTTP stream tests.
- [x] F9–F10: query observer/slow-query/N+1/redaction, Stats/OTLP cache/pool gauges, template stats, microbenchmarks and `TestAllocationBudgets`; update docs/changelog/site, run `go test -race ./...`, `go vet`, `go mod tidy -diff`, tag `v3.18.0` and publish.

## v3.17.0 Redis release

- [x] Add pooled RESP2 `redis` client with AUTH/ACL, TLS, DB selection, timeouts, pipelining, Pub/Sub, Lua scripts and stats; unit TLS/fake-server and real Redis integration tests pass.
- [x] Refactor `cache.RedisCache` to pooled client, atomic `IncrementWindow`, pipelined bulk ops, scoped `Clear` and `redis://`/`rediss://` settings; shared RateLimit/API throttle/auth windows verified against Redis.
- [x] Add `channels.RedisBroker` Pub/Sub broker and token-checked `TryLock`/`Unlock`/`Extend`; sessions `CacheStore`, broker and locks verified against Redis 7 in Docker.
- [x] Update docs/changelog/site, run `go test ./... -race`, `go vet`, `go mod tidy -diff`; tag `v3.17.0` and publish.

## v3.16.0 performance release

- [x] PostgreSQL read buffers capped and custom decoders isolated; shared type catalog, binary scalar results and `QueryBatch`/`ExecBatch` verified against PostgreSQL 17.
- [x] ORM copy-on-write chains, `ForEach`, `Paginate`, parallel/batched prefetch, `PrefetchReverse`, `Filter("Relation__in")` and `AtomicRetry` covered by unit/race tests.
- [x] Bounded gzip pool, cache singleflight/Vary handling, lazy cookie sessions, bounded throttle windows, template render-state pool, precompressed static assets and `StatsHandler` covered by tests.
- [x] Full `go test ./...`, targeted `-race` suites, `go vet ./...`, `go mod tidy -diff`, example builds and docs sites pass; tag `v3.16.0` with release notes.

## v3.15.1 PostgreSQL connection-pool fix

- [x] Wait for the PostgreSQL context cancellation watcher before clearing deadlines and returning connections to the pool; regression test covers the race.
- [x] `go test -race -count=1 ./db/postgres`, `go test ./... -count=1`, `go vet ./...` and docs site pass; tag `v3.15.1` with release notes.

## v3.15.0 bug-fix release

- [x] Migrations codegen, preview, prerequisite, dependency, unmanaged deletion, index cleanup and optimization/squash regressions fixed and covered by tests.
- [x] ORM/query/SQLite/MySQL constraint, NULL semantics, set operation, MTI, composite relation, DDL and dialect compiler regressions fixed and covered by tests.
- [x] GZip, cache authentication, session rotation, cache-session invalidation, auth constraint DDL, WebSocket shutdown, admin history permissions and response-writer capabilities fixed and covered by tests.
- [x] `go test -race -count=1 ./...`, `go vet ./...`, docs site and examples pass; tag `v3.15.0` with release notes.

## v3.14.0 release

- [x] Migration autodetection normalizes numeric/time defaults so `BigIntegerField` and `FloatField` defaults are idempotent.
- [x] Streaming session middleware does not write after `Hijack()`, and `channels.Conn` sends at most one Close frame per connection.
- [x] Django-style `on_delete` values map to valid SQL actions (`PROTECT` → `RESTRICT`, `SET_NULL` → `SET NULL`, `SET_DEFAULT` → `SET DEFAULT`, `DO_NOTHING` → `NO ACTION`).
- [x] `makemigrations` infers cross-application dependencies from foreign-key and join-table operations.
- [x] Auth table prerequisites are installed before migrations so foreign keys to `auth.User` work on fresh PostgreSQL databases.
- [x] Foreign-key and one-to-one columns use base integer types instead of `serial`/`bigserial`, preserving nullable foreign keys on PostgreSQL.
- [x] Production scaffolding: generated `settings.go` reads secrets, debug,
  allowed hosts, database path, static directories, timezone and language from
  environment variables; generated `main.go` loads `staticfiles.json`; generated
  `urls.go` mounts `/healthz` and `/readyz`; README documents the production
  build with `-tags production` and environment variables.
- [x] Server-rendered forms and CRUD: `Form.AsP`/`AsUl`/`AsTable`, single-field
  render helpers, exported `BoundField`/`BoundFields`, `NonFieldErrors`,
  `forms.DefaultCSS`, `views.CRUD[T]` with pagination/search/redirects and
  `views.DefaultCRUDTemplates`, plus `foundry startapp <app> --crud`.
- [x] Browser E2E: Playwright covers the public CRUD lifecycle, CSRF rejection,
  validation errors, search and accessibility; CI builds the production binary
  with `-tags production`, checks development commands are excluded and runs
  the full external-service matrix on GitHub Actions.
- [x] Pre-production smoke projects cover WebSocket/SSE with hashed static
  CSS/JS, CRUD multipart uploads, XML/YAML/HTML API negotiation, GraphQL,
  Swagger UI, session login/logout, form validation and `AllowedHosts`
  rejection.
- [x] `go test -race -count=1 ./...`, `go vet ./...`, docs site and examples
      pass; tag `v3.14.0` with the release notes.

## v3.13.0 production release

- [x] CI matrices pass for PostgreSQL 14-17 (`pgvector`, `pg_trgm`, `hstore`,
      `citext`, `ltree`), PostGIS 14-17, MariaDB 10.11/11 and MySQL 8.0/8.4.
- [x] Storage/protocol/cache jobs pass for S3Mock, MinIO, Mailpit, OIDC,
      SAML 2.0, OpenLDAP, Redis and Memcached; PostgreSQL and MySQL job load
      tests process every queued job exactly once.
- [x] Security regression coverage includes JWT/API validation, CSRF
      multipart/JSON/header and query-token rejection, session rotation and
      tampering, static/uploads path traversal, SSRF-safe external helpers,
      SAML/LDAP protocol validation, WebSocket origin/SSE sanitization and
      shared-cache rate-limit failover.
- [x] Local full-stack exercises pass against PostgreSQL and MySQL with
      Redis, Memcached, Mailpit and S3Mock/S3-compatible storage; upgrade
      exercises verify `migrate --plan/--lint`, data-preserving field adds,
      default backfill and backup/restore on PostgreSQL and MySQL.
- [x] Production binary/container smoke tests pass (`serve` TLS, `/healthz`,
      `/readyz`, `/blog/`, login, graceful shutdown, migrations inside the
      container, DNS/static assets).
- [x] Performance/RSS benchmark re-run is recorded for `/healthz` and `/blog/`
      with `tools/bench_http.py`; `docs-es` benchmark data and README table
      updated for v3.13.0.
- [x] `go test -race -count=1 ./...`, `go vet ./...`, coverage floor, examples,
      docs site and GitHub Actions CI/Pages are green.
- [x] Tag `v3.13.0` with the release notes and publish the English
      documentation site under `/en/`.

## Explicit exclusions

- ASGI is not implemented: Go's goroutines and `net/http` replace it.
- SQLite implements an FTS5 virtual-table subset (`fts5(...)`, `MATCH` with
  terms/phrases/prefixes/boolean operators, shadow indexing, `bm25()`,
  `snippet()`, `highlight()` and configurable `unicode61`/`ascii`/`porter`
  tokenizers); FTS3/4, the `trigram` tokenizer and `sqlite3` virtual table
  metadata interoperability are out of scope. See
  `docs/scope_and_exclusions.md`.
- Multi-table inheritance supports embedded concrete parents with a child
  `<parent>_ptr_id` link/PK, automatic join queries, parent+child save/delete
  and parent-before-child migration autodetection; inherited M2M relations are
  accessed through the parent model and parent primary keys must be
  single-column.
- SAML 2.0 covers SP-initiated SSO and Single Logout with signed
  Responses/Assertions, XMLDSig/C14N verification, encrypted assertions/NameIDs,
  SOAP artifact resolution and IdP metadata parsing. LDAP covers simple/SASL
  binds, paged search, referrals, password modify and schema introspection.
  Protocol-specific limits are documented in `docs/scope_and_exclusions.md`.
- GIS raster support covers in-database PostGIS raster HEXWKB values
  (`RasterField`, pixel access/statistics/geotransform and
  `Resample`/`MapBand`/`OverlayBands`); topology, spatial reference tables,
  out-db raster bands, map algebra, R*Tree indexes and compressed/tiny
  SpatiaLite blobs are out of scope; the SpatiaLite BLOB codec and SQL-function
  subset (including `ST_Transform`/`ST_Union`/`ST_Intersection`/shape helpers),
  ORM spatial lookups on SQLite and native MySQL spatial storage are
  implemented.
- Provider-specific SQL beyond the documented opt-in helpers is out of scope.
