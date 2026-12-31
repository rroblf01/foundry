---
description: Explicación completa de Foundry en español: arquitectura, módulos, decisiones de diseño y ejemplos de cada capa del framework.
---

# Documentación de Foundry

Explicación completa de la arquitectura, los módulos y las decisiones del framework. Cada sección enlaza con una guía práctica y muestra ejemplos con la ruta del archivo que corresponde crear o modificar.

## Mapa de archivos del framework

Antes de entrar en cada módulo, esta es la organización real del repositorio:

| Ruta | Contenido |
| --- | --- |
| `foundry.go`, `production.go`, `runserver.go` | API pública, servidor de producción y servidor de desarrollo. |
| `web/` | Router, `Request`, middleware/hooks, streaming, estáticos y shortcuts HTTP. |
| `templates/` | Motor de plantillas, parser, filtros, tags y renderizado. |
| `forms/` | Formularios, `ModelForm`, fieldsets, formsets y subidas. |
| `orm/` | Modelos, metadatos, QuerySet, lookups, expresiones, transacciones y routers. |
| `internal/query/` | IR de consultas y compilador SQL. |
| `db/` | Interfaz de base de datos, `Assign`, `sqlite/`, `postgres/` y `mysql/`. |
| `migrations/` | Detección de cambios, codegen y ejecutor de migraciones. |
| `contrib/admin/` | Panel de administración, changelist, formularios, inlines, historial y checks. |
| `contrib/auth/` | Usuarios, grupos, permisos, hashers, sesiones, TOTP, OAuth2/OIDC y reset. |
| `contrib/postgres/`, `contrib/gis/` | Campos PostgreSQL y PostGIS. |
| `contrib/{sites,redirects,flatpages,humanize,sitemaps,syndication,staticfiles}/` | Apps contrib de Django. |
| `api/` | Serializers, ViewSets, router, JWT, OpenAPI y Swagger UI embebida. |
| `channels/` | Hub de salas, SSE, WebSocket RFC 6455 con validación de `Origin`. |
| `jobs/`, `email/`, `files/`, `cache/`, `search/` | Servicios de aplicación. |
| `i18n/`, `formats/`, `timezone/` | Traducciones, formatos CLDR y zonas horarias. |
| `middleware/`, `observability/`, `health.go` | Seguridad, métricas, tracing OTLP y health checks. |
| `plugins/`, `signals/`, `audit/`, `tenancy/`, `oauth/` | Extensiones, señales y capas SaaS. |
| `shell/`, `internal/cli/`, `internal/scaffold/` | Shell interactivo, comandos y `startproject`/`startapp`. |
| `tools/` | Scripts de benchmark y utilidades de desarrollo. |
| `docs/` | Referencia interna y auditorías del repositorio. |
| `docs-es/` | Fuente Markdown en español de esta documentación (MkDocs). |
| `site/` | Sitio generado por `mkdocs build --strict` para GitHub Pages. |

## 1. Motivo y diseño

Foundry nace para responder a una pregunta concreta: ¿puede un equipo tener la productividad de Django sin el coste operativo de Python? La respuesta es un framework que replica las abstracciones que hacen útil a Django —modelos declarativos, migraciones, admin automático, formularios, autenticación y settings— pero las implementa en Go con genéricos, sin cgo y sin dependencias externas.

### Una sola dependencia: la biblioteca estándar

No hay `require` en `go.mod`. El motor SQLite, los clientes PostgreSQL y MySQL, los hashers modernos, BLAKE2b y scrypt viven en el módulo con licencias compatibles documentadas en `THIRD_PARTY_NOTICES.md`.

### Explícito y tipado

Las relaciones usan `orm.FK[T]`, los querysets `*orm.QuerySet[T]`, los formularios `*forms.ModelForm[T]` y las factories `*testcase.Factory[T]`. El compilador detecta errores antes de ejecutar.

### Un binario, cualquier destino

La aplicación compila estáticamente con `CGO_ENABLED=0`. Se puede ejecutar en un contenedor distroless, un servidor systemd o Kubernetes sin intérprete ni virtualenv.

