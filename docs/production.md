# Production guide

This guide describes a safe Foundry deployment. It assumes a Go binary built
from a project using the repository's standard library-only module.

## 1. Configuration

Keep settings in code and secrets in the environment:

```go
settings := foundry.Settings{
    SecretKey:      os.Getenv("FOUNDRY_SECRET_KEY"),
    Debug:          false,
    AllowedHosts:   []string{"example.com"},
    Databases: map[string]foundry.Database{
        "default": {Engine: foundry.EnginePostgres, DSN: os.Getenv("DATABASE_URL")},
    },
    TimeZone:     "UTC",
    UseTZ:        true,
    LanguageCode: "en-us",
    StaticURL:    "/static/",
    StaticRoot:   "staticfiles",
}
```

Build the production binary with the `production` tag so development-only
management commands (`runserver`, `testserver`, `test`, `dbshell` and `shell`)
are excluded from the compiled artifact:

```sh
go build -trimpath -tags production -ldflags="-s -w" -o foundry .
```

Validate the configuration and security checks before starting:

```sh
go run . check --deploy
```

The deploy checks cover secret keys, debug mode, HSTS, secure cookies, SSL
redirects and related headers.

## 2. Serving

When `foundry serve` runs in a container with a finite cgroup v2 (`memory.max`)
or v1 (`memory.limit_in_bytes`) limit, it automatically sets the Go soft memory
limit (`debug.SetMemoryLimit`) to 90% of that limit. The setting is skipped when
`GOMEMLIMIT` or `GOGC` is set explicitly, when the runtime already has a soft
limit, or when the cgroup has no finite limit. Set `GOMEMLIMIT` to opt out or
tune the value manually.

Use the production server instead of `runserver`:

```sh
foundry serve --addr :8443 --tls-cert /etc/tls/fullchain.pem --tls-key /etc/tls/key.pem
```

`serve` provides TLS 1.2+, read/header/idle timeouts, graceful shutdown,
static-file serving and configurable middleware. Put a reverse proxy in front
when you need HTTP/2 termination, compression, WAF or multiple backends.

### Reverse proxy checklist

- Forward `Host`, `X-Forwarded-Proto` and `X-Forwarded-For`.
- Set `AllowedHosts` to the public hostnames.
- Enforce HTTPS at the proxy and keep `Security{SSLRedirect: true}` as a
  fallback.
- Do not buffer `/events/` or other streaming endpoints; Foundry preserves
  `Flusher`, `Hijacker`, `Pusher` and `ReaderFrom`.
- Cache `StaticURL` at the proxy/CDN; Foundry only serves it directly in
  development and when `serve` is configured to do so.

## 3. Database

- Use PostgreSQL or MySQL/MariaDB for production; run migrations as a separate
  deploy step:

  ```sh
  go run . migrate --plan
  go run . migrate
  go run . migrate --lint
  ```

- Take a backup before destructive migrations (`DeleteModel`, `RemoveField`).
  `migrate --lint` flags them, along with missing backfills and irreversible
  data migrations.
- Keep `TEST_DATABASE_URL` and `TEST_MYSQL_URL` out of production.
- MySQL/MariaDB use the built-in text-protocol driver (`EngineMySQL`, alias
  `mariadb`). It supports `mysql_native_password`, `caching_sha2_password`
  fast/full authentication (RSA key exchange or cleartext over TLS), and TLS
  transport modes `disable`, `prefer`, `require`/`skip-verify`, `verify-ca`
  and `verify-full`, or a custom `TLSConfig`. Set `tls=require` (or
  `tls=verify-full`) in the DSN; provide `servername` when the certificate name
  differs from the dial host. MySQL 8 full authentication is covered by a
  dedicated CI job.
- Use the connection pool defaults or tune `MaxOpenConns`/`MaxIdleConns` for
  your workload. `Pool.Stats()` exposes open/idle/in-use and wait metrics, and
  `observability.StatsHandler` reports them alongside heap/GC and cache stats.
- PostgreSQL prepared statements reuse binary decoding for common scalar types;
  `Pool.QueryBatch`/`ExecBatch` pipeline independent statements when a page
  issues several queries. Use `orm.AtomicRetry` for serialization/deadlock
  retries instead of process-wide mutexes.
