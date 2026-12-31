---
description: Foundry.Settings reference, SQLite/PostgreSQL/MySQL databases, middleware, templates, security, email and cache.
---

# Configuration (`settings.go`)

All project configuration lives in `foundry.Settings`, typically `settings.go`. `foundry.Configure` validates the values and applies default values; `foundry.Execute(Settings)` is called automatically on startup.

## Reference of `foundry.Settings`

### Core

| Field | Type | Description |
| --- | --- | --- |
| `SecretKey` | `string` | Sign sessions, CSRF and reset tokens. Mandatory; minimum 32 characters if `Debug=false`. |
| `Debug` | `bool` | Detailed error pages and development behavior. Should be `false` in production. |
| `AllowedHosts` | `[]string` | Hosts accepted by the server; invalid `Host` headers receive HTTP 400. With `Debug=true` and an empty list, `localhost`, `127.0.0.1` and `[::1]` are allowed. Entries may be exact hostnames, a leading-dot suffix (`.example.com`) or `*`. |
| `InstalledApps` | `[]string` | App import routes; must be imported into `main` to register. |
| `Databases` | `map[string]Database` | Connections by alias; `"default"` is mandatory. |
| `Middleware` | `[]Middleware` | Middleware applied from the outside in. |
| `Templates` | `[]TemplateDir` | Template directories; `AppDirs` activates `<app>/templates`. |
| `RootHandler` | `http.Handler` | Project root handler, normally the URL router built with `foundry.Patterns`. |
| `Drain` | `DrainController` | Optional graceful-shutdown controller shared with `serve`, readiness checks and streams; `nil` lets `serve` create an internal one. |
| `DefaultAutoField` | `string` | Automatic primary key field type; defaults to `BigAutoField`. |

### Internationalization and localization

| Field | Description |
| --- | --- |
| `TimeZone` | IANA zone, for example `Europe/Madrid`; by default `UTC`. |
| `UseTZ` | Saves timestamps in UTC and converts them for display. |
| `LanguageCode` | Default language, for example `es` or `en-us`. |
| `LocalePaths` | Directories with `<locale>/LC_MESSAGES/*.po`/`.mo` that are loaded on setup (or lazily). If it is empty the commands use `locale` by default, but the runtime does not load catalogs automatically. |

### Static

| Field | Description |
| --- | --- |
| `StaticURL` | URL prefix, default `/static/`. |
| `StaticRoot` | `collectstatic` output directory, default `staticfiles`. |
| `StaticFilesDirs` | Extra directories searched before the `static/` of the apps. |

### Email

| Field | Description |
| --- | --- |
| `EmailBackend` | `console` (default), `smtp` or `locmem`. |
| `EmailHost`, `EmailPort`, `EmailUsername`, `EmailPassword` | SMTP configuration. |
| `EmailUseTLS`, `EmailUseSSL` | STARTTLS or implicit TLS. |
| `EmailTimeout` | Connection/IO timeout; 0 uses 10s. |
| `DefaultFromEmail` | Default sender. |
| `EmailFailSilently` | Ignore email delivery errors. |

### Authentication and security

| Field | Description |
| --- | --- |
| `AuthenticationBackends` | Backends by name, tested in order; empty uses `ModelBackend`. |
| `SessionCookieSecure`, `CSRFCookieSecure` | They mark cookies as `Secure`. |
| `LoginRateLimit`, `LoginRateWindow` | Failed attempts by user/IP and window; 0 disables. |
| `PasswordResetRateLimit`, `PasswordResetRateWindow` | Reset request limit; 0 uses 5/hour, negative disables. |
| `SecurityHSTSSeconds`, `SecurityHSTSIncludeSubdomains`, `SecurityHSTSPreload` | HSTS header. |
| `SecuritySSLRedirect`, `SecuritySSLRedirectStatus`, `SecuritySSLRedirectExempt` | Redirect to HTTPS. |
| `SecurityXFrameOptions`, `SecurityReferrerPolicy`, `SecurityContentSecurityPolicy` | Browser headers. `"-"` skips `X-Frame-Options` or `Referrer-Policy`; an empty CSP disables the header and `{{nonce}}`/`$NONCE` generates one nonce per request. |

### Cache

| Field | Description |
| --- | --- |
| `CacheBackend` | `locmem` (default), `file`, `database`, `memcached` or `redis`. |
| `CachePrefix`, `CacheVersion`, `CacheTimeout`, `CacheMaxEntries` | Prefix, version, TTL and maximum size. |
| `CacheLocation`, `CacheTable` | File cache directory and database table. |
| `CacheServers` | memcached/redis addresses (`127.0.0.1:11211`). Redis entries may be `redis://` or `rediss://` URLs (`redis://:pass@host:6379/1`). |
| `CacheUsername`, `CachePassword`, `CacheDB`, `CacheTLS`, `CachePoolSize` | Redis ACL authentication, database number, TLS and connection pool size. |
| `CacheDialTimeout`, `CacheReadTimeout`, `CacheWriteTimeout` | Redis connection/command timeouts (0 uses the client defaults). |

## Databases