### Ejemplo de referencia

```go title="main.go"
func main() {
    engine := templates.New("templates")
    engine.AppDirs = true
    views.Engine = engine
    URLs.SetURLResolver(engine)
    foundry.Execute(Settings)
}
```

## 2. Núcleo web

El paquete `web` implementa el router, `Request`, `Response`, middleware y hooks. Los patrones admiten convertidores `<int:id>`, `<slug:x>`, `<uuid:x>`, `<path:x>` y `<str:x>`. `web.Include` monta subrouters con espacios de nombres y `foundry.Patterns`/`foundry.Path` son atajos del paquete raíz.

- **Middleware y hooks:** `Hooks` permite cortocircuitar peticiones, mutar respuestas, capturar excepciones, ejecutar `process_view` y hooks conscientes de streaming/SSE/WebSocket (`Flusher`, `Hijacker`, `Pusher`, `ReaderFrom`).
- **Seguridad:** middleware HSTS, redirección SSL, `nosniff`, frame/referrer/CSP, nonces CSP por petición, CSRF, cookies seguras y limitación de tasa.
- **Observabilidad:** Request ID, access log estructurado, métricas con exposición Prometheus, tracing y recuperación de pánicos.
- **Vistas genéricas:** `CreateView`, `UpdateView`, `DeleteView`, `FormView`, `PaginatedListView`, `RedirectView`, archivos por fecha (`ArchiveIndexView`, `YearArchiveView`, `MonthArchiveView`, `DayArchiveView`, `TodayArchiveView`, `DateDetailView`) y paginación `Paginator`.
- **Shortcuts y testclient:** `render`, `redirect`, `get_object_or_404`, cliente HTTP de pruebas con cookies, redirecciones, CSRF y login de sesión.

[Guía de plantillas, vistas y estáticos →](guias/plantillas-vistas.md)

### Ejemplo de referencia

```go title="urls.go"
root := foundry.Patterns(
    foundry.Path("healthz", web.Adapt(foundry.LivenessHandler()), "healthz"),
    foundry.Path("blog/", Index, "blog_index"),
    foundry.Path("blog/<slug:slug>/", Detail, "blog_detail"),
    foundry.Include("admin/", admin.URLs()),
)
```

```go title="settings.go"
Middleware: []foundry.Middleware{
    middleware.Security{},
    middleware.Session{Manager: sessionManager},
    middleware.CSRF{},
    middleware.Messages{},
    middleware.Authentication{},
},
```

## 3. Plantillas

El motor de `templates` usa la sintaxis de Django: `{{ variable }}`, `{% if %}`, `{% for %}`, filtros, `{% extends %}`, `{% block %}`, `{% include %}`, `{% url %}` y `{% csrf_token %}`. El HTML se escapa por defecto y `|safe` marca contenido confiable.

- **Librerías reales:** `Engine.RegisterLibrary` y `{% load %}` (completo o `from libreria`) con alcance por plantilla y errores en tiempo de parseo.
- **Context processors:** funciones por petición para inyectar usuario, configuración o datos comunes.
- **Estáticos:** `{% static %}`, `collectstatic`, copias con hash, `staticfiles.json` y manifiesto integrado en `templates.Engine`.
- **Tags y filtros:** condicionales, ciclos, `now`, `firstof`, `widthratio`, `regroup`, `linebreaks`, `urlize`, `truncatechars`, `timesince` y docenas más; humanize añade `intcomma`, `intword`, `ordinal`, `apnumber`, `naturaltime` y `naturalday`.

### Ejemplo de referencia

```html title="templates/base.html"
<!doctype html>
<html lang="es">
<head><title>{% block title %}Mi sitio{% endblock %}</title></head>
<body>
  <nav><a href="{% url "blog_index" %}">Blog</a></nav>
  <main>{% block content %}{% endblock %}</main>
</body>
</html>
```

