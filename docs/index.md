---
description: Foundry is a Django-inspired web framework for Go: ORM, migrations, admin, authentication, JSON API, realtime, services and deployment tooling with zero external dependencies.
---

# Django for Go: the same workflow, the speed of Go

**Foundry** brings everything needed to build serious web applications in Go into one module: typed ORM, migrations, admin interface, forms, authentication, JSON API, background jobs, realtime channels, observability and deployment tooling.

[Get started in 10 minutes](guias/primer-proyecto.md){ .md-button .md-button--primary }
[See the documentation](documentacion.md){ .md-button }
[Explore the 13 guides](guias.md){ .md-button }

**Go 1.27+** · **Zero external dependencies** · **SQLite · PostgreSQL · MySQL/MariaDB** · **Single binary**

## How to use this documentation

<div class="grid cards" markdown>

-   **Looking for something specific?**

    Click the search icon or press <kbd>/</kbd> to search concepts, commands, settings or error messages. Search finds technical terms such as `ForeignKey`, `CSRF`, `JWT`, `S3` and `WebSocket`.

-   **New to Foundry?**

    Start with [First project in 10 minutes](guias/primer-proyecto.md), then browse the [guide index](guias.md). Every guide lists the **files you will create or modify** and has copyable examples.

-   **Coming from Django?**

    Read [Coming from Django](vienes-de-django.md), [Full overview](documentacion.md), [Settings](configuracion.md), [Migrations](migraciones.md), [Security](seguridad.md) and the [migration guide](migration_2.x_to_3.0.md).

-   **Preparing production?**

    Review [Deployment and observability](guias/despliegue.md), [Security](seguridad.md), [Testing and quality](guias/pruebas.md), [Production guide](production.md) and [Benchmark](benchmark.md).

</div>

### Find by task

| I want to… | Start here |
| --- | --- |
| Create my first project and run it | [First project in 10 minutes](guias/primer-proyecto.md) |
| Define models, relations, lookups and transactions | [Models and ORM](guias/modelos-orm.md) · [ORM reference](orm.md) |
| Create pages, templates, forms and uploads | [Templates, views and static files](guias/plantillas-vistas.md) · [Forms and validation](guias/formularios.md) |
| Configure the admin interface | [Admin guide](guias/admin.md) · [Admin reference](admin_guide.md) |
| Add login, permissions, MFA, OAuth/OIDC or SAML | [Authentication and security](guias/autenticacion.md) · [Security guide](seguridad.md) |
| Expose a JSON API with JWT and OpenAPI | [JSON API guide](guias/api.md) |
| Use WebSocket, SSE or plugins | [Realtime and plugins](guias/tiempo-real.md) · [Realtime reference](realtime.md) |
| Add jobs, email, S3, cache or search | [Application services](guias/servicios.md) · [Services reference](services.md) |
| Scale across instances with Redis, shared cache and realtime brokers | [Services guide](guias/servicios.md) · [Realtime guide](guias/tiempo-real.md) |
| Use PgBouncer, pool limits or read replicas | [Models and ORM](guias/modelos-orm.md) · [PostgreSQL fields](postgres.md) |
| Run online or large-table migrations | [Migrations](migraciones.md) |
| Monitor slow queries, N+1 and OTLP metrics | [Deployment and observability](guias/despliegue.md) · [Observability](observability.md) |
| Change a schema or write migrations | [Migrations guide](migraciones.md) |
| Use PostgreSQL, PostGIS or SQLite FTS5/SpatiaLite | [PostgreSQL and GIS](guias/postgres-gis.md) · [PostgreSQL fields](postgres.md) · [GIS](gis.md) |
| Write tests, fixtures and benchmarks | [Testing, fixtures and quality](guias/pruebas.md) · [Testing reference](testing.md) |
| Diagnose an error, a 403 or a 404 | [FAQ and troubleshooting](faq-solucion-problemas.md) |
| Deploy with TLS, Docker, systemd or Kubernetes | [Deployment and observability](guias/despliegue.md) · [Deployment reference](deployment.md) |
| Revoke or version user sessions | [Authentication and security](guias/autenticacion.md) · [Security guide](seguridad.md) |
| Look up commands, flags and settings | [Installation and commands](instalacion-cli.md) · [Settings](configuracion.md) |
| Consult versioning, release cadence and support | [Versioning and support](versioning.md) |

