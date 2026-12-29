---
description: Foundry internal architecture: layers, request cycle, ORM and IR, SQLite/PostgreSQL/MySQL engines, templates, migrations, admin and performance.
---

# Internal architecture

This page explains how Foundry's internals are organized. It is useful for contributing to the framework, debugging performance issues, or understanding why the module has no external dependencies.

## Package map

```text
github.com/rroblf01/foundry/v3
├── foundry.go, production.go, runserver.go, health.go   public facade and servers
├── conf/, apps/, checks/                                 settings, apps and system checks
├── web/, middleware/, views/, templates/, forms/         HTTP, views, templates and forms
├── orm/, internal/query/                                 generic ORM → query IR → SQL compiler
├── db/ (sqlite/, postgres/, mysql/)                      drivers and engines
├── migrations/                                           autodetector, codegen, executor
├── contrib/ (admin, auth, sites, redirects, ...)         Django-style apps
├── api/ (OpenAPI + embedded Swagger UI)                  JSON API and docs
├── graphql/, channels/ (hub, SSE, WebSocket, brokers)    GraphQL and realtime
├── jobs/, email/, files/, cache/, redis/, search/        application services and Redis client
├── i18n/, formats/, timezone/                            localization
├── oauth/, tenancy/, audit/, plugins/, signals/          SaaS and extensions
└── shell/, internal/cli/, internal/scaffold/             commands and generators
```

## Starting an application

1. `main.go` imports the app (its `init()` register models and admins in the `orm`/`apps` global registry).
2. `foundry.Execute(Settings)` validates settings with `conf.Configure`, loads i18n catalogs and dispatches the command (`migrate`, `runserver`, `serve`, `shell`…).
3. `runserver`/`serve` mounts `Settings.RootHandler`, applies middleware from the outside in, and serves statics.
4. `views.Engine` and `URLs.SetURLResolver(engine)` connect `{% url %}` and template rendering.

## Cycle of an HTTP request

```text
http.Server → limitRequestBody → middleware[0..N] → ServeMux (/static) → web.Router
  → route and parameter matching → Hooks.View → view → template/JSON/stream
  → middleware in reverse → response
```

- **Router:** compiles patterns to regex and segments; `Reverse` builds URLs and integrates into the template engine.
- **Request:** wraps `*http.Request` with `Params` and typed helpers.
- **Hooks:** `web.Hooks` allow short circuiting, modifying responses, capturing panics and changing the template/context before rendering.
- **Streaming:** `web.IsStreamingRequest` detects `Accept: text/event-stream`, `Upgrade` or `web.WithStreaming(ctx)`; Sessions and middleware must pass `Flusher`/`Hijacker` without buffering.

## ORM and query compiler

`orm` does not manually concatenate SQL: `QuerySet[T]`s construct an IR on `internal/query` with expressions (`Column`, `Value`, `Cmp`, `And`, `Or`, `Bin`, `Func`, `Window`, `Case`, `JSONExtract`, `DateAdd`, etc.).

```text
foundry.Objects[Post]().Filter("Published", true).OrderBy("-Created")
  → query.Select{Columns, From, Where, OrderBy, Limit, ...}
      ├── PostgreSQL/MySQL: query.Compile(dialect, stmt) → SQL + args
      └── SQLite: db/sqlite.ExecSelect(stmt) → native IR executor
```

- **PostgreSQL/MySQL:** the dialect has `Placeholder`, `QuoteIdent`, `SupportsReturning`, `LikeOperator`; the compiler generates SQL with markers and the driver executes.
- **SQLite:** `db/sqlite` implements pager, B-tree, WAL/journal, SQL parser and a SELECT (joins, aggregates, windows, CTE, set ops) runner on IR; the ORM uses `ExecSelect` directly and avoids the SQL parser when it can.
- **Scanning:** `scanFields`/`scanValues` map rows to fields; special types (`SetDatabaseValue`, `time.Time`, JSON, arrays, geometry) have their own converters. `Model.meta` allows calling `Save`/`Delete`/`RefreshFromDB` from the struct.
- **Performance:** compiled template expressions and cached field-access plans, copy-on-write querysets, cached scan plans, write-invalidated SQLite row cache (2048 rows/32 tables), pooled buffers and optional query observation (`orm.SetQueryObserver`). See [Improvements](improvements/index.md) and [Benchmark](benchmark.md).

