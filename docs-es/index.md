---
description: Foundry es un framework web para Go inspirado en Django: ORM, migraciones, admin, autenticación, API, tiempo real y despliegue sin dependencias externas.
---

# Django para Go: la misma experiencia, toda la velocidad de Go

**Foundry** reúne en un único módulo todo lo necesario para construir aplicaciones web serias en Go: ORM tipado, migraciones, panel de administración, formularios, autenticación, API JSON, tareas en segundo plano, tiempo real, observabilidad y despliegue.

[Empezar en 10 minutos](guias/primer-proyecto.md){ .md-button .md-button--primary }
[Ver documentación completa](documentacion.md){ .md-button }
[Explorar las 13 guías](guias.md){ .md-button }

**Go 1.27+** · **Sin dependencias externas** · **SQLite · PostgreSQL · MySQL/MariaDB** · **Un solo binario**

## Cómo usar esta documentación

<div class="grid cards" markdown>

-   **¿Buscas algo concreto?**

    Pulsa <kbd>/</kbd> o usa la **lupa de la barra superior** para buscar por concepto, comando, opción de configuración o texto de un error. La búsqueda está en español y encuentra también términos técnicos como `ForeignKey`, `CSRF`, `JWT`, `S3` o `WebSocket`.

-   **¿Empiezas de cero?**

    Sigue el [Primer proyecto en 10 minutos](guias/primer-proyecto.md) y después consulta el [índice de guías](guias.md). Cada guía empieza indicando los **archivos que vas a crear o modificar** y sus ejemplos se pueden copiar con un clic.

-   **¿Vienes de Django?**

    Empieza por [Vienes de Django](vienes-de-django.md), [Visión completa](documentacion.md), [Configuración](configuracion.md), [Migraciones](migraciones.md) y [Seguridad](seguridad.md): ahí están las equivalencias, los cambios de nombre y las diferencias deliberadas.

-   **¿Vas a producción?**

    Revisa [Despliegue y observabilidad](guias/despliegue.md), [Seguridad](seguridad.md), [Pruebas y calidad](guias/pruebas.md) y [Benchmark](benchmark.md).

</div>

### Encuentra por tarea

| Si quieres… | Empieza aquí |
| --- | --- |
| Crear tu primer proyecto y verlo funcionando | [Primer proyecto en 10 minutos](guias/primer-proyecto.md) |
| Entender modelos, relaciones, lookups y transacciones | [Modelos y ORM](guias/modelos-orm.md) · [Referencia rápida](referencia-rapida.md) |
| Crear páginas, plantillas, formularios y subidas | [Plantillas, vistas y estáticos](guias/plantillas-vistas.md) · [Formularios y validación](guias/formularios.md) |
| Configurar el panel de administración | [Interfaz de administración](guias/admin.md) |
| Añadir login, permisos, MFA, OAuth/OIDC o SAML | [Autenticación y seguridad](guias/autenticacion.md) · [Seguridad](seguridad.md) |
| Exponer una API JSON con JWT y OpenAPI | [API JSON](guias/api.md) |
| Usar WebSocket, SSE o plugins | [Tiempo real y plugins](guias/tiempo-real.md) |
| Añadir jobs, email, S3, caché o búsqueda | [Servicios de aplicación](guias/servicios.md) |
| Cambiar el esquema o escribir migraciones | [Migraciones](migraciones.md) |
| Usar PostgreSQL, PostGIS o SQLite FTS5/SpatiaLite | [PostgreSQL y GIS](guias/postgres-gis.md) |
| Escribir tests, fixtures y benchmarks | [Pruebas, fixtures y calidad](guias/pruebas.md) |
| Escalar varias instancias con Redis, caché compartida y brokers de tiempo real | [Servicios](guias/servicios.md) · [Tiempo real](guias/tiempo-real.md) |
| Usar PgBouncer, límites de pool o réplicas de lectura | [Modelos y ORM](guias/modelos-orm.md) · [PostgreSQL y GIS](guias/postgres-gis.md) |
| Ejecutar migraciones online o de tablas grandes | [Migraciones](migraciones.md) |
| Vigilar consultas lentas, N+1 y métricas OTLP | [Despliegue y observabilidad](guias/despliegue.md) |
| Revocar o versionar sesiones de usuario | [Autenticación y seguridad](guias/autenticacion.md) · [Seguridad](seguridad.md) |
| Diagnosticar un error, un 403 o un 404 | [FAQ y solución de problemas](faq-solucion-problemas.md) |
| Desplegar con TLS, Docker, systemd o Kubernetes | [Despliegue y observabilidad](guias/despliegue.md) |
| Consultar comandos, flags y settings | [Instalación y CLI](instalacion-cli.md) · [Configuración](configuracion.md) |
| Consultar versionado, cadencia de releases y soporte | [Versionado y soporte](versioning.md) |