```html title="blog/templates/blog/index.html"
{% extends "base.html" %}
{% block title %}Posts{% endblock %}
{% block content %}
{% for post in posts %}
  <article>
    <h2><a href="{% url "blog_detail" post.Slug %}">{{ post.Title }}</a></h2>
    <p>{{ post.Created }}</p>
  </article>
{% empty %}
  <p>Sin publicaciones.</p>
{% endfor %}
{% endblock %}
```

## 4. Formularios

El paquete `forms` ofrece `Form` y `ModelForm[T]`, campos para todos los tipos del ORM, validación y limpieza, widgets, `ModelChoiceField`/`ModelMultipleChoiceField`, fechas y horas separadas, archivos multipart con validación de extensión/tamaño/dimensiones, y `FormSet`/`ModelFormSet`/`InlineFormSet` con formsets anidados.

- **Subida de archivos:** `FileField`/`ImageField` con almacenamiento en disco o memoria; `BindStreamingRequest` y `files.StreamToStorage` permiten subidas grandes sin cargar todo en memoria.
- **Localización:** mensajes y validaciones traducidos con el locale de la petición.
- **Admin:** los formularios del admin reutilizan las mismas reglas, permisos y widgets avanzados (autocomplete, raw-id, select multiple filtrado, radios, split datetime).

[Guía de formularios y validación →](guias/formularios.md)

### Ejemplo de referencia

```go title="blog/forms.go"
form := forms.New(
    forms.Char("Titulo", forms.Required()),
    forms.Text("Contenido", forms.Required()),
    forms.Boolean("Publicado"),
)
if err := form.BindRequest(r.Request); err != nil {
    web.BadRequest(w, r, "Formulario inválido")
}
if form.IsValid() {
    titulo := form.CleanedData()["Titulo"].(string)
    _ = titulo
}
```

## 5. ORM

El ORM usa un IR de consultas interno (`internal/query`) que el backend compila a SQL o ejecuta directamente en SQLite. Los modelos embeben `orm.Model` (o `foundry.Model`) y declaran campos mediante tags `foundry`: `CharField`, `TextField`, `Int`/`BigInt`/`Positive*`, `DecimalField`, `FloatField`, `BooleanField`, `DateField`, `DateTimeField`, `TimeField`, `DurationField`, `EmailField`, `URLField`, `SlugField`, `UUIDField`, `JSONField`, `BinaryField`, `FileField`, `ImageField`, relaciones FK/O2O/M2M, y extensiones PostgreSQL, vectoriales y GIS.

- **QuerySet:** `Filter`, `Exclude`, `FilterQ` con `Q`, `OrderBy`, `Limit`/`Offset`, `Distinct`, `Values`, `All`, `First`, `Get`, `Count`, `Exists`, `Delete`, `Update`, `Create`, `BulkCreate`, `BulkUpdate`, `GetOrCreate`, `UpdateOrCreate`.
- **Lookups:** `exact`, `iexact`, `contains`/`icontains`, `startswith`/`istartswith`, `endswith`/`iendswith`, `in`, `gt`/`gte`/`lt`/`lte`, `range`, `isnull`, `regex`, partes de fecha, `date`/`time`, traversal de relaciones (`Author__Name__icontains`) y M2M.
- **Expresiones y agregados:** funciones escalares, `Sum`/`Avg`/`Min`/`Max`/`Count`, agregados filtrados/estadísticos/booleanos/bit/percentil/`MODE`, `GROUPING SETS`/`ROLLUP`/`CUBE`, ventanas con `RANGE`/`GROUPS`/`EXCLUDE`, `LAG`/`LEAD`, truncado y aritmética de fechas.
- **Consultas avanzadas:** `SelectRelated`, `PrefetchRelated`, anotaciones, subqueries y `Exists`, `Union`/`Intersection`/`Difference`, `None`, `Iterator` por bloques, `Explain` y `SelectForUpdateOf`.
- **Transacciones y routers:** `orm.Atomic`/`InAtomic`, savepoints, `RegisterRouter` con `ReadDatabaseFor`/`WriteDatabaseFor`, `Routed`, `CreateRouted`/`SaveRouted`/`DeleteRouted`, alias explícitos y `SetDatabaseAlias`.
- **Integridad:** `unique`, `UniqueTogether`, constraints e índices nativos; SQLite aplica acciones FK `CASCADE`/`SET NULL`/`DEFAULT`/`RESTRICT`.

