---
description: Foundry security guide: CSRF, sessions, headers and CSP, passwords, rate limiting, permissions, uploads, WebSockets/SSE, API and deployment checklist.
---

# Security

Foundry applies defenses by default across HTTP, forms, admin, API and real time, but end-to-end security depends on configuration, permissions and application code. This page gathers the controls and practical examples.

## Security middleware and headers

```go title="settings.go"
Middleware: []foundry.Middleware{
    middleware.Security{
        HSTSSeconds:           31536000,
        HSTSIncludeSubdomains: true,
        SSLRedirect:           true,
        XFrameOptions:         "DENY",
        ReferrerPolicy:        "same-origin",
        ContentSecurityPolicy: "default-src 'self'; script-src 'self' 'nonce-{{nonce}}'; style-src 'self'",
    },
    middleware.Session{Manager: sessionManager},
    middleware.CSRF{},
    middleware.Messages{},
    middleware.Authentication{},
},
```

It includes `X-Content-Type-Options: nosniff`, `X-Frame-Options`, `Referrer-Policy`, optional HSTS, SSL redirect and CSP with a per-request nonce (`middleware.CSPNonce(r)`). Behind a reverse proxy, forward `Host`, `X-Forwarded-Proto` and `X-Forwarded-For` and use `--rate-limit-trust-proxy` only if the proxy is trusted.

## CSRF

The `middleware.CSRF` middleware uses double cookie (`csrftoken`) + a token sent in `X-CSRFToken` or in the `csrfmiddlewaretoken` field (URL-encoded forms and `multipart/form-data`). Safe methods (`GET`, `HEAD`, `OPTIONS`, `TRACE`) are not blocked; the rest require a matching token.

Unsafe requests that carry an `Origin` header must also come from the request
host. List other origins in `Settings.CSRFTrustedOrigins`
(`https://app.example.com`, `https://*.example.com`), for example when a proxy
rewrites `Host`.

```html title="templates/form.html"
{% extends "base.html" %}
{% block content %}
<form method="post" enctype="multipart/form-data">
  {% csrf_token %}
  {{ form.AsDiv|safe }}
  <button type="submit">Save</button>
</form>
{% endblock %}
```

```js title="Fetch with token"
const csrf = document.querySelector('[name=csrfmiddlewaretoken]').value;
await fetch("/api/...", {
  method: "POST",
  headers: { "X-CSRFToken": csrf, "Content-Type": "application/json" },
  body: JSON.stringify(data),
});
```

In API clients that do not use browser cookies, authenticate with `Authorization: Bearer` and decide whether the API endpoint should be exempt from CSRF; with cookies, keep CSRF enabled. Do not disable CSRF on session-backed forms.

## Sessions and cookies

- Sessions in signed cookies or in the database (`sessions.NewCookieManager(secret)`, `sessions.NewDBStore(ctx, conn)`), with `HttpOnly`, `SameSite=Lax` and `Secure` when `SessionCookieSecure=true`. The signed cookie carries its expiry, so it stops being accepted after `SessionCookieAge` (or `SetExpiry`) even if a client keeps it.
- Changing or resetting passwords invalidates existing sessions through the authentication hash.
- Logout is `POST` only.
- Restrict cookies to HTTPS in production and rotate `SecretKey` in a controlled way.

## Global session revocation

In addition to invalidation on password change (`SessionAuthHash`) and
`SessionStore`, you can enable per-user session versions in a shared cache to
invalidate all sessions (including signed cookies) across every replica:

```go
versionStore := auth.NewCacheSessionVersionStore(sharedCache)
defer auth.SetSessionVersioning(versionStore)()
err := auth.RevokeUserSessions(ctx, user.ID)
err = auth.RevokeSession(ctx, sessionStore, sessionID)
```

Application code can also assign
`auth.SessionVersioning = versionStore` at startup. Login stores the current
version and every authenticated request compares it; when the version is
incremented, all of the user's sessions stop being valid immediately.
`SetSessionVersioning` returns a function to restore the previous value in
tests. Use a shared cache (Redis/database), not a per-process `LocMemCache`.

## Passwords, MFA and OAuth2/OIDC

```go title="main.go"
if err := auth.SetDefaultAlgorithm(auth.Argon2Algorithm); err != nil {
    log.Fatal(err)
}
hash, _ := auth.HashPassword("my password")
if auth.NeedsRehash(hash) {
    // Rehash and save at login
}
```

