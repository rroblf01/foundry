# Foundry documentation

Foundry is a Django-inspired web framework for Go: a typed ORM, migrations, an
automatic admin, forms, templates, authentication, a JSON API, background jobs,
realtime channels, observability and deployment tooling in a single module with
**zero third-party dependencies**.

This is the English documentation. Each release is published in its own
versioned directory under `/en/<version>/`; use the version menu in the banner
to switch releases.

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