[Guía del ORM →](guias/modelos-orm.md)

### Ejemplo de referencia

```go title="blog/models.go"
type Post struct {
    foundry.Model
    Title     string    `foundry:"CharField,max_length=200,unique"`
    Slug      string    `foundry:"SlugField,unique"`
    Body      string    `foundry:"TextField,blank"`
    Published bool      `foundry:"BooleanField,default=false"`
    Created   time.Time `foundry:"DateTimeField,auto_now_add"`
}

func (Post) Meta() foundry.Meta {
    return foundry.Meta{TableName: "blog_posts", Ordering: []string{"-Created"}}
}
```

```go title="blog/views.go"
posts, err := foundry.Objects[Post]().
    Filter("Published", true).
    FilterQ(foundry.Q("Title__icontains", "go").Or(foundry.Q("Body__icontains", "go"))).
    OrderBy("-Created").
    Limit(20).
    All(ctx)
```

## 6. Bases de datos y drivers

La interfaz `db` define `DB`, `Querier`, `Rows`, `Tx`, `Dialect` y `db.Error`. Foundry incluye tres implementaciones completas:

### SQLite (nativo)

Implementación propia sin cgo: pager, B-tree, registros, páginas overflow, UTF-16, WAL, journal de rollback, freelist, VACUUM/ANALYZE, DDL/DML, parser SQL y ejecutor SELECT con joins, agregados, subqueries, CTEs recursivas y set ops. Ideal para desarrollo, pruebas y despliegues embebidos.

### PostgreSQL

Protocolo wire v3, SCRAM-SHA-256 y MD5, TLS, pool con métricas (`Stats`), transacciones, caché de sentencias preparadas, COPY texto/binario, LISTEN/NOTIFY, cancelación de consultas, tipos extendidos (arrays, UUID, INET, JSON/JSONB, hstore, citext, ltree, vector, PostGIS) y fallback a texto para tipos desconocidos. Operadores `pg_trgm` y `pgvector`, índices GIN/GiST/HNSW.

### MySQL / MariaDB

Cliente de protocolo de texto propio con `mysql_native_password` y `caching_sha2_password` (fast/full con RSA o TLS), TLS en modos `disable`/`prefer`/`require`/`verify-ca`/`verify-full` o `TLSConfig`, pool concurrente y transacciones.

En la parte alta, `contrib/postgres` aporta `ArrayField`, `HStoreField`, `RangeField` y lookups `@>`/`&&`; `contrib/gis` aporta `PointField`/`GeometryField` PostGIS, SRID, WKT/EWKT/EWKB y lookups espaciales; `contrib/contenttypes` mantiene identificadores estables de modelo.

[Guía de PostgreSQL y GIS →](guias/postgres-gis.md)

### Ejemplo de referencia

```go title="settings.go"
Databases: map[string]foundry.Database{
    "default": {Engine: foundry.EngineSQLite, Path: "db.sqlite3"},
    "replica": {Engine: foundry.EnginePostgres, Name: "app", Host: "db", Port: 5432,
        User: "app", Password: os.Getenv("DB_PASSWORD"), Options: map[string]string{"sslmode": "require"}},
},
```

## 7. Migraciones

El sistema de migraciones compara el esquema registrado con el estado reconstruido de los archivos y genera migraciones Go legibles. El ejecutor soporta todas las operaciones: crear/borrar modelos y campos, índices, constraints, `AlterField` con metadatos completos, `AlterUniqueTogether`, `AlterPrimaryKey`, `AlterOrderWithRespectTo`, `RunPython` (con `Backward`, `Elidable`, `Hints`, `Noop`) y `RunSQL` (con `ReverseSQL`).