!!! tip "Atajos de lectura"
    La barra superior separa **Primeros pasos**, **Guías**, **Referencia**, **Benchmark** y **Documentación**. Dentro de una página, el icono de lupa abre la búsqueda, los bloques de código tienen botón de copia y el icono de sol/luna cambia entre tema claro y oscuro. Si conoces un nombre de API o un mensaje de error, búscalo directamente con `/`.

## ¿Por qué existe Foundry?

Django demostró que un framework con todo incluido permite a un equipo pequeño entregar productos completos: modelos declarativos, migraciones, panel de administración, autenticación y seguridad vienen integrados. Pero requiere un runtime de Python, un entorno virtual y un despliegue más pesado.

Go ofrece velocidad de ejecución, concurrencia sencilla, despliegues de un solo binario y una biblioteca estándar excelente, pero normalmente obliga a ensamblar a mano router, ORM, plantillas, autenticación, migraciones, admin y observabilidad. Foundry une lo mejor de ambos mundos: **el flujo de trabajo de Django con la simplicidad operativa y el rendimiento de Go**.

No es un envoltorio de Django ni un generador de código: es un framework completo escrito en Go, con su propio motor SQLite, drivers PostgreSQL y MySQL/MariaDB, ORM genérico, sistema de migraciones y panel de administración.

### Principios

- **Familiar:** modelos, migraciones, admin, settings y comandos como en Django.
- **Cero dependencias:** `go.mod` sin `require`; todo vive en el repositorio.
- **Tipado:** genéricos de Go para modelos, querysets, formularios y factories.
- **Portable:** SQLite para desarrollo y pruebas; PostgreSQL y MySQL/MariaDB en producción.
- **Operable:** servidor TLS, graceful shutdown, health checks, métricas y OTLP.

## Inicio rápido: tu proyecto en cinco comandos

Solo necesitas Go 1.27 o superior. El proyecto generado incluye un blog funcional con modelos, migraciones, plantillas, autenticación, panel de administración y shell interactivo.

```bash title="Terminal"
go run github.com/rroblf01/foundry/v3/cmd/foundry@v3.21.0 startproject mysite
cd mysite
go run . migrate
go run . createsuperuser --username admin --email admin@example.com --password admin
go run . runserver
```

Abre `http://127.0.0.1:8000/` para ver el blog y `http://127.0.0.1:8000/admin/` para el panel de administración.

!!! info "Archivos que crea `startproject`"
    - `main.go`: punto de entrada y comandos (`migrate`, `runserver`, `shell`, `check`…).
    - `settings.go`: configuración, base de datos, middleware y plantillas.
    - `urls.go`: rutas raíz de la aplicación.
    - `templates/base.html`: plantilla base.
    - `blog/models.go`, `blog/views.go`, `blog/urls.go`, `blog/admin.go`, `blog/migrations/0001_initial.go`: app de ejemplo.

## Qué incluye el framework

<div class="grid cards" markdown>

-   **Núcleo web**

    Router con convertidores, middleware y hooks, vistas genéricas y CRUD completo con `views.CRUD[T]`, paginación, shortcuts, estáticos, CSRF, sesiones, mensajes y errores.

    [Ver núcleo web](web-routing-middleware.md){ .card-link }

-   **Plantillas**

    Sintaxis Django: herencia, include, filtros y tags, autoescape, librerías `{% load %}`, procesadores de contexto, i18n, humanize y caché de fragmentos `{% cache %}` opcional con invalidación por etiqueta.

    [Guía de plantillas](guias/plantillas-vistas.md){ .card-link }

-   **ORM y bases de datos**

    Modelos, relaciones FK/O2O/M2M, lookups anidados, agregados y expresiones, transacciones, set ops, routers multi-DB, paginación por cursor, `orm.Loader[T]` por petición, réplicas de lectura y drivers propios SQLite/PostgreSQL/MySQL.

    [Guía del ORM](guias/modelos-orm.md){ .card-link }

-   **Migraciones**

    Autodetección, generación de código, ejecución transaccional, bloqueo entre procesos, `--fake`, squash, lint, grafos, `RunPython`/`RunSQL`, rollback y helpers online (índices `CONCURRENTLY`, timeouts de lock/sentencia y backfill por lotes).

    [Ver migraciones](migraciones.md){ .card-link }

-   **Admin automático**

    Changelist con búsqueda/filtros/orden, acciones con confirmación y dry-run, historial con revert, inlines anidadas, fieldsets con pestañas, temas, RTL y accesibilidad.

    [Guía del admin](guias/admin.md){ .card-link }