Algorithms: PBKDF2-SHA256, Argon2id, scrypt and bcrypt. TOTP with `auth.GenerateTOTPSecret()` and `auth.DefaultTOTP(secret).Verify(code, now)`. OAuth2/OIDC with `oauth.Discover`, PKCE (`oauth.RandomCodeVerifier`/`oauth.CodeChallengeS256`) and `provider.VerifyIDToken(ctx, rawToken, nonce)`, which validates the signature, `iss`/`aud`/`exp` and `nonce`. Add `LoginRateLimit` and `PasswordResetRateLimit` in `settings.go`.

Always validate `state` and `nonce` in the OAuth callback and use an allow-list of redirect URLs.

## Authorization and multi-tenancy

- The admin checks `view`/`add`/`change`/`delete` on every route; `Has*Permission` callbacks allow per-object checks and `SensitiveFields` masks secrets.
- Register `auth.RegisterObjectPermission(checker)` (or `auth.ObjectPermissionFunc`) for per-object permissions in your own views.
- Permission models are created automatically; superusers pass all checks.
- `tenancy.Middleware` + `tenancy.Scope(ctx, qs, "TenantID")` isolate rows by tenant; add negative cross-tenant access tests and consider RLS in PostgreSQL for strong isolation.

## SQL, XSS and validation

- The ORM parameterizes values and quotes identifiers through the dialect. Do not concatenate user input into `orm.Raw`/`RawExec`; use `$1`/`?` placeholders and arguments.
- Templates escape HTML by default; use `|safe` and `templates.SafeString` only with trusted content. `html/template` is not used; do not mark user data as `safe`.
- Forms validate types, lengths, choices, email, dates and relations. Files validate extension, size and image dimensions when configured.
- In JSON APIs use explicit serializers (do not expose internal fields); `readOnly` fields are not written from the client.

## File uploads

```go title="blog/views.go"
if err := form.BindStreamingRequest(r.Request); err != nil {
    web.BadRequest(w, r, "Could not read the file")
    return
}
defer form.Close()
```

`Form.BindStreamingRequest` stores large parts in temporary files and `Close` releases them; `files.StreamToStorage` writes directly to `files.Storage`. Validate size per field with `MaxFileSize`, restrict extensions and serve private files with authorization (not as public static files). `api.ViewSet.MaxBodyBytes` and GraphQL HTTP options limit their own bodies; in `serve`, `--max-body-bytes` limits the total body, and use explicit limits in development.

## Real time: WebSocket and SSE

- `channels.WebSocket`/`channels.Upgrade` reject browser handshakes whose `Origin` differs from the host (`403`). Non-browser clients without `Origin` are allowed; configure `AllowedOrigins`/`CheckOrigin` only for trusted origins.
- Protect routes with `auth.LoginRequired`/middleware and validate the room in `Room` (for example `tenant:<id>` or user membership).
- `channels.SSE` normalizes CR/CRLF in `data:` to avoid injecting fake events; it requires `Accept: text/event-stream` for the session to stream.
- Limit connections and message size (1 MiB in WebSocket) and monitor slow subscribers; `Hub` drops messages before blocking publishers.

## API, OpenAPI and Swagger UI

- `api.JWTAuth` only accepts HS256 with a valid signature, non-empty `sub`, matching `iss` when configured and unexpired `exp`. Use long secrets and rotate tokens with `TTL`.
- `ViewSet.Permission` runs after authentication; check ownership/tenant in addition to `Subject`.
- `FilterFields`, `SearchFields` and `OrderingFields` are allow-lists; values are converted by type and queries use the ORM.
- `SwaggerUIHandler` serves embedded assets, with no CDN or inline scripts, escaped HTML and `nosniff`. `SwaggerUIOptions.Enabled` is disabled by default; if the documentation should not be public, protect it with middleware or do not mount the route.

## Audit and deployment checklist

```go title="main.go"
auditLog := audit.NewLog(connection)
if err := auditLog.Install(ctx); err != nil { log.Fatal(err) }
handler = audit.Middleware(auditLog, audit.MiddlewareOptions{})(handler)
```

Before going live:

- `go run . check --deploy` with no errors; `Debug=false`, `SecretKey` of ≥32 characters, `SessionCookieSecure`/`CSRFCookieSecure` enabled.
- TLS at the proxy or `serve --tls-cert/--tls-key`, HSTS and CSP configured.
- `LoginRateLimit` and `PasswordResetRateLimit` enabled; passwords with Argon2id/scrypt.
- Negative permissions tested, CSRF and XSS verified, no interpolation in `orm.Raw`.
- Database backups and rollback plan; secrets in environment variables or a secret manager.
