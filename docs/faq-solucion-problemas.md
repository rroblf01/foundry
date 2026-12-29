---
description: Foundry FAQs and Troubleshooting: CSRF 403, multipart, SQLite, migrations, static, templates, WebSocket 403, Swagger UI 404, and deployment.
---

# FAQs and troubleshooting

## Why am I getting a 403 on a POST form?

Check

1. That the form includes `{% csrf_token %}` within `<form method="post">`.
2. That `middleware.CSRF{}` is in `Settings.Middleware`.
3. That the browser sends the `csrftoken` cookie (do not block it with `Secure` on local HTTP).
4. In a JavaScript client, send `X-CSRFToken` with the value of the cookie or the hidden field.
5. In `multipart/form-data`, the token is also valid; if your handler calls `BindStreamingRequest`, it does not need to parse the form beforehand (Foundry does it for you).

## My multipart form is not being read (400 / "Could not read the form")

Use `enctype="multipart/form-data"` and call `form.BindRequest(r.Request)` or `form.BindStreamingRequest(r.Request)`. Do not call `r.ParseMultipartForm` manually before `BindStreamingRequest`: Foundry detects whether the body has already been parsed and uses `BindRequest`. If you work with large files, `defer form.Close()` to free up temporary files.

## SQLite: The server does not see changes made with `shell`/`migrate` in another process

Foundry's SQLite engine keeps the pager and a cache of decoded rows in process memory, which is invalidated by the process's own writes. If another process modifies `db.sqlite3` while the server is running, restart the server or use PostgreSQL/MySQL for multi-process writes (SQLite does not support multi-process writers). In production, do not share an SQLite database between multiple processes.

## `migrate` fails with `ErrLocked`

Another execution of `migrate` keeps the lock in `foundry_migration_lock`. Wait for it to finish or, if the process has died, let `MigrationLock.TTL` expire (1 hour by default) or remove the obsolete lock in maintenance. `ApplyOptions.SkipLock` exists only for controlled scripts.

## `migrate --lint` failure

The lint is intentional: check the message (destructive operation, non-nullable field without backfill, irreversible `RunPython`/`RunSQL`, circular dependency...). Correct the migration or separate an idempotent backfill before applying. Do not disable it in CI.

## `check --deploy` displays safety warnings

`SecretKey` long, `AllowedHosts`, `Debug=false`, `HSTS`, `SessionCookieSecure`/`CSRFCookieSecure` or security headers are usually missing. Correct in `settings.go` or in the reverse proxy and run `go run . check --deploy` again.

## Why aren't static files served in production?

Run `go run . collectstatic` in the build/release. With `serve`, `StaticRoot` is mounted on `StaticURL` if it is configured; if you use a proxy/CDN, serve the `staticfiles/` directory yourself and copy the manifest if you use `--hashed`. In development, `runserver` serves the `static/` of the apps.

## `templates: template "..." not found`

Check `Templates: []foundry.TemplateDir{{Dir: "templates", AppDirs: true}}` and the relative name within `templates/` or `<app>/templates/`. In `main.go`, you must configure `views.Engine = engine` before handling requests. Names starting with `/` or `..` are rejected for security reasons.

## `{% url %}` fails with "no route named ..."

The name must be declared in `foundry.Path("blog/<int:id>/", Detail, "blog:detail")` or in `Path(segment, handler, "name")`. `{% url "blog:detail" post.ID %}` requires the positional argument of the converter; if the path is unnamed, it cannot be resolved.

## WebSocket returns 403 / does not connect

By default, browser handshakes with `Origin` other than `Host` are rejected. If the frontend is on another origin, configure `channels.WebSocketOptions{AllowedOrigins: []string{"https://app.example.com"}}` or `CheckOrigin`; do not use `"*"` in production without authentication. In development, use the same host/port or a proxy that retains `Host`/`Origin`. Remember that the WebSocket upgrade is not protected by CSRF; protect the route with `auth.LoginRequired` and validate the room.

## SSE does not send events to the browser

The client must send `Accept: text/event-stream` (`EventSource` does so), so that `web.IsStreamingRequest` marks the request and `middleware.Session` does not buffer the response. In nginx, disable buffering on the SSE path (`proxy_buffering off`). The handler sends keep-alive every `KeepAlive`.

## Swagger UI returns 404

`SwaggerUIOptions.Enabled` is `false` by default. Enable it with the configuration (`Enabled: os.Getenv("API_DOCS") == "true"`), mount the `/docs/` path with `router.SwaggerUIHandler(...)`, and verify that `SpecURL` points to `/openapi.json`. If the UI loads but the spec fails, check that `OpenAPIHandler` is mounted on the same path.

## The API page returns 401/403 with a valid JWT

Check the secret, `Issuer` and `TTL` of `api.JWTAuth`, that the header is `Authorization: Bearer <token>` and that `ViewSet.Permission` returns true for `Subject`. A token from another user is cryptographically valid but may be rejected due to permissions (403).

## How do I debug a generated SQL query?

Use `qs.Explain(ctx, false)` in PostgreSQL/MySQL or `go run . shell` to inspect `qs.Filter(...).Values(...)`. In SQLite, the ORM executes the IR directly without generating SQL; you can use `db/sqlite` directly or `orm.Raw` with placeholders for specific queries.

## How do I run only quick tests?

```bash title="Terminal"
go test ./orm ./forms ./templates ./web -count=1
go test ./db/sqlite ./internal/query -count=1
```

The PostgreSQL/MySQL/PostGIS tests are skipped if you do not configure `TEST_DATABASE_URL`, `TEST_MYSQL_URL`, `TEST_MYSQL8_URL`, or `TEST_POSTGIS_URL`. See [Testing and Quality](guias/pruebas.md) and `docs/testing.md`.

## How do I add a page to this documentation?

Create the `.md` in `docs/`, add it to `nav:` in `mkdocs.en.yml`, run `make docs-build-en` (or `make docs-build` for both sites), and check `go test .`. The details and paths are in [Edit the documentation](contribuir.md).

## Does Foundry support X?

Before assuming that something is missing, check the [file map](documentacion.md) and the list of packages in the repository. Foundry includes ORM, SQLite/PostgreSQL/MySQL, admin, auth, API/OpenAPI/Swagger UI, SSE/WebSocket, jobs, S3, email, cache, search, i18n, OTLP, plugins, shell, and CLI. Known limitations (partial FTS5 in SQLite, no ASGI, etc.) are listed in [Decisions and Limitations](documentacion.md#17-decisions-limits-and-compatibility).
