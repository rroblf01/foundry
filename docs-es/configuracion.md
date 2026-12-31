---
description: Referencia de foundry.Settings, bases de datos SQLite/PostgreSQL/MySQL, middleware, plantillas, seguridad, email y caché.
---

# Configuración (`settings.go`)

Toda la configuración del proyecto vive en `foundry.Settings`, normalmente en `settings.go`. `foundry.Configure` valida los valores y aplica valores por defecto; `foundry.Execute(Settings)` la llama automáticamente al arrancar.

## Referencia de `foundry.Settings`

### Núcleo

| Campo | Tipo | Descripción |
| --- | --- | --- |
| `SecretKey` | `string` | Firma sesiones, CSRF y tokens de reset. Obligatorio; mínimo 32 caracteres si `Debug=false`. |
| `Debug` | `bool` | Páginas de error detalladas y comportamiento de desarrollo. Debe ser `false` en producción. |
| `AllowedHosts` | `[]string` | Hosts aceptados por el servidor; un `Host` inválido recibe HTTP 400. Con `Debug=true` y lista vacía se permiten `localhost`, `127.0.0.1` y `[::1]`. Admite hostnames exactos, sufijo con punto inicial (`.example.com`) o `*`. |
| `InstalledApps` | `[]string` | Rutas de importación de las apps; deben estar importadas en `main` para registrarse. |
| `Databases` | `map[string]Database` | Conexiones por alias; `"default"` es obligatoria. |
| `Middleware` | `[]Middleware` | Middleware aplicado de fuera hacia dentro. |
| `Templates` | `[]TemplateDir` | Directorios de plantillas; `AppDirs` activa `<app>/templates`. |
| `RootHandler` | `http.Handler` | Router raíz devuelto por `URLs`. |
| `Drain` | `DrainController` | Controlador de apagado ordenado opcional compartido con `serve`, readiness y streams; si es `nil`, `serve` crea uno interno. |
| `DefaultAutoField` | `string` | Tipo de PK automática; por defecto `BigAutoField`. |

### Internacionalización y localización

| Campo | Descripción |
| --- | --- |
| `TimeZone` | Zona IANA, por ejemplo `Europe/Madrid`; por defecto `UTC`. |
| `UseTZ` | Guarda timestamps en UTC y los convierte para mostrar. |
| `LanguageCode` | Idioma por defecto, por ejemplo `es` o `en-us`. |
| `LocalePaths` | Directorios con `<locale>/LC_MESSAGES/*.po`/`.mo` que se cargan al configurar (o de forma perezosa). Si está vacío los comandos usan `locale` por defecto, pero el runtime no carga catálogos automáticamente. |

### Estáticos

| Campo | Descripción |
| --- | --- |
| `StaticURL` | Prefijo URL, por defecto `/static/`. |
| `StaticRoot` | Directorio de salida de `collectstatic`, por defecto `staticfiles`. |
| `StaticFilesDirs` | Directorios extra buscados antes que los `static/` de las apps. |

### Email

| Campo | Descripción |
| --- | --- |
| `EmailBackend` | `console` (por defecto), `smtp` o `locmem`. |
| `EmailHost`, `EmailPort`, `EmailUsername`, `EmailPassword` | Configuración SMTP. |
| `EmailUseTLS`, `EmailUseSSL` | STARTTLS o TLS implícito. |
| `EmailTimeout` | Timeout de conexión/IO; 0 usa 10 s. |
| `DefaultFromEmail` | Remitente por defecto. |
| `EmailFailSilently` | Ignora errores de envío. |

### Autenticación y seguridad

| Campo | Descripción |
| --- | --- |
| `AuthenticationBackends` | Backends por nombre, probados en orden; vacío usa `ModelBackend`. |
| `SessionCookieSecure`, `CSRFCookieSecure` | Marcan las cookies como `Secure`. |
| `LoginRateLimit`, `LoginRateWindow` | Intentos fallidos por usuario/IP y ventana; 0 desactiva. |
| `PasswordResetRateLimit`, `PasswordResetRateWindow` | Límite de solicitudes de reset; 0 usa 5/hora, negativo desactiva. |
| `SecurityHSTSSeconds`, `SecurityHSTSIncludeSubdomains`, `SecurityHSTSPreload` | Cabecera HSTS. |
| `SecuritySSLRedirect`, `SecuritySSLRedirectStatus`, `SecuritySSLRedirectExempt` | Redirección a HTTPS. |
| `SecurityXFrameOptions`, `SecurityReferrerPolicy`, `SecurityContentSecurityPolicy` | Cabeceras de navegador. `"-"` omite `X-Frame-Options` o `Referrer-Policy`; una CSP vacía desactiva la cabecera y `{{nonce}}`/`$NONCE` genera un nonce por petición. |

### Caché

