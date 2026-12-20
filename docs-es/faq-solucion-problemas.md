---
description: Preguntas frecuentes y solución de problemas de Foundry: CSRF 403, multipart, SQLite, migraciones, estáticos, plantillas, WebSocket 403, Swagger UI 404 y despliegue.
---

# Preguntas frecuentes y solución de problemas

## ¿Por qué recibo 403 en un formulario POST?

Comprueba:

1. Que el formulario incluya `{% csrf_token %}` dentro de `<form method="post">`.
2. Que `middleware.CSRF{}` esté en `Settings.Middleware`.
3. Que el navegador envíe la cookie `csrftoken` (no la bloquees con `Secure` en HTTP local).
4. En un cliente JavaScript, envía `X-CSRFToken` con el valor de la cookie o del campo oculto.
5. En `multipart/form-data`, el token también es válido; si tu handler llama a `BindStreamingRequest`, no necesita parsear el formulario previamente (Foundry lo hace por ti).

## Mi formulario multipart no se lee (400 / "Could not read the form")

Usa `enctype="multipart/form-data"` y llama a `form.BindRequest(r.Request)` o `form.BindStreamingRequest(r.Request)`. No llames a `r.ParseMultipartForm` manualmente antes de `BindStreamingRequest`: Foundry detecta si el cuerpo ya fue parseado y usa `BindRequest`. Si trabajas con archivos grandes, `defer form.Close()` para liberar temporales.

## SQLite: el servidor no ve cambios hechos con `shell`/`migrate` en otro proceso

El motor SQLite de Foundry mantiene en memoria del proceso el pager y una caché de filas decodificadas que se invalida con las escrituras del propio proceso. Si otro proceso modifica `db.sqlite3` mientras el servidor está arrancado, reinicia el servidor o usa PostgreSQL/MySQL para escrituras multiproceso. En producción no compartas una base SQLite entre varios procesos.

## `migrate` falla con `ErrLocked`

Otra ejecución de `migrate` mantiene el lock en `foundry_migration_lock`. Espera a que termine o, si el proceso murió, deja expirar `MigrationLock.TTL` (1 hora por defecto) o elimina el lock obsoleto en mantenimiento. `ApplyOptions.SkipLock` existe solo para scripts controlados.

## `migrate --lint` falla

El lint es intencional: revisa el mensaje (operación destructiva, campo no anulable sin backfill, `RunPython`/`RunSQL` irreversible, dependencia circular...). Corrige la migración o separa un backfill idempotente antes de aplicar. No lo desactives en CI.

## `check --deploy` muestra avisos de seguridad

Suele faltar `SecretKey` larga, `AllowedHosts`, `Debug=false`, `HSTS`, `SessionCookieSecure`/`CSRFCookieSecure` o cabeceras de seguridad. Corrige en `settings.go` o en el proxy inverso y vuelve a ejecutar `go run . check --deploy`.

## ¿Por qué no se sirven los archivos estáticos en producción?

Ejecuta `go run . collectstatic` en el build/release. Con `serve` se monta `StaticRoot` en `StaticURL` si está configurado; si usas proxy/CDN, sirve el directorio `staticfiles/` tú mismo y copia el manifiesto si usas `--hashed`. En desarrollo `runserver` sirve los `static/` de las apps.

## `templates: template "..." not found`

Revisa `Templates: []foundry.TemplateDir{{Dir: "templates", AppDirs: true}}` y el nombre relativo dentro de `templates/` o `<app>/templates/`. En `main.go` debes configurar `views.Engine = engine` antes de atender peticiones. Los nombres con `/` inicial o `..` se rechazan por seguridad.

## `{% url %}` falla con "no route named ..."

El nombre debe declararse en `foundry.Path("blog/<int:id>/", Detail, "blog:detail")` o en `Path(segmento, handler, "nombre")`. `{% url "blog:detail" post.ID %}` necesita el argumento posicional del convertidor; si la ruta no tiene nombre, no se puede resolver.

## WebSocket devuelve 403 / no conecta

Por defecto se rechazan handshakes de navegador con `Origin` distinto al `Host`. Si el frontend está en otro origen, configura `channels.WebSocketOptions{AllowedOrigins: []string{"https://app.example.com"}}` o `CheckOrigin`; no uses `"*"` en producción sin autenticación. En desarrollo usa el mismo host/puerto o un proxy que conserve `Host`/`Origin`. Recuerda que el upgrade WebSocket no está protegido por CSRF; protege la ruta con `auth.LoginRequired` y valida la sala.

## SSE no envía eventos al navegador

El cliente debe enviar `Accept: text/event-stream` (lo hace `EventSource`), de modo que `web.IsStreamingRequest` marque la petición y `middleware.Session` no bufferice la respuesta. En nginx desactiva el buffering en la ruta SSE (`proxy_buffering off`). El handler envía keep-alive cada `KeepAlive`.

## Swagger UI devuelve 404

`SwaggerUIOptions.Enabled` es `false` por defecto. Actívalo con configuración (`Enabled: os.Getenv("API_DOCS") == "true"`), monta la ruta `/docs/` con `router.SwaggerUIHandler(...)` y verifica que `SpecURL` apunte a `/openapi.json`. Si la UI carga pero la spec falla, revisa que `OpenAPIHandler` esté montado en la misma ruta.

## La página de API devuelve 401/403 con un JWT válido

Comprueba el secreto, `Issuer` y `TTL` de `api.JWTAuth`, que la cabecera sea `Authorization: Bearer <token>` y que `ViewSet.Permission` devuelva true para el `Subject`. Un token de otro usuario es válido criptográficamente pero puede ser rechazado por permisos (403).

## ¿Cómo depuro una consulta SQL generada?

Usa `qs.Explain(ctx, false)` en PostgreSQL/MySQL o `go run . shell` para inspeccionar `qs.Filter(...).Values(...)`. En SQLite el ORM ejecuta el IR directamente sin generar SQL; puedes usar `db/sqlite` directamente o `orm.Raw` con placeholders para consultas específicas.

## ¿Cómo ejecuto solo tests rápidos?

```bash title="Terminal"
go test ./orm ./forms ./templates ./web -count=1
go test ./db/sqlite ./internal/query -count=1
```

Los tests de PostgreSQL/MySQL/PostGIS se omiten si no configuras `TEST_DATABASE_URL`, `TEST_MYSQL_URL`, `TEST_MYSQL8_URL` o `TEST_POSTGIS_URL`. Consulta [Pruebas y calidad](guias/pruebas.md) y `docs/testing.md`.

## ¿Cómo añado una página a esta documentación?

Crea el `.md` en `docs-es/`, añádelo a `nav:` en `mkdocs.yml`, ejecuta `make docs-build` y revisa `go test .`. Los detalles y rutas están en [Editar la documentación](contribuir.md).

## ¿Foundry tiene soporte para X?

Antes de asumir que falta, revisa el [mapa de archivos](documentacion.md) y la lista de paquetes del repositorio. Foundry incluye ORM, SQLite/PostgreSQL/MySQL, admin, auth, API/OpenAPI/Swagger UI, SSE/WebSocket, jobs, S3, email, caché, búsqueda, i18n, OTLP, plugins, shell y CLI. Los límites conocidos (FTS5 parcial en SQLite, sin herencia multi-tabla, sin SAML, sin raster/SpatiaLite, sin ASGI, etc.) están en [Decisiones y límites](documentacion.md#17-decisiones-limites-y-compatibilidad).
