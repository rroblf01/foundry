---
description: Practical guides to learn Foundry from scratch: project, ORM, views, forms, admin, auth, API, real time, services, PostgreSQL and deployment.
---

# Learn Foundry by building

Thirteen guides, ordered by level, with complete and verifiable examples. Each guide begins by indicating **what files need to be created or modified** and links to the actual files of the generated project.

Use the header search (or press `/`) to find a specific topic, feature, or error message.

## Guides available

| Guide | Level | What will you learn |
| --- | --- | --- |
| [First project in 10 minutes](guias/primer-proyecto.md) | Beginner | Create the project, migrate, use admin, add a model, views, templates and shell. |
| [Models and ORM](guias/modelos-orm.md) | Intermediate | Fields, relationships, QuerySet, lookups, aggregates, transactions, cursor pagination, DataLoader, multi-DB routers, replicas and expressions. |
| [Templates, views and statics](guias/plantillas-vistas.md) | Intermediate | Inheritance, tags/filters, libraries, generic views, CRUD, pagination, fragment cache, `{% static %}` and `collectstatic`. |
| [Forms and validation](guias/formularios.md) | Intermediate | Typed forms, `ModelForm`, formsets, nested inlines and streaming uploads. |
| [Admin interface](guias/admin.md) | Intermediate | Registration, changelist, filters, actions, history, fieldsets, inlines and permissions. |
| [Authentication and security](guias/autenticacion.md) | Intermediate | Login, permissions, sessions and revocation, passwords, MFA, OAuth2/OIDC, object permissions and auditing. |
| [JSON API](guias/api.md) | Intermediate | Serializers, ViewSets, router, JWT, filters, OpenAPI and Swagger UI configurable. |
| [Realtime and plugins](guias/tiempo-real.md) | Advanced | Room hub, SSE with replay, WebSocket with `Origin`, presence, brokers, drain, plugins and hooks. |
| [Application services](guias/servicios.md) | Advanced | Jobs and singleton leases, workers, calendar, S3, email, Redis/tiered cache and search. |
| [PostgreSQL and GIS](guias/postgres-gis.md) | Advanced | Configure PostgreSQL, PgBouncer, read replicas, arrays/hstore/ranges, pg_trgm, pgvector and PostGIS. |
| [Testing, fixtures and quality](guias/pruebas.md) | Intermediate | Isolated testcase, factories, fixtures, testclient, fuzzing and benchmarks. |
| [Deployment and observability](guias/despliegue.md) | Advanced | `serve`, TLS, health checks, metrics, slow queries/N+1, OTLP, cgroup memory, Docker, systemd and Kubernetes. |
| [Contrib, shell and CLI apps](guias/contrib-extensiones.md) | Intermediate | Sites, redirects, flatpages, humanize, sitemaps, static with hash, shell and CLI. |

## Recommended tours

=== "Complete website"

    1. [First project](guias/primer-proyecto.md)
    2. [Models and ORM](guias/modelos-orm.md)
    3. [Templates and views](guias/plantillas-vistas.md)
    4. [Forms](guias/formularios.md)
    5. [Admin](guias/admin.md)
    6. [Authentication](guias/autenticacion.md)

=== "Modern App"

    1. [First project](guias/primer-proyecto.md)
    2. [JSON API](guias/api.md)
    3. [Real Time](guias/tiempo-real.md)
    4. [Services](guias/servicios.md)
    5. [PostgreSQL and GIS](guias/postgres-gis.md)
    6. [Deployment](guias/despliegue.md)
    7. [Benchmark](benchmark.md)

=== "Quality and operation"

    1. [Tests](guias/pruebas.md)
    2. [Deployment](guias/despliegue.md)
    3. [Contrib and shell apps](guias/contrib-extensiones.md)
    4. [Release checklist](https://github.com/rroblf01/foundry/blob/main/docs/release_checklist.md)


## References and troubleshooting

If you already know Foundry and are looking for specific information, these pages complement the guides:

| Page | What is it for |
| --- | --- |
| [Installation and commands](instalacion-cli.md) | Project structure, management commands and `serve` flags. |
| [Settings](configuracion.md) | Complete `settings.go` reference. |
| [Migrations](migraciones.md) | Operations, data, fakes, blocking, rollback and lint. |
| [Web, routes and middleware](web-routing-middleware.md) | Router, hooks, errors, generic views and streaming. |
| [Security](seguridad.md) | CSRF, CSP, sessions, auth, uploads, real time and checklist. |
| [Internationalization](internacionalizacion.md) | Catalogs, locale middleware, CLDR formats and time zones. |
| [Internal architecture](arquitectura-interna.md) | How Foundry works inside and where to contribute. |
| [Practical recipes](recetas.md) | Complete examples of SaaS, API, jobs, real-time and observability. |
| [Quick reference](referencia-rapida.md) | Cheat sheet for commands, lookups, fields, templates, admin, API and settings. |
| [FAQ and problems](faq-solucion-problemas.md) | Diagnosis of frequent errors. |