- `makemigrations` con `--empty`, `--merge`, `--run-python`, `--squash`, `--no-optimize` y `--check`; optimizador profundo de renombres/alteraciones.
- `migrate` con `--plan`, `--fake`, `--fake-initial`, `--unapply`, `--rollback`, `--lint`; bloqueo por fila con TTL y `ErrLocked` para ejecuciones concurrentes.
- `showmigrations` con plan y grafo (dependencias, ciclos, ramas); `sqlmigrate` para previsualizar SQL; `optimizemigration` con `.bak`/`--check`.
- DDL por dialecto (SQLite, PostgreSQL, MySQL/MariaDB), incluidos tipos geometry/range/array/hstore y `bigserial`/`AUTO_INCREMENT`.

### Ejemplo de referencia

```bash title="Terminal"
go run . makemigrations
go run . showmigrations --graph
go run . migrate --plan
go run . migrate
go run . sqlmigrate blog 0001
```

## 8. Interfaz de administración

El paquete `contrib/admin` construye un panel completo a partir de los modelos registrados: dashboard con acciones recientes, changelist con búsqueda, filtros tipados y personalizados, orden por columnas incluidas calculadas, paginación, edición en línea, formularios add/change/delete, inlines editables/read-only/anidadas, acciones masivas con confirmación/preview/dry-run, historial con diffs y revert desde snapshots.

Los sitios son independientes (`NewSite`, `RegisterOn`, `URLs`, `Prefix`, `Ordering`), con temas, logo/favicon/RTL, etiquetas personalizadas, campos sensibles enmascarados, fieldsets `collapse`/`wide`/`extrapretty`/`tab`, y más de 80 checks `admin.E*` sincronizados con la matriz de paridad de Django 5.2.

[Guía completa del admin →](guias/admin.md)

### Ejemplo de referencia

```go title="blog/admin.go"
admin.Register[Post](admin.Options{
    VerboseName:  "Publicaciones",
    ListDisplay:  []string{"Title", "Slug", "Published", "Created"},
    ListFilter:   []string{"Published", "Created"},
    SearchFields: []string{"Title", "Body", "^Slug"},
    Ordering:     []string{"-Created"},
})
```

## 9. Autenticación y seguridad

`contrib/auth` ofrece `User`, `Group` y `Permission`, permisos automáticos por modelo, hashers PBKDF2, Argon2id, scrypt y bcrypt, backends de autenticación, vistas de login/logout, cambio de contraseña y recuperación con enlaces firmados y expiración, validadores de contraseña, rate limiting y señales de autenticación.

La capa de seguridad incluye sesiones en base de datos con hashes de contraseña para invalidar sesiones, CSRF, cookies seguras/HttpOnly, HSTS, CSP con nonce, redirección SSL, cabeceras de marco/referrer, TOTP (RFC 6238), OAuth2/OIDC con PKCE y verificación RSA de id_token, permisos por objeto, `audit.Log` y helpers multi-tenant.

[Guía de autenticación y seguridad →](guias/autenticacion.md)

### Ejemplo de referencia

```go title="urls.go"
root := foundry.Patterns(
    foundry.Path("accounts/login/", auth.LoginView, "login"),
    foundry.Path("accounts/logout/", auth.LogoutView, "logout"),
    foundry.Path("privado/", auth.LoginRequired(func(w http.ResponseWriter, r *web.Request) {
        user, _ := auth.CurrentUser(r)
        views.Render(w, r, "privado.html", foundry.D{"user": user})
    })),
)
```

## 10. API JSON

El paquete `api` implementa un layer estilo DRF: `NewSerializer[T]` con nombres snake_case, validación reutilizando `ModelForm`, `ViewSet[T]` con CRUD completo, router con rutas de colección/detalle, paginación (`page`/`page_size`), búsqueda `icontains`, ordenación permitida y filtros exactos tipados.

