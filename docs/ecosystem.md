# Ecosystem and package map

Foundry is a single module with no external dependencies. This page maps the
packages and the extension points intended for third-party code.

## Core packages

| Package | Purpose |
|---|---|
| `foundry` | settings, commands, lifecycle, top-level helpers |
| `orm` | models, queries, aggregates, transactions |
| `migrations` | autodetection, graph, squash, execution |
| `forms` | fields, ModelForm, formsets, uploads |
| `templates` | inheritance, tags/filters, static, context processors |
| `views` | shortcuts, generic CRUD, pagination |
| `web` | router, requests, middleware, streaming |
| `contrib/admin` | admin sites, checks, history, actions |
| `contrib/auth` | users, permissions, hashers, TOTP, object permissions |
| `api` | serializers, ViewSets, router, JWT, OpenAPI |
| `jobs` | persistent queue, workers, schedules |
| `search` | portable and PostgreSQL full-text search |
| `audit` | append-only audit log and middleware |
| `tenancy` | request-scoped tenant helpers |
| `oauth` | OAuth2/OIDC authorization-code flow |
| `channels` | rooms, SSE, WebSocket |
| `plugins` | plugin registry, hooks, lifecycle |
| `db/sqlite`, `db/postgres`, `db/mysql` | built-in database backends |

## Extension points

- **Applications**: `apps.Register` with templates, static files and admin.
- **Plugins**: `plugins.Registry` for routes, middleware, hooks and lifecycle.
- **Admin**: dynamic hooks, `TypedHooks[T]`, inlines, actions, checks.
- **Templates**: `RegisterTag`, `RegisterFilter`, context processors.
- **API**: custom serializers and ViewSet permissions.
- **Storage/email**: implement `files.Storage` or `email.Backend`.
- **Databases**: implement `db.DB`/`db.Dialect` and register the engine in
  `orm` if it needs settings wiring.
- **Checks**: `checks.Register` for project-specific diagnostics.

## Release and compatibility

- The 2.x/3.x lines follow semantic versioning on the frozen `/v2` module path.
- Deprecated identifiers carry `Deprecated:` comments and a removal version.
- CI gates: race, coverage floor, SQLite/PostgreSQL/PostGIS/MySQL, fuzz, a11y,
  examples and benchmark smoke.
- Third-party code should prefer the public packages above; `internal/...` is
  not part of the compatibility contract.

## Getting involved

- Use `docs/cookbook.md` for common patterns.
- Report bugs with a minimal reproduction and the `foundry version` output.
- Add tests for new checks, plugins and database backends.
- Keep patches dependency-free; vendored code must include its license and be
  listed in `THIRD_PARTY_NOTICES.md`.
