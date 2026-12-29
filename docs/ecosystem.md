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
| `sessions`, `middleware`, `cache` | session stores, HTTP middleware, cache backends and tiered cache |
| `redis` | pooled RESP2 client, Pub/Sub, Lua scripts and locks |
| `observability` | OTLP exporter, stats handler and metrics |
| `jobs` | persistent queue, workers, schedules and singleton leases |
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
- **Realtime/messaging**: implement `channels.Broker` for another pub/sub
  transport and connect it with `Hub.Connect`; `PostgresBroker` and
  `RedisBroker` are built in. `channels.Presence` also ships in-memory, Redis
  and SQL implementations.
- **Social auth**: wrap any OAuth2/OIDC provider with `auth.SocialProvider`
  and mount `auth.SocialLoginHandlers`; Google and GitHub presets are built in.
- **Search**: compose portable helpers with your engine's index; custom
  queries can use `orm.Raw` after validating schema field names.
- **Admin data exchange**: use `admin.ExportCSV`/`ImportCSV` and their HTTP
  handlers behind your own authorization middleware.
- **Databases**: implement `db.DB`/`db.Dialect` and register the engine in
  `orm` if it needs settings wiring.
- **Checks**: `checks.Register` for project-specific diagnostics.

## Optional integration modules

The core module keeps zero external dependencies (`deps_test.go` enforces an
empty `require` section). Integrations with the wider Go ecosystem—official
OpenTelemetry exporters, cloud SDKs, NATS or other messaging clients, templ
rendering, pprof handlers or third-party migration tools—should live in
**separate Go modules** that import Foundry and expose adapters through the interfaces above.
This keeps the core's supply chain and release cadence independent while
allowing applications to compose standard Go packages around it. Foundry
handlers are ordinary `http.Handler`s, so standard `net/http` middleware,
`http.ServeMux`, `httptest` and `net/http/pprof` can be mixed with routes.

## Release and compatibility

- The 2.x line used the frozen `/v2` module path; the current 3.x line uses `/v3`.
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