- **Autenticación:** `JWTAuth` HS256 con `sub`/`iat`/`exp`/`iss`, `StaticTokenAuth`, `RequireAuth` y `PrincipalFromContext`.
- **OpenAPI 3.0:** `Router.OpenAPI` y `OpenAPIHandler` generan paths, schemas, parámetros, respuestas de error y seguridad bearer; `Router.SwaggerUIHandler` añade una Swagger UI embebida y configurable con `Enabled`.
- **Formatos y límites:** negociación JSON/XML/YAML y API HTML navegable; `PUT` y `PATCH` conservan campos ausentes y las escrituras anidadas se ejecutan en transacción. Las relaciones de clave compuesta se serializan como arrays y las escrituras anidadas de clave compuesta usan endpoints propios.

[Guía de la API JSON →](guias/api.md)

### Ejemplo de referencia

```go title="urls.go"
router := api.NewRouter("api")
if err := router.Register("posts", viewset); err != nil {
    log.Fatal(err)
}
root := foundry.Patterns(
    foundry.Path("openapi.json", router.OpenAPIHandler(api.OpenAPIOptions{Title: "Blog API"})),
    foundry.Path("docs/", router.SwaggerUIHandler(api.SwaggerUIOptions{
        Enabled: true, SpecURL: "/openapi.json",
    })),
    foundry.Include("", router.URLs()),
)
```

## 11. Tiempo real y plugins

`channels` implementa un `Hub` concurrente de salas con suscripciones de buffer limitado (los suscriptores lentos descartan mensajes en vez de bloquear), `PublishJSON`, handlers `SSE` con keep-alive/retry y `WebSocket` RFC 6455 completo: handshake, frames enmascarados, longitud extendida, ping/pong, close, fragmentación y límite de 1 MiB, además de `Upgrade`/`Conn` para protocolos propios.

`plugins` aporta un registro con orden de inicialización, ciclo de vida, middleware, rutas y hooks de extensión. El hub es por proceso; para múltiples instancias se conecta con `channels.NewRedisBroker`, `channels.NewPostgresBroker` u otra implementación de `channels.Broker`.

[Guía de tiempo real y plugins →](guias/tiempo-real.md)

### Ejemplo de referencia

```go title="urls.go"
hub := channels.NewHub()
root := foundry.Patterns(
    foundry.Path("eventos/", auth.LoginRequired(channels.SSE(channels.SSEOptions{
        Hub: hub, Room: func(r *web.Request) string { return r.URL.Query().Get("room") },
    }))),
    foundry.Path("ws/", auth.LoginRequired(channels.WebSocket(channels.WebSocketOptions{
        Hub: hub, Room: func(r *web.Request) string { return r.URL.Query().Get("room") },
    }))),
)
```

## 12. Servicios de aplicación

- **Jobs:** `jobs.Queue` persiste trabajos en la base de datos (PostgreSQL con `FOR UPDATE SKIP LOCKED`), `Worker` con reintentos exponenciales, `OnError`/`RunOnce`, y `Scheduler` con calendarios periódicos.
- **Archivos:** `files.Storage` en disco o memoria, `StreamToStorage`/`StreamMultipart`, y `S3Storage` con SigV4 (MinIO compatible, tokens de sesión, `BaseURL`/`Prefix`).
- **Email:** backends console, SMTP (TLS, reutilización de conexión), locmem, SendGrid, Mailgun y Postmark; adjuntos, CC/BCC, Reply-To, envío asíncrono y plantillas localizadas.
- **Caché:** memoria, archivo, base de datos, memcached y redis con expiración, namespaces, tags, invalidación generacional, contadores atómicos y API bulk; `PageCache` y middleware de caché de respuestas.
- **Búsqueda:** `search.Filter` portable con `icontains`, `search.SQLiteRanked` sobre FTS5 nativo de SQLite (con `bm25`, `snippet`, `highlight` y tokenizers configurables) y `PostgresRanked`/`PostgresCount` con `to_tsvector`/`plainto_tsquery`/`ts_rank`.
- **Sesiones y mensajes:** sesiones en base de datos con middleware, mensajes con niveles y helpers de plantilla, fixtures JSON con claves naturales/M2M/sequence reset.

[Guía de servicios →](guias/servicios.md)