-   **Autenticación y seguridad**

    Usuarios, grupos y permisos, PBKDF2/Argon2id/scrypt/bcrypt, sesiones, recuperación de contraseña, TOTP, OAuth2/OIDC, SAML, LDAP, versionado/revocación de sesiones por usuario, audit log y multi-tenant.

    [Guía de autenticación](guias/autenticacion.md){ .card-link }

-   **Formularios**

    Campos tipados, `ModelForm`, formsets y formsets anidados, subida de archivos con streaming, validación localizada y CSRF.

    [Guía de formularios](guias/formularios.md){ .card-link }

-   **API JSON**

    Serializers, ViewSets, router, paginación, filtros, búsqueda, orden, JWT, tokens estáticos, documento OpenAPI y Swagger UI embebida opcional.

    [Guía de la API](guias/api.md){ .card-link }

-   **Tiempo real**

    Hub de salas, Server-Sent Events con replay, WebSocket RFC 6455 con comprobación de `Origin`, brokers Redis/PostgreSQL, presencia distribuida, leases singleton y drenado ordenado.

    [Guía de tiempo real](guias/tiempo-real.md){ .card-link }

-   **Servicios de aplicación**

    Jobs persistentes con reintentos, calendario y leases singleton, almacenamiento S3 con SigV4, email SMTP/SendGrid/Mailgun/Postmark, cliente Redis con pool, caché acotada L1/L2 y búsqueda.

    [Guía de servicios](guias/servicios.md){ .card-link }

-   **PostgreSQL y GIS**

    Arrays, HStore, rangos, pg_trgm, pgvector, LISTEN/NOTIFY, COPY, PostGIS y lookups espaciales con SRID, WKT/EWKT y EWKB.

    [Guía de PostgreSQL y GIS](guias/postgres-gis.md){ .card-link }

-   **Calidad y despliegue**

    Testcase SQLite/PostgreSQL/MySQL, factories, fixtures, testclient, fuzzing, benchmarks, cobertura, health checks, query observer/consultas lentas/N+1, métricas OTLP, presupuesto de memoria cgroup, Docker, systemd y Kubernetes.

    [Guía de despliegue](guias/despliegue.md){ .card-link }

</div>

## Foundry en 60 segundos

Una aplicación Foundry es un módulo Go normal. `main.go` es tu `manage.py`: valida settings y despacha comandos (`migrate`, `runserver`, `shell`, `check`, `collectstatic`…). Los modelos se registran con `foundry.Model` y el ORM construye un IR de consultas que se compila a SQL para PostgreSQL/MySQL o se ejecuta directamente en el motor SQLite interno.

```text title="Arquitectura por capas"
main.go / comandos CLI
  ├─ conf · checks · apps
  ├─ web · middleware · templates · forms · views
  ├─ contrib/auth · sessions · cache · messages · csrf
  ├─ orm · migrations · fixtures · admin
  ├─ db (SQLite · PostgreSQL · MySQL) · postgres fields · GIS
  └─ api · channels · jobs · email · files · search · observability
```

Todo es explícito y auditable: no hay cgo, no hay paquetes de terceros en `go.mod` y cada capa tiene pruebas unitarias, de integración y de seguridad.

## Benchmark medido

Resultados reproducibles con `wrk -t4 -c100 -d10s` sobre `examples/blog` con SQLite y 20 posts publicados, servidor `serve` en loopback (AMD Ryzen 5 3600, Go 1.27.5):

| Endpoint | Peticiones/s | Latencia media | p99 | RSS IDLE |
| --- | ---: | ---: | ---: | ---: |
| `GET /healthz` | **138.788,55** | 0,92 ms | 4,31 ms | 23,5 MiB |
| `GET /blog/` (20 posts + plantilla) | **33.396,74** | 3,04 ms | 8,22 ms | 24,8 MiB |

Base histórica medida en **Foundry v3.13.0**; las versiones posteriores añaden más mejoras de rendimiento. [Ver metodología, memoria bajo carga y cómo reproducirlo →](benchmark.md)

## Guías paso a paso

Las 13 guías en español están ordenadas por nivel y cada una indica **qué archivo crear o modificar**, con ejemplos completos y comprobables:

- [Primer proyecto en 10 minutos](guias/primer-proyecto.md)
- [Modelos y ORM](guias/modelos-orm.md) · [Plantillas, vistas y estáticos](guias/plantillas-vistas.md) · [Formularios y validación](guias/formularios.md)
- [Interfaz de administración](guias/admin.md) · [Autenticación y seguridad](guias/autenticacion.md)
- [API JSON](guias/api.md) · [Tiempo real y plugins](guias/tiempo-real.md) · [Servicios de aplicación](guias/servicios.md)
- [PostgreSQL y GIS](guias/postgres-gis.md) · [Pruebas, fixtures y calidad](guias/pruebas.md)
- [Despliegue y observabilidad](guias/despliegue.md) · [Apps contrib, shell y CLI](guias/contrib-extensiones.md)

[Ver todas las guías y recorridos recomendados →](guias.md)

## Referencia, configuración y ayuda

Además de las guías, estas páginas concentran la referencia completa y los temas que suelen hacer falta al pasar a producción:

<div class="grid cards" markdown>

-   **Instalación y comandos**

    Crear proyectos y apps, estructura de archivos y referencia de todos los comandos de gestión, flags de `serve` y flujo diario.

    [Ver instalación y CLI](instalacion-cli.md){ .card-link }

-   **Configuración (`settings.go`)**

    Todos los campos de `foundry.Settings`, bases de datos SQLite/PostgreSQL/MySQL, middleware, plantillas, email, caché y seguridad.

    [Ver configuración](configuracion.md){ .card-link }

-   **Migraciones**

    Flujo completo, operaciones, `RunPython`/`RunSQL`, fakes, bloqueo entre procesos, rollback, optimización, squash y lint.

    [Ver migraciones](migraciones.md){ .card-link }

-   **Web, rutas y middleware**

    Ciclo de una petición, router y convertidores, `Request`, hooks, errores, vistas genéricas, streaming y estáticos.

    [Ver web y middleware](web-routing-middleware.md){ .card-link }

-   **Seguridad**

    CSRF (también multipart), CSP con nonce, sesiones, contraseñas, MFA/OAuth, permisos, subidas, WebSocket/SSE y checklist de despliegue.

    [Ver seguridad](seguridad.md){ .card-link }

-   **Internacionalización**

    Catálogos `.po`/`.mo`, `LocaleMiddleware`, plurales CLDR, 664 locales de formatos y zonas horarias.

    [Ver i18n y formatos](internacionalizacion.md){ .card-link }

-   **Arquitectura interna**

    Capas, ciclo de petición, IR del ORM, motores SQLite/PostgreSQL/MySQL, plantillas, migraciones y dónde contribuir.

    [Ver arquitectura](arquitectura-interna.md){ .card-link }

-   **Recetas prácticas**

    SaaS multi-tenant, API con JWT y Swagger UI, subidas, jobs, tiempo real, health/métricas y admin a medida.

    [Ver recetas](recetas.md){ .card-link }

-   **Referencia rápida**

    Chuleta de comandos, campos, lookups, formularios, tags/filtros, opciones del admin, API y settings.

    [Ver referencia rápida](referencia-rapida.md){ .card-link }

-   **Preguntas frecuentes**

    Solución de problemas: 403 de CSRF, multipart, migraciones bloqueadas, estáticos, `{% url %}`, WebSocket, SSE y Swagger UI 404.

    [Ver FAQ y problemas](faq-solucion-problemas.md){ .card-link }

-   **Versionado y soporte**

    Versionado semántico, cadencia de releases, soporte a largo plazo y cómo se construye la documentación.

    [Ver versionado y soporte](versioning.md){ .card-link }

-   **Contribuir y políticas**

    [Editar la documentación](contribuir.md) · [Contribuir](https://github.com/rroblf01/foundry/blob/main/CONTRIBUTING.md) · [Política de seguridad](https://github.com/rroblf01/foundry/blob/main/SECURITY.md) · [Código de conducta](https://github.com/rroblf01/foundry/blob/main/CODE_OF_CONDUCT.md)

</div>

## Esta documentación

La documentación está escrita en Markdown y generada con **MkDocs + Material for MkDocs**, con búsqueda integrada en español (atajo `/` o botón de búsqueda). Para modificarla o añadir una página, consulta [Editar la documentación](contribuir.md), donde se indican las rutas exactas de los archivos y cómo usar el entorno virtual local. La documentación en inglés se publica en `/en/` con la misma estructura y el selector de idioma de la cabecera. Para referencias técnicas ampliadas también están las auditorías en inglés: [audit and ecosystem readiness](https://rroblf01.github.io/foundry/en/audit_and_ecosystem.html), [release checklist](https://rroblf01.github.io/foundry/en/release_checklist.html), [security review](https://rroblf01.github.io/foundry/en/security_review.html), [scope and exclusions](https://rroblf01.github.io/foundry/en/scope_and_exclusions.html) y [Django parity audit](https://rroblf01.github.io/foundry/en/parity_audit.html).
