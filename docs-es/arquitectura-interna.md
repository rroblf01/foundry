---
description: Arquitectura interna de Foundry: capas, ciclo de petición, ORM e IR, motores SQLite/PostgreSQL/MySQL, plantillas, migraciones, admin y rendimiento.
---

# Arquitectura interna

Esta página explica cómo están organizadas las tripas de Foundry. Es útil para contribuir al framework, depurar problemas de rendimiento o entender por qué el módulo no tiene dependencias externas.

## Mapa de paquetes

```text
github.com/rroblf01/foundry/v3
├── foundry.go, production.go, runserver.go, health.go   fachada y servidor
├── conf/, apps/, checks/                                 settings, apps y checks
├── web/, middleware/, views/, templates/, forms/         HTTP, vistas, plantillas y formularios
├── orm/, internal/query/                                 ORM genérico → IR → compilador SQL
├── db/ (sqlite/, postgres/, mysql/)                      drivers y motores
├── migrations/                                           autodetector, codegen, ejecutor
├── contrib/ (admin, auth, sites, redirects, ...)         apps estilo Django
├── api/ (OpenAPI + Swagger UI embebida)                  capa JSON y documentación
├── graphql/, channels/ (hub, SSE, WebSocket, brokers)    GraphQL y tiempo real
├── redis/                                                cliente RESP2 con pool
├── jobs/, email/, files/, cache/, search/                servicios de aplicación
├── i18n/, formats/, timezone/                            localización
├── oauth/, tenancy/, audit/, plugins/, signals/          SaaS y extensiones
└── shell/, internal/cli/, internal/scaffold/             comandos y generadores
```

## Arranque de una aplicación

1. `main.go` importa la app (sus `init()` registran modelos y admins en el registro global de `orm`/`apps`).
2. `foundry.Execute(Settings)` valida settings con `conf.Configure`, carga catálogos i18n y despacha el comando (`migrate`, `runserver`, `serve`, `shell`…).
3. `runserver`/`serve` monta `Settings.RootHandler`, aplica middleware de fuera hacia dentro y sirve estáticos.
4. `views.Engine` y `URLs.SetURLResolver(engine)` conectan `{% url %}` y el renderizado de plantillas.

## Ciclo de una petición HTTP

```text
http.Server → limitRequestBody → middleware[0..N] → ServeMux (/static) → web.Router
  → match de ruta y parámetros → Hooks.View → vista → template/JSON/stream
  → middleware inverso → respuesta
```

- **Router:** compila patrones a regex y segmentos; `Reverse` construye URLs y se integra en el motor de plantillas.
- **Request:** envuelve `*http.Request` con `Params` y helpers tipados.
- **Hooks:** `web.Hooks` permiten cortocircuitar, modificar respuestas, capturar pánicos y cambiar el template/contexto antes de renderizar.
- **Streaming:** `web.IsStreamingRequest` detecta `Accept: text/event-stream`, `Upgrade` o `web.WithStreaming(ctx)`; sesiones y middleware deben pasar `Flusher`/`Hijacker` sin bufferizar.

## ORM y compilador de consultas

`orm` no concatena SQL manualmente: los `QuerySet[T]` construyen un IR en `internal/query` con expresiones (`Column`, `Value`, `Cmp`, `And`, `Or`, `Bin`, `Func`, `Window`, `Case`, `JSONExtract`, `DateAdd`, etc.).

```text
foundry.Objects[Post]().Filter("Published", true).OrderBy("-Created")
  → query.Select{Columns, From, Where, OrderBy, Limit, ...}
      ├── PostgreSQL/MySQL: query.Compile(dialect, stmt) → SQL + args
      └── SQLite: db/sqlite.ExecSelect(stmt) → ejecutor IR nativo
```