### Ejemplo de referencia

```go title="main.go"
queue := jobs.NewQueue(connection)
if err := queue.Install(ctx); err != nil {
    log.Fatal(err)
}
worker := jobs.NewWorker(queue, map[string]jobs.Handler{
    "enviar-correo": enviarCorreo,
})
go worker.Run(ctx)
```

## 13. Internacionalización y formatos

`i18n` carga catálogos PO/MO automáticamente, soporta `{% trans %}` y el filtro `trans`, `Gettext`/`GettextContext`/`NGettext`, `makemessages`/`compilemessages`, middleware de locale y formatos por locale. El conjunto CLDR cubre las 657 locales CLDR más locales curadas (664), con reglas plurales generadas para enteros y decimales, dígitos nativos, formatos de número/moneda/porcentaje/científico/compacto/ordinal, fechas y zonas horarias con `USE_TZ`.

### Ejemplo de referencia

```go title="settings.go"
TimeZone:     "UTC",
UseTZ:        true,
LanguageCode: "es",
```

```go title="main.go"
engine.Translate = func(msgid string) string {
    return i18n.Gettext(context.Background(), msgid)
}
```

```html title="templates/base.html"
<title>{% trans "Bienvenido" %}</title>
```

## 14. Observabilidad, producción y despliegue

El comando `serve` ofrece TLS 1.2+, timeouts, graceful shutdown, archivos estáticos y middleware configurable. `check --deploy` valida secretos, debug, HSTS, cookies seguras, redirección SSL y cabeceras. `foundry.HealthHandler`/`foundry.ReadinessHandler` devuelven JSON y 503 si falla una dependencia; `middleware` añade request IDs, access log, métricas Prometheus, tracing y recuperación; `observability.Exporter` exporta trazas y métricas OTLP/HTTP JSON con propagación W3C `traceparent`.

Incluye recetas de Dockerfile multi-etapa sin root, unidad systemd endurecida y manifiestos Kubernetes (Deployment, Service, Ingress, HPA, PDB, Job de migración). Para operar: backups, migraciones con `--plan`/`--lint`, archivos en almacenamiento persistente y procedimiento de rollback documentado.

[Guía de despliegue y observabilidad →](guias/despliegue.md)

### Ejemplo de referencia

```go title="urls.go"
exporter := observability.NewExporter()
exporter.ServiceName = "miapp"
registry := middleware.NewMetricsRegistry()

root := foundry.Patterns(
    foundry.Path("healthz", web.Adapt(foundry.LivenessHandler())),
    foundry.Path("readyz", web.Adapt(foundry.ReadinessHandler(map[string]func(context.Context) error{
        "database": func(ctx context.Context) error {
            conn, err := orm.Connection(ctx, "default")
            if err != nil { return err }
            return conn.Ping(ctx)
        },
    }))),
    foundry.Path("metrics", web.Adapt(registry.Handler())),
)
```

## 15. Apps contrib y extensiones

Foundry incluye las apps contrib habituales de Django: `sites`, `redirects`, `flatpages`, `humanize`, `sitemaps`, `syndication`, `contenttypes`, `postgres` y `gis`, además de `staticfiles` con manifiestos. También incluye un sistema de plugins con hooks y un shell interactivo con evaluador basado en `go/parser`, asignaciones múltiples, autocompletado TTY, historial y límites de evaluación.

[Guía de contrib, plugins y shell →](guias/contrib-extensiones.md)

### Ejemplo de referencia

```go title="settings.go"
InstalledApps: []string{
    "example.com/app/blog",
    "example.com/app/tasks",
},
```

## 16. CLI, shell y herramientas de calidad

Los comandos del proyecto se ejecutan con `go run . <comando>`: `check`, `migrate`, `makemigrations`, `showmigrations`, `sqlmigrate`, `optimizemigration`, `shell`, `runserver`, `serve`, `collectstatic`, `createcachetable`, `createsuperuser`, `testserver`, `dumpdata`/`loaddata`, `inspectdb`, `sqlsequencereset`, `remove_stale_contenttypes`, `makemessages`/`compilemessages`, etc. `startproject` pertenece al binario generador `foundry` (`cmd/foundry`); `startapp` está disponible en ambos.

