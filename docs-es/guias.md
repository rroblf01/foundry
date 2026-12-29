---
description: Guías prácticas en español para aprender Foundry desde cero: proyecto, ORM, vistas, formularios, admin, auth, API, tiempo real, servicios, PostgreSQL y despliegue.
---

# Aprende Foundry construyendo

Trece guías en español, ordenadas por nivel, con ejemplos completos y comprobables. Cada guía empieza indicando **qué archivos hay que crear o modificar** y enlaza con los archivos reales del proyecto generado.

Usa la búsqueda de la cabecera (o pulsa `/`) para encontrar un tema, una función o un mensaje de error concreto.

## Guías disponibles

| Guía | Nivel | Qué aprenderás |
| --- | --- | --- |
| [Primer proyecto en 10 minutos](guias/primer-proyecto.md) | Principiante | Crear el proyecto, migrar, usar el admin, añadir un modelo, vistas, plantillas y shell. |
| [Modelos y ORM](guias/modelos-orm.md) | Intermedio | Campos, relaciones, QuerySet, lookups, agregados, transacciones, paginación por cursor, DataLoader, routers multi-DB, réplicas y expresiones. |
| [Plantillas, vistas y estáticos](guias/plantillas-vistas.md) | Intermedio | Herencia, tags/filtros, librerías, vistas genéricas, CRUD, paginación, caché de fragmentos, `{% static %}` y `collectstatic`. |
| [Formularios y validación](guias/formularios.md) | Intermedio | Formularios tipados, `ModelForm`, formsets, inlines anidadas y subidas streaming. |
| [Interfaz de administración](guias/admin.md) | Intermedio | Registro, changelist, filtros, acciones, historial, fieldsets, inlines y permisos. |
| [Autenticación y seguridad](guias/autenticacion.md) | Intermedio | Login, permisos, sesiones y revocación, contraseñas, MFA, OAuth2/OIDC, object permissions y auditoría. |
| [API JSON](guias/api.md) | Intermedio | Serializers, ViewSets, router, JWT, filtros, OpenAPI y Swagger UI configurable. |
| [Tiempo real y plugins](guias/tiempo-real.md) | Avanzado | Hub de salas, SSE con replay, WebSocket con `Origin`, presencia, brokers, drenado, plugins y hooks. |
| [Servicios de aplicación](guias/servicios.md) | Avanzado | Jobs y leases singleton, workers, calendario, S3, email, caché Redis/L1-L2 y búsqueda. |
| [PostgreSQL y GIS](guias/postgres-gis.md) | Avanzado | Configurar PostgreSQL, PgBouncer, réplicas de lectura, arrays/hstore/rangos, pg_trgm, pgvector y PostGIS. |
| [Pruebas, fixtures y calidad](guias/pruebas.md) | Intermedio | Testcase aislado, factories, fixtures, testclient, fuzzing y benchmarks. |
| [Despliegue y observabilidad](guias/despliegue.md) | Avanzado | `serve`, TLS, health checks, métricas, consultas lentas/N+1, OTLP, memoria cgroup, Docker, systemd y Kubernetes. |
| [Apps contrib, shell y CLI](guias/contrib-extensiones.md) | Intermedio | Sites, redirects, flatpages, humanize, sitemaps, estáticos con hash, shell y CLI. |

## Recorridos recomendados

=== "Web completa"

    1. [Primer proyecto](guias/primer-proyecto.md)
    2. [Modelos y ORM](guias/modelos-orm.md)
    3. [Plantillas y vistas](guias/plantillas-vistas.md)
    4. [Formularios](guias/formularios.md)
    5. [Admin](guias/admin.md)
    6. [Autenticación](guias/autenticacion.md)

=== "Aplicación moderna"

    1. [Primer proyecto](guias/primer-proyecto.md)
    2. [API JSON](guias/api.md)
    3. [Tiempo real](guias/tiempo-real.md)
    4. [Servicios](guias/servicios.md)
    5. [PostgreSQL y GIS](guias/postgres-gis.md)
    6. [Despliegue](guias/despliegue.md)
    7. [Benchmark](benchmark.md)

=== "Calidad y operación"

    1. [Pruebas](guias/pruebas.md)
    2. [Despliegue](guias/despliegue.md)
    3. [Apps contrib y shell](guias/contrib-extensiones.md)
    4. [Checklist de release](https://github.com/rroblf01/foundry/blob/main/docs/release_checklist.md)


## Referencias y solución de problemas

Si ya conoces Foundry y buscas un dato concreto, estas páginas complementan las guías:

| Página | Para qué sirve |
| --- | --- |
| [Instalación y comandos](instalacion-cli.md) | Estructura del proyecto, comandos de gestión y flags de `serve`. |
| [Configuración](configuracion.md) | Referencia completa de `settings.go`. |
| [Migraciones](migraciones.md) | Operaciones, datos, fakes, bloqueo, rollback y lint. |
| [Web, rutas y middleware](web-routing-middleware.md) | Router, hooks, errores, vistas genéricas y streaming. |
| [Seguridad](seguridad.md) | CSRF, CSP, sesiones, auth, subidas, tiempo real y checklist. |
| [Internacionalización](internacionalizacion.md) | Catálogos, locale middleware, formatos CLDR y zonas horarias. |
| [Arquitectura interna](arquitectura-interna.md) | Cómo funciona Foundry por dentro y dónde contribuir. |
| [Recetas prácticas](recetas.md) | Ejemplos completos de SaaS, API, jobs, tiempo real y observabilidad. |
| [Referencia rápida](referencia-rapida.md) | Chuleta de lookups, campos, plantillas, admin y API. |
| [FAQ y problemas](faq-solucion-problemas.md) | Diagnóstico de errores frecuentes. |