- For PgBouncer transaction pooling set `prepared_statements=unnamed` (or
  `disabled`/`pgbouncer`) in PostgreSQL `Options`/DSN. Configure
  `acquire_timeout`, `max_waiting` and `idle_timeout` to bound the wait queue,
  and size the pool with `Database.MaxOpenConns`/`MaxIdleConns`; timeout and
  saturation errors map to HTTP 503 with `Retry-After`.
  Read replicas can use `orm.NewReadReplicaRouter` with health fallback,
  read-after-write windows, `WithPrimaryRead` and `AtomicWrite`/`AtomicOn`; see
  [PostgreSQL fields](postgres.md#6-pgbouncer-pool-pressure-and-read-replicas).
- Graceful drain: pass a `web.Drain` to `ProductionOptions` (or let `serve`
  create one), mount `ReadinessHandlerWithDrain`, and watch
  `web.DrainDone(r.Context())` in custom streams. On SIGTERM readiness returns
  503, SSE/WebSocket streams close, and in-flight HTTP requests finish within
  `ShutdownTimeout` before force-close.
- For online schema changes use `Concurrently: true` indexes (PostgreSQL),
  `migrate --lock-timeout`/`--statement-timeout` and
  `migrations.BatchedBackfill`; see [Migrations](migrations.md).
- Across multiple instances, use a shared session store, optional
  `auth.SetSessionVersioning(auth.NewCacheSessionVersionStore(sharedCache))`
  for global session revocation, and a byte-bounded cache such as
  `cache.NewTieredCache` with `SubscribeInvalidation`; see
  [Configuration](configuracion.md), [Services](services.md) and
  [Security and SaaS](security_saas.md).
- Enable `pg_trgm` or `pgvector` only when the features are used; create the
  extensions during provisioning, not on every request.

## 4. Observability

Wire the middleware in this order:

```go
handler = middleware.RequestID{}.Process(handler)
handler = middleware.AccessLog{Logger: slog.Default()}.Process(handler)
handler = exporter.Tracing().Process(handler)
handler = exporter.Metrics().Process(handler)
handler = middleware.Recoverer{}.Process(handler)
```

- `RequestID` propagates/generates `X-Request-ID`.
- `AccessLog` writes structured request lines.
- `Metrics` exposes Prometheus text at its handler.
- `Tracing` starts/finishes spans; connect it to your tracing backend.
- `foundry.HealthHandler` returns JSON and accepts a dependency check; `foundry.ReadinessHandler` runs named checks.
- `middleware.SlowQuery` logs slow queries and N+1 patterns in development;
  it is skipped in production unless `AllowInProduction` is set. Query arguments
  are always redacted. See [Observability](observability.md#5-query-observer-slow-queries-and-n1-detection).

Add your own database or queue check to the health endpoint and alert on it.

## 5. Security

- Set `SecretKey` from a secret manager; never commit it.
- Keep `Debug=false`; use `AllowedHosts`.
- Keep `Security{}` and the CSRF middleware enabled.
- Enable secure and HTTP-only cookies; session rotation on password change is
  built in. For immediate logout across replicas or cookie-only sessions,
  enable `auth.SessionVersioning` and call `auth.RevokeUserSessions`; see
  [Global session revocation](security_saas.md#global-session-revocation).
- Login and password-reset attempts are rate limited; the global rate limiter
  is available in `middleware`.
- CSP nonces are generated per request when the policy contains `{{nonce}}`
  or `$NONCE`.
- Use `Options.SensitiveFields` for secrets in the admin; they are masked in
  lists, read-only values and history, and omitted from snapshots.
- Keep admin `check` clean; treat `admin.E*` errors as deployment blockers.

## 6. Static files and email

```sh
go run . collectstatic --hashed --precompress
```

Collect into `StaticRoot` (`.gz` siblings let `serve` send compressed CSS/JS/JSON
with `Vary: Accept-Encoding`), then serve it from the proxy/CDN. For email, use the
SMTP backend with TLS and credentials from the environment; console and
locmem backends are for development and tests. Password-reset links use the
configured site URL; verify it is the public HTTPS hostname.

## 7. Backups and recovery

- Back up the database daily and before migrations.
- Back up uploaded files (`files.Storage`) separately; keep the storage path
  outside the release directory.
- Test restores, including migration rollback on a staging copy.
- History snapshots are stored in `admin_log_entry`; include the table in
  backups if audit/revert matters.
- Keep old binaries for rollback; migrations may not be backward compatible.

## 8. Deployment checklist

```
[ ] gofmt / go vet / go test -race clean
[ ] go run . check --deploy clean
[ ] migrations reviewed with --lint and --plan
[ ] database and file backups verified
[ ] TLS certificate and proxy headers configured
[ ] AllowedHosts and SecretKey set from environment
[ ] health endpoint and metrics scraped
[ ] rate limiting and CSP enabled
[ ] static files collected and served
[ ] admin sensitive fields and history snapshots reviewed
[ ] rollback binary and restore procedure tested
```

## 9. Capacity and limits

- The admin changelist is budgeted at two queries for a plain list, with
  `select_related` labels loaded per relation.
- Use `ListPerPage`, `ListMaxShowAll` and `ShowFullResultCount=false` for large
  tables.
- Batch bulk actions with `Action.BatchSize` to avoid huge transactions.
- Large uploads can stream directly to storage with `files.StreamToStorage`
  and forms' `BindStreamingRequest`.
- Benchmark with representative data; the repository includes a one-million
  row admin benchmark and ORM/form/migration benchmarks.

## 10. Upgrades

Read `CHANGELOG.md` and the relevant migration guide (`docs/migration_2.x_to_3.0.md`, `docs/migration_1.x_to_2.0.md`) before upgrading.
Upgrade in this order: staging database → application binary → migrations →
traffic. Keep the previous binary and a database backup until the new version
has served traffic successfully.