La calidad se valida con `go vet`, `go test -race ./...`, cobertura mínima del 68 %, fuzzers continuos de SQLite y binding de formularios, benchmarks (incluido admin con un millón de filas) y pruebas de integración reales para PostgreSQL 16, PostGIS 16, MariaDB 11 y MySQL 8.

### Ejemplo de referencia

```bash title="Terminal"
go run . check
go run . shell
go run . shell -c 'Post.Objects.Count()'
go run . dumpdata blog.Post --indent=2 --output=posts.json
go test ./... -count=1
go test -race ./... -count=1
```

## Referencias ampliadas

Estas páginas profundizan en cada bloque con ejemplos adicionales, tablas y recetas:

| Página | Contenido |
| --- | --- |
| [Instalación y comandos](instalacion-cli.md) | Crear proyecto/apps, estructura de archivos y referencia completa de la CLI. |
| [Configuración (`settings.go`)](configuracion.md) | Todos los campos de `Settings`, bases de datos, middleware, email y caché. |
| [Migraciones](migraciones.md) | Flujo, operaciones, `RunPython`/`RunSQL`, fakes, bloqueo, squash y lint. |
| [Web, rutas y middleware](web-routing-middleware.md) | Router, Request, hooks, errores, vistas genéricas y streaming. |
| [Seguridad](seguridad.md) | CSRF, CSP, sesiones, contraseñas, MFA/OAuth, subidas, tiempo real y checklist. |
| [Internacionalización](internacionalizacion.md) | Catálogos PO/MO, locale middleware, CLDR, formatos y zonas horarias. |
| [Arquitectura interna](arquitectura-interna.md) | Capas, ciclo de petición, IR del ORM, motores SQLite/PostgreSQL/MySQL y contribución. |
| [Recetas prácticas](recetas.md) | SaaS multi-tenant, API, jobs, tiempo real, observabilidad y admin a medida. |
| [Referencia rápida](referencia-rapida.md) | Chuleta de comandos, campos, lookups, formularios, plantillas, admin y API. |
| [Preguntas frecuentes y problemas](faq-solucion-problemas.md) | Diagnóstico de errores habituales y cómo resolverlos. |

## 17. Decisiones, límites y compatibilidad

- **ASGI no aplica:** Go usa goroutines y `net/http`; middleware y canales preservan streaming y upgrade.
- **SQLite FTS5:** el motor SQLite implementa tablas virtuales FTS5 con índice invertido en tablas shadow, `MATCH` (términos, frases, prefijos y `AND`/`OR`/`NOT`), `bm25()`, `snippet()`, `highlight()` y tokenizers `unicode61`/`ascii`/`porter` (con `remove_diacritics`, `tokenchars` y `separators`); `search.SQLiteRanked` también ordena resultados portables. FTS3/4, el tokenizer `trigram` y otros módulos de tabla virtual quedan fuera de alcance.
- **SQL específico de proveedor:** existe como helpers opt-in (`contrib/postgres`, `db/postgres`, expresiones); el ORM base es portable.
- **Formatos de API:** negociación JSON/XML/YAML, cuerpos XML/YAML, API HTML navegable y paquete GraphQL integrado; se admiten uploads multipart y escrituras anidadas. Las escrituras anidadas con relaciones de clave compuesta usan endpoints propios.
- **Admin:** la matriz de paridad Django 5.2 está auditada en el repositorio; las diferencias intencionales están documentadas.
- **Migraciones entre versiones:** consulta el changelog y las guías de migración 1.x→2.0 y 2.x→3.0.

### Ejemplo de referencia

```go title="blog/views.go"
// Para SQL específico de proveedor usa helpers opt-in; el ORM base sigue portable.
err := db.WithContext(ctx, func(ctx context.Context, connection db.DB) error {
    return connection.Ping(ctx)
})
```