- **PostgreSQL/MySQL:** el dialecto posee `Placeholder`, `QuoteIdent`, `SupportsReturning`, `LikeOperator`; el compilador genera SQL con marcadores y el driver ejecuta.
- **SQLite:** `db/sqlite` implementa pager, B-tree, WAL/journal, parser SQL y un ejecutor de SELECT (joins, agregados, ventanas, CTE, set ops) sobre IR; el ORM usa `ExecSelect` directamente y evita el parser SQL cuando puede.
- **Escaneo:** `scanFields`/`scanValues` mapean filas a campos; los tipos especiales (`SetDatabaseValue`, `time.Time`, JSON, arrays, geometría) tienen conversores propios. `Model.meta` permite llamar `Save`/`Delete`/`RefreshFromDB` desde el struct.
- **Rendimiento:** expresiones de plantilla compiladas y planes de acceso a campos en caché, querysets copy-on-write, planes de escaneo en caché, caché de filas SQLite invalidada por escritura (2048 filas/32 tablas), buffers reutilizados y observación opcional de consultas (`orm.SetQueryObserver`). Ver las notas de [mejoras](https://github.com/rroblf01/foundry/blob/main/docs/improvements/index.md) y el [Benchmark](benchmark.md).

## Motores de base de datos

| Backend | Implementación |
| --- | --- |
| SQLite | Nativo en `db/sqlite`, sin cgo: pager, B-tree, registros, overflow, UTF-16, WAL, journal de rollback, freelist, VACUUM/ANALYZE, DDL/DML y ejecutor SELECT. |
| PostgreSQL | Protocolo wire v3, SCRAM-SHA-256/MD5, TLS, pool con `Stats()`, sentencias preparadas, COPY texto/binario, LISTEN/NOTIFY, cancelación y tipos extendidos (arrays, JSONB, UUID, INET, hstore, citext, ltree, vector, PostGIS). |
| MySQL/MariaDB | Protocolo de texto propio, `mysql_native_password` y `caching_sha2_password` (fast/full con RSA/TLS), TLS configurable, pool y transacciones. |

Los campos PostgreSQL/GIS viven en `contrib/postgres` y `contrib/gis` y las migraciones traducen tags a tipos nativos o a `TEXT`/JSON en los backends que no los soportan.

## Plantillas

- Lexer y parser propios (`templates/lexer.go`, `parser.go`) generan nodos (`textNode`, `varNode`, `forNode`, `blockNode`, `includeNode`, `*cycleNode`, etc.).
- `extends`/`block` resuelven herencia encadenando bloques; `include` carga la plantilla en caché.
- El renderizado usa `context` enlazado y acceso a campos por reflexión con caché; autoescape HTML por defecto y `SafeString` como escape explícito.
- Los bucles reutilizan contenedores y omiten `forloop` si la plantilla no lo usa; las fechas se parsean/formatean con cachés acotadas (4096 entradas).

## Migraciones y admin

- **Migraciones:** `migrations.Detect` compara modelos registrados con el estado reconstruido del grafo; `migrations.GenerateWithDependencies` (y `GenerateRunPythonStub`/`GenerateSquashed`) escribe archivos Go; `migrations.ApplyWithOptions` ejecuta operaciones con transacción, bloqueo en `foundry_migration_lock`, recorder en `foundry_migrations`, lint y optimizador (renombres, alteraciones, squash).
- **Admin:** `contrib/admin` envuelve el ORM/ModelForm con un registry por sitio (`AdminSite`), genera el HTML del changelist/formulario/inlines/historial, valida opciones con checks `admin.E*` y aplica permisos y hooks dinámicos. Su HTML es compatible con `tools/a11y` (Playwright + axe).

## Tiempo real, plugins y extensibilidad

- `channels.Hub` es un pub/sub por proceso con canales con buffer; `Subscription.Close` elimina la suscripción. SSE y WebSocket son handlers HTTP sobre el hub; WebSocket implementa RFC 6455 y valida `Origin`. Para varias instancias, `Hub.Connect` conecta `channels.RedisBroker`/`PostgresBroker`; `channels.Presence`, el `ReplayBuffer` de SSE, `jobs.Singleton` y `web.Drain` cubren presencia, reconexión, trabajos únicos y apagado ordenado.
- `plugins.Registry` maneja registro, carga de configuración, `Init`/`Start`/`Stop` ordenados, middleware, rutas y hooks.
- `signals.PreSave.Connect(receiver)`, `signals.PostSave.Connect(...)`, etc. registran receptores; `contrib/auth` añade señales propias como `auth.UserLoginFailed`. Los errores de receptores se propagan o registran según el caso.
- `checks.Register` añade checks por namespace (`acme.W001`); se ejecutan con `check`.

## ¿Dónde tocar para contribuir?

| Objetivo | Rutas principales |
| --- | --- |
| Añadir una feature al framework | paquete correspondiente (`orm/`, `web/`, `forms/`, `contrib/...`) + tests. |
| Añadir un comando CLI | `internal/cli` o paquete del dominio con `cli.Register`. |
| Añadir una app contrib | `contrib/<nombre>/` con `docs/...`, checks y tests. |
| Documentación española | `docs-es/` y `mkdocs.yml`; reconstruir `site/` con `mkdocs build --strict`. |
| Documentación inglesa | `docs/*.md`; actualizar `docs_test.go` si añades guías obligatorias. |

Consulta también [Editar la documentación](contribuir.md) y las [guías](guias.md) para ejemplos de uso de cada capa.