| Campo | Descripción |
| --- | --- |
| `CacheBackend` | `locmem` (por defecto), `file`, `database`, `memcached` o `redis`. |
| `CachePrefix`, `CacheVersion`, `CacheTimeout`, `CacheMaxEntries` | Prefijo, versión, TTL y tamaño máximo. |
| `CacheLocation`, `CacheTable` | Directorio de la caché de archivo y tabla de la de base de datos. |
| `CacheServers` | Direcciones de memcached/redis (`127.0.0.1:11211`). Las entradas Redis pueden ser URLs `redis://` o `rediss://` (`redis://:pass@host:6379/1`). |
| `CacheUsername`, `CachePassword`, `CacheDB`, `CacheTLS`, `CachePoolSize` | Autenticación ACL, base de datos, TLS y tamaño del pool de conexiones Redis. |
| `CacheDialTimeout`, `CacheReadTimeout`, `CacheWriteTimeout` | Timeouts de conexión/comandos Redis (0 usa los valores por defecto del cliente). |

## Bases de datos

```go title="settings.go"
Databases: map[string]foundry.Database{
    "default": {
        Engine:   foundry.EngineSQLite,
        Path:     "db.sqlite3", // ":memory:" para memoria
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

Campos de `foundry.Database`: `Engine`, `Name`, `User`, `Password`, `Host`, `Port`, `Path`, `Options`, `DSN`, `MaxOpenConns`, `MaxIdleConns`, `ConnMaxLifetime` y `TestName`. Las `Options` de PostgreSQL aceptan también `prepared_statements` (`named`/`unnamed`/`disabled`/`pgbouncer`), `acquire_timeout`, `max_waiting`, `idle_timeout`, `statement_cache_size` y `application_name`; usa los campos `MaxOpenConns`/`MaxIdleConns` (y `ConnMaxLifetime`) para el pool, ya que `pool_max_conns`/`pool_max_idle`/`connect_timeout` no se reenvían al driver. `EnginePostgres` acepta alias `postgresql`/`pg`, `EngineMySQL` acepta `mariadb` y `EngineSQLite` acepta `sqlite3`. Las opciones específicas del driver van en `Options` (por ejemplo `sslmode` o `tls`). También puedes usar `DSN` con una URL `postgres://…` o `mysql://…`: al normalizar la configuración rellena host, puerto, usuario, base y `Options` sin pisar campos explícitos.

## Middleware: orden recomendado

```go title="settings.go"
Middleware: []foundry.Middleware{
    middleware.Security{},             // cabeceras y redirección SSL
    middleware.Session{Manager: sessionManager},
    middleware.CSRF{},
    middleware.Messages{},
    middleware.Authentication{},
},
```

El orden importa: `Security` debe ir fuera para añadir cabeceras a todas las respuestas; `Session` debe ejecutarse antes que `Messages` y `Authentication`; `CSRF` protege mutaciones antes de que lleguen a vistas y admin. Puedes añadir middleware como `middleware.RateLimit{...}` o middleware propio con `Process(next http.Handler) http.Handler`. Los helpers que devuelven `func(http.Handler) http.Handler`, como `sites.Middleware(...)`, `redirects.Middleware(...)`, `tenancy.Middleware(...)` o `audit.Middleware(...)`, se envuelven con `foundry.MiddlewareFunc(...)` para entrar en `Settings.Middleware`.

## Engine de plantillas

```go title="main.go"
engine := templates.New("templates")
engine.AppDirs = true
engine.StaticURL = Settings.StaticURL
engine.StaticManifest = manifest // opcional, de collectstatic --hashed
engine.ContextProcessors = []templates.ContextProcessor{...}
engine.FragmentCache = cache.NewLocMemCache("") // opcional: habilita {% cache %}
engine.FragmentCachePrefix = "app"              // por defecto "foundry:template"
views.Engine = engine
URLs.SetURLResolver(engine)
```

`engine.AppDirs = true` busca `<app>/templates` en todas las apps registradas. Los procesadores de contexto se ejecutan en cada `views.Render`; los datos explícitos de la vista tienen prioridad. `Engine.FragmentCache` y `Engine.FragmentCachePrefix` activan la caché de fragmentos `{% cache %}`.

Además de los backends de `Settings.CacheBackend`, puedes construir una caché L1/L2 con `cache.NewTieredCache(local, remoto)` (`Promote`, `StrictL2`, `SubscribeInvalidation` con un cliente Redis y `GetOrSetDistributed` con locks y singleflight local) y acotar `LocMemCache.MaxBytes` con evicción LRU. Consulta [Servicios](guias/servicios.md) y [Plantillas](guias/plantillas-vistas.md).

## Ejemplo: desarrollo frente a producción

=== "Desarrollo"

    ```go title="settings.go"
    Debug: true,
    Databases: map[string]foundry.Database{
        "default": {Engine: foundry.EngineSQLite, Path: "db.sqlite3"},
    },
    EmailBackend: "console",
    CacheBackend: "locmem",
    ```

=== "Producción"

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

## Comprobación

```bash title="Terminal"
go run . check
go run . check --deploy
go run . check --tag models --fail-level WARNING
go run . check --list-tags
```

`check --deploy` debe ejecutarse en CI antes de desplegar: valida secretos, `Debug=false`, HSTS, cookies seguras, redirección SSL y cabeceras de seguridad. Los checks de admin y de apps registrados también forman parte de `check`. Para ocultar un check, añade su ID a `Settings.SilencedSystemChecks`.