```go title="settings.go"
Databases: map[string]foundry.Database{
    "default": {
        Engine:   foundry.EngineSQLite,
        Path:     "db.sqlite3", // ":memory:" for an in-memory database
    },
    "analytics": {
        Engine:   foundry.EnginePostgres,
        Name:     os.Getenv("DB_NAME"),
        User:     os.Getenv("DB_USER"),
        Password: os.Getenv("DB_PASSWORD"),
        Host:     os.Getenv("DB_HOST"),
        Port:     5432,
        Options:  map[string]string{"sslmode": "require"},
    },
    "legacy": {
        Engine:   foundry.EngineMySQL,
        Name:     "app",
        User:     "app",
        Password: os.Getenv("MYSQL_PASSWORD"),
        Host:     "127.0.0.1",
        Port:     3306,
        Options:  map[string]string{"tls": "true"},
    },
},
```

`foundry.Database` fields: `Engine`, `Name`, `User`, `Password`, `Host`, `Port`, `Path`, `Options`, `DSN`, `MaxOpenConns`, `MaxIdleConns`, `ConnMaxLifetime` and `TestName`. PostgreSQL `Options` also accept `prepared_statements` (`named`/`unnamed`/`disabled`/`pgbouncer`), `acquire_timeout`, `max_waiting`, `idle_timeout`, `statement_cache_size` and `application_name`; use `MaxOpenConns`/`MaxIdleConns`/`ConnMaxLifetime` for pooling, because `pool_max_conns`/`pool_max_idle`/`connect_timeout` are not forwarded to the driver. `EnginePostgres` accepts aliases `postgresql`/`pg`, `EngineMySQL` accepts `mariadb`, and `EngineSQLite` accepts `sqlite3`. The specific driver options go in `Options` (for example `sslmode` or `tls`). You can also use `DSN` with a `postgres://…` or `mysql://…` URL: normalizing the configuration fills in host, port, user, database name and `Options` without overwriting explicit fields.

## Middleware: recommended order

```go title="settings.go"
Middleware: []foundry.Middleware{
    middleware.Security{},             // headers and SSL redirect
    middleware.Session{Manager: sessionManager},
    middleware.CSRF{},
    middleware.Messages{},
    middleware.Authentication{},
},
```

The order matters: `Security` should go outside to add headers to all responses; `Session` must be executed before `Messages` and `Authentication`; `CSRF` protects mutations before they reach views and admin. You can add middleware such as `middleware.RateLimit{...}` or your own middleware with `Process(next http.Handler) http.Handler`. Helpers that return `func(http.Handler) http.Handler`, such as `sites.Middleware(...)`, `redirects.Middleware(...)`, `tenancy.Middleware(...)` or `audit.Middleware(...)`, must be wrapped with `foundry.MiddlewareFunc(...)` inside `Settings.Middleware`.

## Template engine

```go title="main.go"
engine := templates.New("templates")
engine.AppDirs = true
engine.StaticURL = Settings.StaticURL
engine.StaticManifest = manifest // opcional, de collectstatic --hashed
engine.ContextProcessors = []templates.ContextProcessor{...}
engine.FragmentCache = cache.NewLocMemCache("") // optional: enables {% cache %}
engine.FragmentCachePrefix = "app"              // defaults to "foundry:template"
views.Engine = engine
URLs.SetURLResolver(engine)
```

`engine.AppDirs = true` searches for `<app>/templates` in all registered apps. Context processors run on each `views.Render`; the view's explicit data takes priority. `Engine.FragmentCache` and `Engine.FragmentCachePrefix` enable the `{% cache %}` fragment cache tag.

Beyond `Settings.CacheBackend`, you can build an L1/L2 cache with `cache.NewTieredCache(local, remote)` (`Promote`, `StrictL2`, `SubscribeInvalidation` with a Redis client and `GetOrSetDistributed` with locks plus local singleflight) and bound `LocMemCache.MaxBytes` with LRU eviction. See [Services](services.md) and [Templates](guias/plantillas-vistas.md).

## Example: development vs production

=== "Development"

    ```go title="settings.go"
    Debug: true,
    Databases: map[string]foundry.Database{
        "default": {Engine: foundry.EngineSQLite, Path: "db.sqlite3"},
    },
    EmailBackend: "console",
    CacheBackend: "locmem",
    ```

=== "Production"

    ```go title="settings.go"
    SecretKey:    os.Getenv("FOUNDRY_SECRET_KEY"),
    Debug:        false,
    AllowedHosts: []string{"app.example.com"},
    Databases: map[string]foundry.Database{
        "default": {
            Engine:   foundry.EnginePostgres,
            Name:     os.Getenv("DB_NAME"),
            User:     os.Getenv("DB_USER"),
            Password: os.Getenv("DB_PASSWORD"),
            Host:     os.Getenv("DB_HOST"),
            Port:     5432,
            Options:  map[string]string{"sslmode": "require"},
        },
    },
    SessionCookieSecure: true,
    CSRFCookieSecure:    true,
    LoginRateLimit:      10,
    LoginRateWindow:     time.Minute,
    EmailBackend:        "smtp",
    CacheBackend:        "database",
    ```

## Check

```bash title="Terminal"
go run . check
go run . check --deploy
go run . check --tag models --fail-level WARNING
go run . check --list-tags
```

`check --deploy` must be run in CI before deploying: validates secrets, `Debug=false`, HSTS, secure cookies, SSL redirect and security headers. Registered admin and app checks are also part of `check`. List check IDs in `Settings.SilencedSystemChecks`
to hide them.