!!! tip "Reading shortcuts"
    The top bar groups pages under **Home**, **Get started**, **Guides**, **Reference**, **Benchmark** and **Documentation**. Inside a page, the search icon opens search, code blocks have copy buttons and the sun/moon icon switches between light and dark themes. Use the **English / Español** switch in the header to change languages while staying on the same page.

## Why Foundry exists

Django proved that a batteries-included framework lets a small team ship complete products: declarative models, migrations, an admin, authentication and security are built in. But it requires a Python runtime, a virtual environment and a heavier deployment.

Go offers fast execution, simple concurrency, single-binary deployments and an excellent standard library, but usually requires assembling routing, ORM, templates, authentication, migrations, admin and observability by hand. Foundry combines both worlds: **Django's workflow with Go's operational simplicity and performance**.

It is not a Django wrapper or a code generator: it is a complete framework written in Go, with its own SQLite engine, PostgreSQL and MySQL/MariaDB drivers, generic ORM, migration system and admin panel.

### Principles

- **Familiar:** models, migrations, admin, settings and commands like Django.
- **Zero dependencies:** `go.mod` has no `require`; everything lives in the repository.
- **Typed:** Go generics for models, querysets, forms and factories.
- **Portable:** SQLite for development and tests; PostgreSQL and MySQL/MariaDB in production.
- **Operable:** TLS server, graceful shutdown, health checks, metrics and OTLP.

## Quick start: your project in five commands

You only need Go 1.27 or newer. The generated project includes a working blog with models, migrations, templates, authentication, an admin panel and an interactive shell.

```bash title="Terminal"
go run github.com/rroblf01/foundry/v3/cmd/foundry@v3.21.0 startproject mysite
cd mysite
go run . migrate
go run . createsuperuser --username admin --email admin@example.com --password admin
go run . runserver
```

Open `http://127.0.0.1:8000/` for the blog and `http://127.0.0.1:8000/admin/` for the admin panel.

!!! info "Files created by `startproject`"
    - `main.go`: entry point and commands (`migrate`, `runserver`, `shell`, `check`, ...).
    - `settings.go`: configuration, database, middleware and templates.
    - `urls.go`: root URL routes.
    - `templates/base.html`: base template.
    - `blog/models.go`, `blog/views.go`, `blog/urls.go`, `blog/admin.go`, `blog/migrations/0001_initial.go`: sample app.

## What the framework includes

<div class="grid cards" markdown>

-   **Web core**

    Router with converters, middleware and hooks, generic views and complete `views.CRUD[T]` routers, pagination, shortcuts, static files, CSRF, sessions, messages and error handling.

    [See the web guide](web-routing-middleware.md){ .card-link }

-   **Templates**

    Django syntax: inheritance, include, filters and tags, autoescape, `{% load %}` libraries, context processors, i18n, humanize and opt-in `{% cache %}` fragment caching with tag invalidation.

    [Templates guide](guias/plantillas-vistas.md){ .card-link }

-   **ORM and databases**

    Models, FK/O2O/M2M relations, nested lookups, aggregates and expressions, transactions, set ops, multi-DB routers, keyset cursor pagination, request-scoped `orm.Loader[T]`, read replicas and built-in SQLite/PostgreSQL/MySQL drivers.

    [ORM guide](guias/modelos-orm.md){ .card-link }

-   **Migrations**

    Autodetection, code generation, transactional execution, cross-process locking, `--fake`, squash, lint, graphs, `RunPython`/`RunSQL`, rollback and online helpers (`CONCURRENTLY` indexes, lock/statement timeouts, batched backfill).

    [See migrations](migraciones.md){ .card-link }