## Database engines

| Backend | Implementation |
| --- | --- |
| SQLite | Native in `db/sqlite`, without cgo: pager, B-tree, records, overflow, UTF-16, WAL, rollback journal, freelist, VACUUM/ANALYZE, DDL/DML and SELECT executor. |
| PostgreSQL | Wire protocol v3, SCRAM-SHA-256/MD5, TLS, pool with `Stats()`, prepared statements, COPY text/binary, LISTEN/NOTIFY, cancellation and extended types (arrays, JSONB, UUID, INET, hstore, citext, ltree, vector, PostGIS). |
| MySQL/MariaDB | Own text protocol, `mysql_native_password` and `caching_sha2_password` (fast/full with RSA/TLS), configurable TLS, pool and transactions. |

PostgreSQL/GIS fields live in `contrib/postgres` and `contrib/gis` and migrations translate tags to native types or to `TEXT`/JSON on backends that don't support them.

## Templates

- Own lexer and parser (`templates/lexer.go`, `parser.go`) generate nodes (`textNode`, `varNode`, `forNode`, `blockNode`, `includeNode`, `*cycleNode`, etc.).
- `extends`/`block` resolve inheritance by chaining blocks; `include` loads the cached template.
- Rendering uses bound `context` and cached reflection field access; HTML autoescaping by default and `SafeString` as explicit escaping.
- Loops reuse containers and skip `forloop` if the template doesn't use it; dates are parsed/formatted with bounded caches (4096 entries).

## Migrations and admin

- **Migrations:** `migrations.Detect` compares registered models with the reconstructed state of the graph; `migrations.GenerateWithDependencies` (and `GenerateRunPythonStub`/`GenerateSquashed`) writes Go files; `migrations.ApplyWithOptions` executes operations with transaction, lock in `foundry_migration_lock`, recorder in `foundry_migrations`, lint and optimizer (names, alterations, squash).
- **Admin:** `contrib/admin` wraps the ORM/ModelForm with one registry per site (`AdminSite`), generates the HTML of the changelist/form/inlines/history, validates options with `admin.E*` checks and applies permissions and dynamic hooks. Its HTML is compatible with `tools/a11y` (Playwright + axe).

## Realtime, plugins and extensibility

- `channels.Hub` is a per-process pub/sub hub with buffered channels; `Subscription.Close` unsubscribes. SSE and WebSocket are HTTP handlers on the hub; WebSocket implements RFC 6455 and validates `Origin`. Multi-instance setups connect the hub to `channels.RedisBroker`/`PostgresBroker`, and `channels.Presence`, SSE `ReplayBuffer`, `jobs.Singleton` and `web.Drain` cover presence, reconnect, single-instance jobs and graceful shutdown.
- `plugins.Registry` handles registration, configuration loading, `Init`/`Start`/`Stop` ordering, middleware, routes and hooks.
- `signals.PreSave.Connect(receiver)`, `signals.PostSave.Connect(...)` and similar calls register receivers; `contrib/auth` adds its own signals such as `auth.UserLoginFailed`. Receiver errors are propagated or logged as appropriate.
- `checks.Register` adds checks by namespace (`acme.W001`); they run with `check`.

## Where to contribute

| Objective | Main routes |
| --- | --- |
| Add a feature to the framework | corresponding package (`orm/`, `web/`, `forms/`, `contrib/...`) + tests. |
| Add a CLI command | `internal/cli` or domain package with `cli.Register`. |
| Add a contrib app | `contrib/<name>/` with `docs/...`, checks and tests. |
| Spanish documentation | `docs-es/` and `mkdocs.yml`; rebuild `site/` with `mkdocs build --strict`. |
| English documentation | `docs/*.md`; update `docs_test.go` if you add mandatory guides. |

See also [Edit documentation](contribuir.md) and [guides](guias.md) for examples of using each layer.
