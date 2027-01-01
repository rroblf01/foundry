# Foundry

> Django for Go — the same ideas, Go speed.

[![Go Reference](https://pkg.go.dev/badge/github.com/rroblf01/foundry/v3.svg)](https://pkg.go.dev/github.com/rroblf01/foundry/v3)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)
[![Documentación](https://img.shields.io/badge/docs-GitHub%20Pages-blue)](https://rroblf01.github.io/foundry/)

📚 **Documentación completa en español, con guías paso a paso y búsqueda integrada:**
<https://rroblf01.github.io/foundry/>

La documentación se escribe en Markdown en `docs-es/` y se genera con
**MkDocs + Material for MkDocs**; la configuración está en `mkdocs.yml` y las
dependencias en `requirements-docs.txt`. Para previsualizarla en local:

```sh
python3 -m venv .venv-docs
source .venv-docs/bin/activate
pip install -r requirements-docs.txt
mkdocs serve
```

Los archivos que se modifican o crean para cambiar la documentación se detallan
en [`docs-es/contribuir.md`](docs-es/contribuir.md).

Foundry is a Django-inspired web framework for Go. It aims to be a faithful
port of Django's workflow: declarative models, a batteries-included ORM, an
automatic admin, migrations with dependency ordering, atomic controls, conflict detection, RunPython stubs and complete AlterField metadata, template inheritance, middleware, forms,
authentication and an interactive shell.

It is written **using only the Go standard library**. PostgreSQL and SQLite
support are implemented inside the repository: no third-party modules, no cgo,
nothing to install on the operating system.

## Benchmark

The published results (AMD Ryzen 5 3600, Go 1.27.5, Foundry v3.13.0, example
blog with SQLite and 20 published posts) measured with `wrk -t4 -c100 -d10s`
and RSS sampling from `/proc/<pid>/status`:

| Endpoint | Requests/sec | Latency avg | p99 | RSS idle | RSS load avg | RSS load peak |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| `GET /healthz` | 138,788.55 | 0.92 ms | 4.31 ms | 23.5 MiB | 35.9 MiB | 40.0 MiB |
| `GET /blog/` (20 posts + template) | 33,396.74 | 3.04 ms | 8.22 ms | 24.8 MiB | 39.2 MiB | 40.9 MiB |

Full methodology and reproducible commands: <https://rroblf01.github.io/foundry/en/benchmark.html>
(script: [`tools/bench_http.py`](tools/bench_http.py), raw data:
[`site/assets/benchmarks.json`](site/assets/benchmarks.json)).

## Status

Foundry is under active development. The `/v3` public API follows semantic
versioning; see [Versioning and support](docs/versioning.md) for compatibility,
release and deprecation policy.

- [x] Bootstrap: module, license, CI, zero-dependency guard
- [x] Core: settings, app registry, management commands
- [x] PostgreSQL driver (wire protocol, SCRAM, pool with `Stats()` observability, transactions, text/binary COPY, LISTEN/NOTIFY, query cancellation, pg_trgm operators, pgvector distance operators/nearest-neighbor ordering and GIN/GiST/HNSW index options, prepared-statement cache, arrays/UUID/network/JSON/hstore/citext/ltree/pgvector/PostGIS types plus text fallback for unknown types)
- [x] Query IR and SQL compiler
- [x] ORM: models, fields (including `VectorField`), querysets, lookups with JOIN-based FK chains, `InBulkBy` generic keys, pg_trgm/pgvector expressions
- [x] Transactions with savepoints, aggregates, bulk create and raw SQL
- [x] Foreign keys, one-to-one, many-to-many, typed reverse relations, SelectRelated/PrefetchRelated and annotations
- [x] SQLite reader: pager, B-tree, records, overflow pages, sqlite_master, UTF-16 and WAL
- [x] SQLite writer: rollback journal, WAL replay/checkpoint, freelist, B-tree rebuild, VACUUM/ANALYZE, DDL/DML executor
- [x] SQLite SELECT executor, raw SQL `SELECT` with joins/aggregates/`HAVING`/subqueries/recursive CTEs/derived tables and raw `CREATE`/`DROP INDEX` DDL, plus ORM wiring
- [x] Migrations: operations IR, autodetector, codegen, executor, recorder and management commands
- [x] Templates: inheritance, tags, filters, autoescape and loaders
- [x] URLs, views, shortcuts, generic views, error pages and static serving
- [x] Forms and ModelForm, split date/time widgets, formsets, multipart uploads with extension/size/image-dimension validation and per-field upload paths, disabled fields, localized validation, CSRF, sessions and messages
- [x] FileField/ImageField with filesystem and in-memory storage
- [x] Email: message encoding, attachments, Reply-To/Message-ID headers, console/SMTP/locmem backends, async queue delivery, SMTP connection reuse, fail-silently and locale-aware templated sending
- [x] Cache: in-memory, file, database, memcached and redis backends with expiration, namespaces, tags, key warnings, atomic network counters and bulk APIs (pooled Redis client with auth/TLS, pipelining, Pub/Sub, Lua scripts and scoped clear), byte-bounded L1, tiered L1/L2 with Pub/Sub invalidation and distributed singleflight
- [x] Response cache middleware/`PageCache` and cache-backed session store
- [x] ORM expressions: scalar SQL functions, GROUPING SETS/ROLLUP/CUBE, filtered/statistical/boolean/bit/percentile/MODE aggregates, RANGE offsets and GROUPS/EXCLUDE window SQL validated with sqlite3, NULLS ordering, window frames, LAG/LEAD defaults, date arithmetic/part/truncation and extended scalar functions
- [x] Production `serve` command with TLS, graceful shutdown, timeouts and static files
- [x] Middleware hooks: request short-circuit, response mutation, exception handling, process_view, template-response and streaming/SSE/upgrade-aware hooks with Flusher/Hijacker/Pusher/ReaderFrom
- [x] Security middleware: HSTS, SSL redirect, nosniff, frame/referrer/CSP headers
- [x] Request IDs, structured access logging, metrics with Prometheus exposition, tracing and panic-recovery middleware
- [x] JSON health endpoint with optional dependency check
- [x] i18n: auto-loaded PO/MO catalogs, CLDR plural categories (integer and decimal), 664-locale CLDR format data with native digits, percent/scientific/compact/ordinal formatting, runtime locale registration, template trans tags/filters, locale middleware, translation helpers, makemessages and compilemessages
- [x] Localized date/time/number formats and `USE_TZ` timezone helpers
- [x] HTTP test client with cookies, redirects, CSRF and session login
- [x] System checks for settings, models, fields and admin registrations, plus `check --deploy` security checks
- [x] `testserver`, `sqlsequencereset` and `remove_stale_contenttypes`
- [x] Admin accessibility structure: skip link, landmarks, ARIA labels and tests
- [x] Static file finders and `collectstatic` with first-finder collision handling
- [x] JSON `dumpdata`/`loaddata` with filters, natural keys, relations, M2M, sequence resets and transactions
- [x] `AlterPrimaryKey` migrations and SQLite NULL/DEFAULT/UNIQUE preservation on rewrites
- [x] `RunPython`, constraints, index/model/order migration operations
- [x] `makemigrations --empty/--merge/--run-python/--squash/--no-optimize/--check` with deep rename/alter optimization, `migrate --lint`, `showmigrations --graph` and squashed replacement
- [x] `migrate --plan/--unapply` and `showmigrations --plan`
- [x] RunPython `Backward`/`Elidable`/`Hints`, `Noop` and `RunSQL.ReverseSQL`
- [x] `ModelChoiceField`, `ModelMultipleChoiceField` and ModelForm relations/M2M
- [x] Initial M2M selections preserved in edit forms and admin
- [x] Nested inline formsets with initial rows, editing and parent/child/grandchild saving
- [x] Concrete Django-core parity audit in `docs/parity_audit.md`
- [x] v1.0.0 release checklist in `docs/release_checklist.md`
- [x] Authentication: user/group/permission models, content types, auto permissions, PBKDF2 hashers, pluggable/email/remote/allow-inactive backends, custom user model adapters, user managers, auth signals, signal-triggered permission sync, group/permission management, localized reset pages/emails, reset rate limiting, login/logout, createsuperuser and LoginRequired
- [x] Password validators and signed, expiring password reset links/views
- [x] Password change view with current-password check and session rotation
- [x] Session auth hashes: password changes/resets invalidate existing sessions
- [x] `testcase` helpers: isolated SQLite/PostgreSQL test DBs, fixtures and rollback
- [x] Admin: multiple independent sites, configurable title/header/ordering/base path/CSS/JS/localization, theme palette/logo/favicon/RTL, sensitive-field masking, list display links, empty-value display, sortable columns with mapped callable ordering, typed/custom changelist filters (date ranges, all-values, lookups and typed hooks), top/bottom actions with live selection counter, field palettes, dashboard with recent actions, changelist, inline list editing (including `TimeField`), select-related labels, date hierarchy, raw-id and autocomplete fields, custom forms/inlines, nested inline child forms, dynamic inline extra/limits/querysets, per-inline formfield hooks, `CanDeleteExtra`, inline permissions, fields/exclude/readonly and fieldsets with wide/extrapretty/tab layouts, toggleable save/continue/add-another/delete/close controls, dynamic per-request `GetListDisplay`/`GetListFilter`/`GetCustomFilters`/`GetSearchFields`/`GetOrdering`/`GetReadonlyFields`/`GetActions`/`GetAction` hooks, history diffs with snapshot-based revert, action previews/dry runs, confirmed actions and permissions
- [x] Interactive shell: go/parser evaluator, multi-value assignments, preloaded models, persistent history, TTY line editing/autocompletion, evaluation limits and --command
- [x] GIS: PostGIS Point/Geometry fields, spatial lookups, WKT/EWKT, migrations and admin/forms registration
- [x] PostgreSQL Array/HStore/Range fields, content types, hashed static manifests and multi-database routers
- [x] Date-based generic views (`ArchiveIndexView`, year/month/day/today archives, `DateDetailView`, `RedirectView`) and real `{% load %}` template libraries
- [x] Observability: OTLP/HTTP traces and metrics, traceparent, readiness checks and Docker/systemd/Kubernetes recipes
- [x] Testcase MySQL/MariaDB isolation, MySQL-compatible migration DDL and generic test factories
- [x] Admin UX: accessible autocomplete combobox, auto-applying filters and clear-filters affordance
- [x] MySQL TLS modes and `caching_sha2_password` full auth (RSA/TLS), with MySQL 8 CI
- [x] Migrations `--fake`/`--fake-initial`, cross-process lock and `optimizemigration`
- [x] ORM set operations (`Union`/`Intersection`/`Difference`), `None`, chunked `Iterator`, `Explain` and `SelectForUpdateOf`
- [x] Django contrib apps: sites, redirects, flatpages, humanize, sitemaps and syndication; extended template tags/filters
- [x] MySQL/MariaDB backend, realtime hub/SSE/WebSocket and a plugin registry with lifecycle/hooks
- [x] Security and SaaS: Argon2id/scrypt/bcrypt, TOTP, OAuth2/OIDC, object permissions, audit log and tenant scoping
- [x] Application services: persistent jobs/workers with retries and schedules, S3 storage, SendGrid/Mailgun/Postmark email and portable/PostgreSQL search
- [x] JSON API layer: serializers, ViewSet CRUD, router, pagination/filters/search/ordering, JWT/static bearer auth, OpenAPI and optional embedded Swagger UI
- [x] Generic CRUD views (`CreateView`/`UpdateView`/`DeleteView`/`FormView`), combined `views.CRUD[T]` router with search/pagination, form render variants and `BoundFields`, accessible form/CRUD CSS, `{% static %}`, context processors and custom template tags/filters
- [x] `startproject` / `startapp` (including `--crud` starters), generated blog project with production environment configuration and health endpoints, tutorial, benchmarks and Playwright/axe CRUD E2E smoke tests
- [x] Release `v0.1.0`
- [x] Release `v2.0.0` with the `/v2` module path and frozen API
- [x] Release `v2.1.0` with generic views, pagination and template extensions
- [x] Release `v2.2.0` with the JSON API, bearer auth and OpenAPI
- [x] Release `v2.3.0` with jobs, S3 storage, email providers and search
- [x] Release `v2.4.0` with modern auth, MFA, OAuth/OIDC, object permissions, audit and tenancy
- [x] Release `v3.0.0` with MySQL/MariaDB, realtime channels, plugins and ecosystem docs
- [x] Release `v3.1.0` with Django contrib apps and template completeness
- [x] Release `v3.2.0` with ORM set operations, Explain, Iterator and locking
- [x] Release `v3.3.0` with fake migrations, migration locking and optimizemigration
- [x] Release `v3.4.0` with MySQL TLS and caching_sha2 full authentication
- [x] Release `v3.5.0` with accessible autocomplete and dynamic changelist filters
- [x] Release `v3.6.0` with MySQL testcase support, MySQL DDL and factories
- [x] Release `v3.7.0` with OTLP observability, readiness checks and deployment recipes
- [x] Release `v3.8.0` with date-based generic views and template libraries
- [x] Release `v3.9.0` with PostgreSQL fields, content types, static manifests and DB routers
- [x] Release `v3.10.0` with PostGIS GIS fields, spatial lookups and docs
- [x] Release `v3.11.0` with typed/custom admin filters, selection counter and dynamic actions
- [x] SpatiaLite BLOB geometry codec and SQL-function subset on SQLite (`GeomFromText`, `AsText`, `ST_Intersects`, spatial ORM lookups)
- [x] PostGIS raster subset (`RasterField`/`gis.Raster`, HEXWKB codec, pixel access, statistics, forms/admin integration)
- [x] Release `v3.12.0` with mapped callable ordering, tab fieldsets, nested inlines and form control options
- [x] Release `v3.13.0` with production CI matrices, MySQL job/FK fixes, DSN/options, ordered-stream performance and integration hardening
- [x] Release `v3.14.0` with session/WebSocket hijack and single-Close fixes, Django `on_delete` SQL translation, cross-app migration dependencies, auth migration prerequisites, nullable foreign key DDL for PostgreSQL, and default/autodetection fixes
- [x] Release `v3.15.0` with migration codegen/preview/prerequisite hardening, SQLite constraint and query fixes, MySQL DDL/compiler fixes, session/cache/WebSocket/admin security fixes and response-writer capability preservation
- [x] Release `v3.15.1` with PostgreSQL cancellation-watcher fix preventing pooled connections from being poisoned by request-context cancellation
- [x] Release `v3.16.0` with PostgreSQL binary results, pipelining and shared type catalog, copy-on-write ORM/ForEach/Paginate/parallel prefetch, bounded gzip pool, cache singleflight, lazy sessions, precompressed statics, retry helpers and JSON stats dashboard
- [x] Release `v3.17.0` with pooled Redis RESP2 client (auth/TLS/pipeline/PubSub/Lua), atomic shared rate-limit windows, scoped Redis cache clear, `channels.RedisBroker` and token-checked Redis locks
- [x] Release `v3.18.0` with compiled templates, lazy CSRF, shared request state, cached ORM scan plans/batching, byte-bounded tiered cache, PgBouncer-safe pool/backpressure and read replicas, distributed presence/SSE replay/singleton leases/graceful drain, query observer/slow-query/N+1 metrics and allocation-regression benchmarks
- [x] Release `v3.19.0` with template fragment caching, cursor pagination, request-scoped ORM loader, cgroup memory budgets, session version revocation and online migration helpers
- [x] Release `v3.20.0` with Django parity across ORM, admin, forms, templates and routing, custom management commands, indexed SQLite reads and security hardening
- [x] Release `v3.21.0` with a reloading `runserver`, debug toolbar, passkeys, Docker files for new projects, reverse relations in templates and a guide for Django developers
- [x] Django-style URL helpers: `RePath`, `ReverseLazy`, `I18nPatterns`, `SetLanguage`, per-route CSRF exemptions, resolving and custom converters
- [x] Django-style templates and forms: localized dates and times, `{% debug %}`, relative includes, `NullBooleanField`, `SelectDateWidget`, `MultiValueField`, formset `Clean`, message levels and validators/signing from the root package
- [x] Data integrity: ORM-enforced unique fields and `UniqueTogether`
- [x] Native SQLite indexes and foreign key actions (`CASCADE`, `SET NULL`, `SET DEFAULT`, `RESTRICT`, `ON UPDATE`)
- [x] Schema evolution: `AlterUniqueTogether` and foreign key/unique changes in `AlterField`
- [x] Custom and composite primary keys, including foreign keys to non-integer keys, and multi-table ORM inheritance with parent-link tables
- [x] Shared-cache rate limiting for HTTP middleware, login and password reset across instances
- [x] Cross-instance realtime rooms through the channel broker interface and `PostgresBroker` (LISTEN/NOTIFY)
- [x] Job leases, worker heartbeats, stale-job recovery and compare-and-swap scheduling
- [x] API cursor/none pagination, throttling, versioned routers/headers, multipart uploads, nested relation writes and M2M fields
- [x] Image resizing/thumbnails, S3 presigned URLs and multipart uploads
- [x] Social OAuth/OIDC login providers (Google, GitHub and generic OIDC), LDAP and SAML 2.0 SP-initiated SSO with signed XML responses
- [x] Configurable PostgreSQL text-search dictionaries, MySQL full-text helpers, native SQLite FTS5 virtual-table subset and portable relevance ranking

## Why Foundry?

- **Familiar.** Same concepts and file layout as Django. If you know
  `settings.py`, `models.py`, `urls.py` and `admin.py`, you already know how a
  Foundry project is organised.
- **Tiny footprint.** A single static binary. No runtime, no virtualenv, no
  package manager.
- **Zero dependencies.** `go.mod` has no `require` lines. Everything, including
  the database drivers, lives in this module.
- **Fast.** Go concurrency, compiled templates and prepared statements.

## Quick start

```sh
go run github.com/rroblf01/foundry/v3/cmd/foundry@v3.21.0 startproject mysite
cd mysite
go run . migrate
go run . installadmin
go run . createsuperuser --username admin --email admin@example.com --password admin
go run . runserver
```

The generated project is a working blog with an admin, authentication, templates,
migrations and an interactive shell. See [docs/tutorial.md](docs/tutorial.md) for a
guided tour.

## A taste of Foundry

This is the API the framework is being built towards.

```go
type Post struct {
	foundry.Model
	Title     string        `foundry:"CharField,max_length=200"`
	Slug      string        `foundry:"SlugField,unique"`
	Body      string        `foundry:"TextField,blank"`
	Author    foundry.FK[User] `foundry:"on_delete=CASCADE,related_name=posts"`
	Published bool          `foundry:"BooleanField,default=false"`
	Created   time.Time     `foundry:"DateTimeField,auto_now_add"`
}

func (Post) Meta() foundry.Meta {
	return foundry.Meta{Ordering: []string{"-created"}}
}
```

```go
posts, err := foundry.Objects[Post]().
	Filter("published", true).
	Filter("title__icontains", query).
	OrderBy("-created").
	Limit(20).
	All(ctx)
```

```go
func init() {
	admin.Register[Post](admin.Options{
		ListDisplay:  []string{"ID", "Title", "Author", "Published", "Created"},
		ListFilter:   []string{"published", "author"},
		SearchFields: []string{"title", "body"},
	})
}
```

## Django → Foundry

| Django | Foundry |
| --- | --- |
| `django-admin startproject` | `foundry startproject` |
| `manage.py` | `main.go` (`go run . <command>`) |
| `settings.py` | `settings.go` |
| `urls.py` | `urls.go` |
| `models.py` | `models.go` |
| `views.py` | `views.go` |
| `admin.py` | `admin.go` |
| `apps.py` | `apps.go` |
| `migrations/0001_initial.py` | `migrations/0001_initial.go` |
| `python manage.py shell` | `go run . shell` |

## Documentation

The API reference is published on
[pkg.go.dev](https://pkg.go.dev/github.com/rroblf01/foundry/v3).

- [Tutorial](docs/tutorial.md)
- [Admin guide](docs/admin_guide.md)
- [Views and templates guide](docs/views_and_templates.md)
- [API guide](docs/api.md)
- [Services guide](docs/services.md)
- [Security and SaaS guide](docs/security_saas.md)
- [Realtime guide](docs/realtime.md)
- [Plugin guide](docs/plugins.md)
- [Cookbook](docs/cookbook.md)
- [Ecosystem](docs/ecosystem.md)
- [Contrib apps](docs/contrib.md)
- [ORM guide](docs/orm.md)
- [Migrations guide](docs/migrations.md)
- [Test environments and factories](docs/testcase.md)
- [Deployment guide](docs/deployment.md)
- [Observability guide](docs/observability.md)
- [PostgreSQL fields](docs/postgres.md)
- [Static files](docs/staticfiles.md)
- [GIS guide](docs/gis.md)
- [Customization guide](docs/customization.md)
- [Production guide](docs/production.md)
- [Migrating 1.x to 2.0](docs/migration_1.x_to_2.0.md)
- [Migrating 2.x to 3.0](docs/migration_2.x_to_3.0.md)
- [Testing](docs/testing.md), [parity audit](docs/parity_audit.md),
  [admin checks](docs/admin_checks.md) and
  [Django admin parity](docs/admin_parity.md)
- [Versioning and support](docs/versioning.md)
- [English documentation](https://rroblf01.github.io/foundry/en/) (source in `docs/`, built into `site/en/`)
- [Audit and ecosystem readiness](docs/audit_and_ecosystem.md)
- [Scope and exclusions](docs/scope_and_exclusions.md)
- [Concurrency and cancellation](docs/concurrency.md)

Project policies: [Security policy](SECURITY.md),
[Contributing](CONTRIBUTING.md) and [Code of Conduct](CODE_OF_CONDUCT.md).

## Development

```sh
go build ./...
go vet ./...
go test ./...
```

PostgreSQL integration tests use a disposable container:

```sh
docker compose up -d
TEST_DATABASE_URL=postgres://foundry:foundry@127.0.0.1:5432/foundry?sslmode=disable go test ./...
```

## License

MIT. See [LICENSE](LICENSE).

Copyright (c) 2026 Ricardo Robles Fernández.