-   **Automatic admin**

    Changelist with search/filters/ordering, confirmation actions and dry runs, revertible history, nested inlines, tab fieldsets, themes, RTL and accessibility.

    [Admin guide](guias/admin.md){ .card-link }

-   **Authentication and security**

    Users, groups and permissions, PBKDF2/Argon2id/scrypt/bcrypt, sessions, password reset, TOTP, OAuth2/OIDC, SAML, LDAP, per-user session versioning/revocation, audit log and multi-tenancy.

    [Authentication guide](guias/autenticacion.md){ .card-link }

-   **Forms**

    Typed fields, `ModelForm`, formsets and nested formsets, streaming file uploads, localized validation, CSRF and multipart handling.

    [Forms guide](guias/formularios.md){ .card-link }

-   **JSON API**

    Serializers, ViewSets, router, pagination, filters, search, ordering, JWT, static tokens, OpenAPI and optional embedded Swagger UI.

    [API guide](guias/api.md){ .card-link }

-   **Realtime**

    Room hub, Server-Sent Events with replay, RFC 6455 WebSocket with `Origin` checks, Redis/PostgreSQL brokers, distributed presence, singleton leases and graceful drain.

    [Realtime guide](guias/tiempo-real.md){ .card-link }

-   **Application services**

    Persistent jobs with retries, schedules and singleton leases, S3 storage with SigV4, SMTP/SendGrid/Mailgun/Postmark email, pooled Redis client, byte-bounded/tiered cache and search.

    [Services guide](guias/servicios.md){ .card-link }

-   **PostgreSQL and GIS**

    Arrays, HStore, ranges, pg_trgm, pgvector, LISTEN/NOTIFY, COPY, PostGIS and spatial lookups with SRID, WKT/EWKT and EWKB.

    [PostgreSQL and GIS guide](guias/postgres-gis.md){ .card-link }

-   **Quality and deployment**

    SQLite/PostgreSQL/MySQL testcase environments, factories, fixtures, testclient, fuzzing, benchmarks, coverage, health checks, query observer/slow-query/N+1 detection, OTLP metrics, cgroup memory budget, Docker, systemd and Kubernetes.

    [Deployment guide](guias/despliegue.md){ .card-link }

</div>

## Foundry in 60 seconds

A Foundry application is a normal Go module. `main.go` is your `manage.py`: it validates settings and dispatches commands (`migrate`, `runserver`, `shell`, `check`, `collectstatic`, ...). Models register with `foundry.Model` and the ORM builds a query IR compiled to SQL for PostgreSQL/MySQL or executed by the built-in SQLite engine.

```text title="Layered architecture"
main.go / CLI commands
  ├─ conf · checks · apps
  ├─ web · middleware · templates · forms · views
  ├─ contrib/auth · sessions · cache · messages · csrf
  ├─ orm · migrations · fixtures · admin
  ├─ db (SQLite · PostgreSQL · MySQL) · postgres fields · GIS
  └─ api · channels · jobs · email · files · search · observability
```

Everything is explicit and auditable: no cgo, no third-party packages in `go.mod` and every layer has unit, integration and security tests. See [Scope and exclusions](scope_and_exclusions.md) for deliberate boundaries.

## Measured benchmark

Reproducible results with `wrk -t4 -c100 -d10s` on `examples/blog` with SQLite and 20 published posts, production `serve` on loopback (AMD Ryzen 5 3600, Go 1.27.5):

| Endpoint | Requests/sec | Average latency | p99 | RSS IDLE |
| --- | ---: | ---: | ---: | ---: |
| `GET /healthz` | **138,788.55** | 0.92 ms | 4.31 ms | 23.5 MiB |
| `GET /blog/` (20 posts + template) | **33,396.74** | 3.04 ms | 8.22 ms | 24.8 MiB |

Historical baseline recorded on **Foundry v3.13.0**; later releases add further performance work. [See methodology, memory under load and reproduction steps](benchmark.md)

## Step-by-step guides

The 13 Spanish-origin guides are also available in English under the same navigation structure. Each guide starts with the **files to create or modify**, with complete copyable examples:

- [First project in 10 minutes](guias/primer-proyecto.md)
- [Models and ORM](guias/modelos-orm.md) · [Templates, views and static files](guias/plantillas-vistas.md) · [Forms and validation](guias/formularios.md)
- [Admin interface](guias/admin.md) · [Authentication and security](guias/autenticacion.md)
- [JSON API](guias/api.md) · [Realtime and plugins](guias/tiempo-real.md) · [Application services](guias/servicios.md)
- [PostgreSQL and GIS](guias/postgres-gis.md) · [Testing, fixtures and quality](guias/pruebas.md)
- [Deployment and observability](guias/despliegue.md) · [Contrib apps, shell and CLI](guias/contrib-extensiones.md)

[See all guides and recommended learning paths](guias.md)

## Reference, configuration and help

<div class="grid cards" markdown>

-   **Installation and commands**

    Create projects and apps, inspect the project layout and use every management command and `serve` flag.

    [See installation and CLI](instalacion-cli.md){ .card-link }

-   **Settings (`settings.go`)**

    Every `foundry.Settings` field, SQLite/PostgreSQL/MySQL databases, middleware, templates, email, cache and security.

    [See settings](configuracion.md){ .card-link }

-   **Web, routing and middleware**

    Request lifecycle, router and converters, `Request`, hooks, errors, generic views, streaming and static files.

    [See web and middleware](web-routing-middleware.md){ .card-link }

-   **Security**

    CSRF (including multipart), CSP nonces, sessions, passwords, MFA/OAuth, permissions, uploads, WebSocket/SSE and deployment checklist.

    [See security](seguridad.md){ .card-link }

-   **Internationalization**

    `.po`/`.mo` catalogs, `LocaleMiddleware`, CLDR plurals, 664 locale format definitions and time zones.

    [See i18n and formats](internacionalizacion.md){ .card-link }

-   **Internal architecture**

    Layers, request lifecycle, ORM IR, SQLite/PostgreSQL/MySQL engines, templates, migrations and where to contribute.

    [See architecture](arquitectura-interna.md){ .card-link }

-   **Practical recipes**

    Multi-tenant SaaS, JWT API with Swagger UI, uploads, jobs, realtime, health/metrics and custom admin.

    [See recipes](recetas.md){ .card-link }

-   **Quick reference**

    Cheat sheet for commands, fields, lookups, forms, tags/filters, admin options, API and settings.

    [See quick reference](referencia-rapida.md){ .card-link }

-   **FAQ and troubleshooting**

    Diagnose CSRF 403s, multipart forms, locked migrations, static files, `{% url %}`, WebSocket, SSE and Swagger UI 404.

    [See FAQ and troubleshooting](faq-solucion-problemas.md){ .card-link }

-   **Versioning and support**

    Semantic versioning, release cadence, long-term support and documentation builds.

    [See versioning and support](versioning.md){ .card-link }

-   **Contributing and policies**

    [Edit documentation](contribuir.md) · [Contributing](https://github.com/rroblf01/foundry/blob/main/CONTRIBUTING.md) · [Security policy](https://github.com/rroblf01/foundry/blob/main/SECURITY.md) · [Code of Conduct](https://github.com/rroblf01/foundry/blob/main/CODE_OF_CONDUCT.md)

</div>

## This documentation

The documentation is written in Markdown and generated with **MkDocs + Material for MkDocs**, with built-in English and Spanish search (press `/` or use the search button). This English documentation is published under `/en/`; use the language switch in the header to read the same page in Spanish. Both sites share the same theme colors, typography and layout.

For the broader technical reference, also see the [audit and ecosystem readiness](audit_and_ecosystem.md), [release checklist](release_checklist.md), [security review](security_review.md), [browser accessibility](browser_accessibility.md), [scope and exclusions](scope_and_exclusions.md) and [Django parity audit](parity_audit.md). SQLite includes the SpatiaLite subset (`GeomFromText`, `AsText`, spatial lookups) and FTS5 search; see [GIS](gis.md) and [Services](services.md).
