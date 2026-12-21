# Foundry documentation

Foundry is a Django-inspired web framework for Go: a typed ORM, migrations, an
automatic admin, forms, templates, authentication, a JSON API, background jobs,
realtime channels, observability and deployment tooling in a single module with
**zero third-party dependencies**.

This is the English documentation. Each release is published in its own
versioned directory under `/en/<version>/`; use the version menu in the banner
to switch releases.

## How to use this documentation

- **Looking for something specific?** Click the search icon or press `/` to
  search concepts, commands, configuration fields and error messages. Results
  include technical terms such as `ForeignKey`, `CSRF`, `JWT`, `S3` and
  `WebSocket`.
- **New to Foundry?** Start with the [Tutorial](tutorial.md), then follow
  [Views and templates](views_and_templates.md), [ORM guide](orm.md),
  [API guide](api.md) and [Services guide](services.md).
- **Coming from Django?** Read the [migration guides](migration_2.x_to_3.0.md),
  [Scope and exclusions](scope_and_exclusions.md) and
  [Django parity audit](parity_audit.md).
- **Preparing production?** Use the [Deployment guide](deployment.md),
  [Production guide](production.md), [Security and SaaS guide](security_saas.md),
  [Testing guide](testing.md) and [Release checklist](release_checklist.md).

### Find by task

| I want to… | Start here |
| --- | --- |
| Create a project and run it | [Tutorial](tutorial.md) · [Production guide](production.md) |
| Define models, relations and querysets | [ORM guide](orm.md) · [PostgreSQL fields](postgres.md) |
| Render pages, templates and static files | [Views and templates](views_and_templates.md) · [Static files](staticfiles.md) |
| Build a typed admin interface | [Admin guide](admin_guide.md) · [Customization](customization.md) |
| Add authentication, OAuth/OIDC, SAML or LDAP | [Security and SaaS guide](security_saas.md) |
| Build a JSON API, pagination or throttling | [API guide](api.md) |
| Use SSE, WebSocket and cross-instance brokers | [Realtime guide](realtime.md) |
| Add jobs, cache, email, S3 or search | [Services guide](services.md) |
| Change a schema or apply migrations | [Migrations](migrations.md) |
| Use PostGIS, rasters or SpatiaLite | [GIS guide](gis.md) |
| Write tests, fixtures or load checks | [Testing guide](testing.md) · [Test environments](testcase.md) |
| Deploy with TLS, Docker, systemd or Kubernetes | [Deployment](deployment.md) · [Production](production.md) |
| Diagnose an error or check support policy | [Troubleshooting / cookbook](cookbook.md) · [Versioning and support](versioning.md) |

!!! tip "Reading shortcuts"
    The top navigation groups pages under **Home**, **Get started**, **Guides** and **Reference**. Search is always available with `/` or the magnifying-glass button, code blocks include copy buttons and the sun/moon toggle switches between light and dark themes.

## Start here

- [Tutorial](tutorial.md) — build and run the generated blog project.
- [ORM guide](orm.md) — models, querysets, joins, expressions, multi-table
  inheritance, SQLite FTS5 and context cancellation.
- [Migrations](migrations.md) — autodetection, operations, squashing, lint and
  unapply.
- [Views and templates](views_and_templates.md) — routing, generic views and
  the Django-style template engine.
- [API guide](api.md) — serializers, ViewSets, cursor pagination, multipart
  uploads, throttling and OpenAPI.
- [Admin guide](admin_guide.md) — registration, inlines, actions, history, CSV
  import/export and accessibility.
- [Security and SaaS guide](security_saas.md) — hashers, TOTP, OAuth2/OIDC,
  SAML 2.0, LDAP, object permissions, audit and tenancy.
- [Services guide](services.md) — cache, email, S3, search (including SQLite
  FTS5), jobs and raster/SpatiaLite helpers.
- [GIS guide](gis.md) — PostGIS geometry/raster and the SQLite SpatiaLite
  subset (`GeomFromText`, `AsText`, `ST_Intersects`, spatial ORM lookups).
- [Realtime guide](realtime.md) — hubs, SSE, WebSocket and cross-instance
  brokers.
- [Concurrency and cancellation](concurrency.md) — request contexts, database
  transactions and background workers.
- [Scope and exclusions](scope_and_exclusions.md) — implemented behaviour and
  deliberate boundaries.
- [Versioning and support](versioning.md) — semantic versioning, release
  cadence and long-term support.
- [Audit and ecosystem readiness](audit_and_ecosystem.md) — reproducible
  evidence and external actions that require a human maintainer.

## Project policies

- [Security policy](https://github.com/rroblf01/foundry/blob/main/SECURITY.md)
- [Contributing](https://github.com/rroblf01/foundry/blob/main/CONTRIBUTING.md)
- [Code of Conduct](https://github.com/rroblf01/foundry/blob/main/CODE_OF_CONDUCT.md)
