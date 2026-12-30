---
description: Guía de seguridad de Foundry: CSRF, sesiones, cabeceras y CSP, contraseñas, rate limiting, permisos, subidas, WebSockets/SSE, API y checklist de despliegue.
---

# Seguridad

Foundry aplica defensas por defecto en HTTP, formularios, admin, API y tiempo real, pero la seguridad final depende de configuración, permisos y código de aplicación. Esta página reúne los controles y ejemplos prácticos.

## Middleware de seguridad y cabeceras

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

Incluye `X-Content-Type-Options: nosniff`, `X-Frame-Options`, `Referrer-Policy`, HSTS opcional, redirección SSL y CSP con nonce por petición (`middleware.CSPNonce(r)`). Ante un proxy inverso, reenvía `Host`, `X-Forwarded-Proto` y `X-Forwarded-For` y usa `--rate-limit-trust-proxy` solo si el proxy es confiable.

## CSRF

El middleware `middleware.CSRF` usa doble cookie (`csrftoken`) + token enviado en `X-CSRFToken` o en el campo `csrfmiddlewaretoken` (formularios URL-encoded y `multipart/form-data`). Los métodos seguros (`GET`, `HEAD`, `OPTIONS`, `TRACE`) no se bloquean; el resto requiere token coincidente.

```html title="templates/formulario.html"
{% extends "base.html" %}
{% block content %}
<form method="post" enctype="multipart/form-data">
  {% csrf_token %}
  {{ form.AsDiv|safe }}
  <button type="submit">Guardar</button>
</form>
{% endblock %}
```

```js title="Fetch con token"
const csrf = document.querySelector('[name=csrfmiddlewaretoken]').value;
await fetch("/api/…", {
  method: "POST",
  headers: { "X-CSRFToken": csrf, "Content-Type": "application/json" },
  body: JSON.stringify(data),
});
```

En clientes API que no usan cookies de navegador, autentica con `Authorization: Bearer` y decide si el endpoint de API debe quedar exento de CSRF o no; con cookies, mantén CSRF activo. No desactives CSRF en formularios de sesión.

## Sesiones y cookies

- Sesiones en cookie firmadas o en base de datos (`sessions.NewCookieManager(secret)`, `sessions.NewDBStore(ctx, conn)`), con `HttpOnly`, `SameSite=Lax` y `Secure` cuando `SessionCookieSecure=true`. La cookie firmada incluye su caducidad, por lo que deja de aceptarse tras `SessionCookieAge` (o `SetExpiry`) aunque un cliente la conserve.
- Cambiar o resetear contraseñas invalida sesiones existentes mediante hash de autenticación.
- Logout es solo `POST`.
- Limita cookies a HTTPS en producción y rota `SecretKey` de forma controlada.

## Revocación global de sesiones

Además de la invalidación por cambio de contraseña (`SessionAuthHash`) y
`SessionStore`, puedes activar versiones de sesión por usuario en una caché
compartida para invalidar todas las sesiones (incluidas cookies firmadas) en
todas las réplicas:

```go
versionStore := auth.NewCacheSessionVersionStore(sharedCache)
defer auth.SetSessionVersioning(versionStore)()
err := auth.RevokeUserSessions(ctx, user.ID)
err = auth.RevokeSession(ctx, sessionStore, sessionID)
```

El código de la aplicación también puede asignar
`auth.SessionVersioning = versionStore` al arrancar. El login guarda la versión
actual y cada petición autenticada la compara; al incrementarla, todas las
sesiones del usuario dejan de ser válidas de inmediato. `SetSessionVersioning`
devuelve una función para restaurar el valor anterior en tests. Usa una caché
compartida (Redis/base de datos), no `LocMemCache` por proceso.

## Contraseñas, MFA y OAuth2/OIDC

```go title="main.go"
if err := auth.SetDefaultAlgorithm(auth.Argon2Algorithm); err != nil {
    log.Fatal(err)
}
hash, _ := auth.HashPassword("mi contraseña")
if auth.NeedsRehash(hash) {
    // Rehash y guarda al iniciar sesión
}
```

Algoritmos: PBKDF2-SHA256, Argon2id, scrypt y bcrypt. TOTP con `auth.GenerateTOTPSecret()` y `auth.DefaultTOTP(secret).Verify(code, now)`. OAuth2/OIDC con `oauth.Discover`, PKCE (`oauth.RandomCodeVerifier`/`oauth.CodeChallengeS256`) y `provider.VerifyIDToken(ctx, rawToken, nonce)`, que valida firma, `iss`/`aud`/`exp` y `nonce`. Añade `LoginRateLimit` y `PasswordResetRateLimit` en `settings.go`.

Valida siempre `state` y `nonce` en el callback OAuth y usa allow-list de URLs de redirección.

## Autorización y multi-tenant

- El admin comprueba `view`/`add`/`change`/`delete` en todas las rutas; `Has*Permission` permiten comprobaciones por objeto y `SensitiveFields` enmascara secretos.
- Registra `auth.RegisterObjectPermission(checker)` (o `auth.ObjectPermissionFunc`) para permisos por objeto en vistas propias.
- Los modelos de permisos se crean automáticamente; los superusuarios pasan todos los checks.
- `tenancy.Middleware` + `tenancy.Scope(ctx, qs, "TenantID")` aíslan filas por tenant; añade tests negativos de acceso cruzado y considera RLS en PostgreSQL para aislamiento fuerte.

## SQL, XSS y validación

- El ORM parametriza valores y cita identificadores a través del dialecto. No concatenes entrada de usuario en `orm.Raw`/`RawExec`; usa placeholders `$1`/`?` y argumentos.
- Plantillas escapan HTML por defecto; `|safe` y `templates.SafeString` solo con contenido confiable. `html/template` no se usa; no marques `safe` datos de usuario.
- Formularios validan tipos, longitudes, choices, email, fechas y relaciones. Los archivos validan extensión, tamaño y dimensiones de imagen si se configuran.
- En JSON API usa serializers explícitos (no expongas campos internos); los campos `readOnly` no se escriben desde el cliente.

## Subidas de archivos

```go title="blog/views.go"
if err := form.BindStreamingRequest(r.Request); err != nil {
    web.BadRequest(w, r, "No se pudo leer el archivo")
    return
}
defer form.Close()
```

`Form.BindStreamingRequest` guarda partes grandes en temporales y `Close` las libera; `files.StreamToStorage` escribe directo a `files.Storage`. Valida el tamaño por campo con `MaxFileSize`, restringe extensiones y sirve archivos privados con autorización (no como estáticos públicos). `api.ViewSet.MaxBodyBytes` y las opciones HTTP de GraphQL limitan sus propios cuerpos; en `serve`, `--max-body-bytes` limita el cuerpo total y en desarrollo usa límites explícitos.

## Tiempo real: WebSocket y SSE

- `channels.WebSocket`/`channels.Upgrade` rechazan handshakes de navegador con `Origin` distinto al host (`403`). Non-browser sin `Origin` se permiten; configura `AllowedOrigins`/`CheckOrigin` solo para orígenes confiables.
- Protege las rutas con `auth.LoginRequired`/middleware y valida la sala en `Room` (por ejemplo `tenant:<id>` o membresía del usuario).
- `channels.SSE` normaliza CR/CRLF en `data:` para evitar inyectar eventos falsos; requiere `Accept: text/event-stream` para que la sesión haga streaming.
- Limita conexiones y tamaño de mensajes (1 MiB en WebSocket) y supervisa suscriptores lentos; `Hub` descarta mensajes antes de bloquear publishers.

## API, OpenAPI y Swagger UI

- `api.JWTAuth` solo acepta HS256 con firma válida, `sub` no vacío, `iss` coincidente si está configurado y `exp` no caducado. Usa secretos largos y rota tokens con `TTL`.
- `ViewSet.Permission` se ejecuta después de autenticar; comprueba ownership/tenant además de `Subject`.
- `FilterFields`, `SearchFields` y `OrderingFields` son allow-lists; los valores se convierten por tipo y las consultas usan el ORM.
- `SwaggerUIHandler` sirve assets embebidos, sin CDN ni scripts inline, HTML escapado y `nosniff`. `SwaggerUIOptions.Enabled` está desactivado por defecto; si la documentación no debe ser pública, protégela con middleware o no montes la ruta.

## Auditoría y checklist de despliegue

```go title="main.go"
auditLog := audit.NewLog(connection)
if err := auditLog.Install(ctx); err != nil { log.Fatal(err) }
handler = audit.Middleware(auditLog, audit.MiddlewareOptions{})(handler)
```

Antes de publicar:

- `go run . check --deploy` sin errores; `Debug=false`, `SecretKey` de ≥32 caracteres, `SessionCookieSecure`/`CSRFCookieSecure` activos.
- TLS en el proxy o `serve --tls-cert/--tls-key`, HSTS y CSP configurados.
- `LoginRateLimit` y `PasswordResetRateLimit` activos; contraseñas con Argon2id/scrypt.
- Permisos negativos probados, CSRF y XSS verificados, `orm.Raw` sin interpolación.
- Backups y plan de rollback de base de datos; secretos en variables de entorno o gestor de secretos.

## Origen de las peticiones (CSRF)

Las peticiones no seguras con cabecera `Origin` deben venir del mismo host. Los
demás orígenes se declaran en `Settings.CSRFTrustedOrigins`
(`https://app.example.com`, `https://*.example.com`), por ejemplo cuando un proxy
reescribe `Host`.

## Firmar valores

`signing` equivale a `django.core.signing`: los valores no se pueden alterar,
pero tampoco van cifrados.

```go
signer := signing.New("baja")
token, err := signer.Dumps(map[string]int{"usuario": 7})
var datos map[string]int
err = signer.Loads(token, 24*time.Hour, &datos)
```
