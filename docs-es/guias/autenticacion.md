---
description: Integra usuarios y permisos, sesiones seguras, recuperación de contraseña, MFA TOTP, OAuth2/OIDC y las defensas web de Foundry.
---

# Autenticación y seguridad

> Integra usuarios y permisos, sesiones seguras, recuperación de contraseña, MFA TOTP, OAuth2/OIDC y las defensas web de Foundry.

!!! abstract "Archivos que vas a crear o modificar"
    - `settings.go` — middleware de sesión, CSRF, mensajes, autenticación y seguridad.
    - `urls.go` — rutas de login/logout y vistas protegidas con `auth.LoginRequired`.
    - `main.go` — crea el `sessions.Manager` y el router/engine.
    - `blog/views.go` — usa `auth.CurrentUser(r)` y `auth.PermissionRequired`.
    - `contrib/auth` — usuarios, grupos, permisos, hashers, TOTP, OAuth/OIDC y reset de contraseña.

## 1. Instalar autenticación

```go
if err := auth.Install(ctx, connection); err != nil { log.Fatal(err) }
router := foundry.Patterns(
    foundry.Path("accounts/login/", func(w http.ResponseWriter, r *foundry.Request) { auth.LoginView(w, r) }),
    foundry.Path("accounts/logout/", func(w http.ResponseWriter, r *foundry.Request) { auth.LogoutView(w, r) }),
    foundry.Path("perfil/", auth.LoginRequired(func(w http.ResponseWriter, r *foundry.Request) {
        user, _ := auth.CurrentUser(r)
        views.Render(w, r, "perfil.html", foundry.D{"user": user})
    })),
)
handler := auth.Middleware(router) // con la sesión ya cargada en el contexto
```

Las vistas y formularios de login, logout, cambio y recuperación de contraseña están localizados y protegidos con CSRF y rate limiting. Crea el primer superusuario con `go run . createsuperuser --username admin --email admin@example.com --password admin`.

## 2. Permisos y grupos

```go
ok, err := user.HasPerm(ctx, "change_post")
user.UserPermissions.Add(ctx, &permiso)
grupo.Permissions.Add(ctx, &permiso)

// Proteger una vista con un permiso
protegida := auth.PermissionRequired("change_post", func(w http.ResponseWriter, r *foundry.Request) {
    // ...
})
_ = protegida
```

Los modelos registrados reciben permisos `add_`, `change_`, `delete_` y `view_` automáticamente. `contrib/auth` incluye backends pluggables, email/remote/allow-inactive, sincronización de permisos por señales y adaptadores de modelo de usuario personalizado.

## 3. Contraseñas y sesiones

```go
hash, err := auth.HashPassword("mi contraseña")
if !auth.CheckPassword(hash, "mi contraseña") { /* rechazar */ }
if auth.NeedsRehash(hash) { /* actualizar al algoritmo actual */ }

// Algoritmos disponibles: PBKDF2, Argon2id, scrypt, bcrypt
hashArgon, err := auth.HashArgon2With("secreto", 2, 64*1024, 4)
hashScrypt, err := auth.HashScryptWith("secreto", 32768, 8, 1)
hashBcrypt, err := auth.HashBcryptWith("secreto", 10)
```

Por defecto el ejemplo usa sesiones en cookie firmada (`sessions.NewCookieManager(secret)`); para sesiones en servidor crea el store y el manager:

```go
store, err := sessions.NewDBStore(ctx, connection)
if err != nil { log.Fatal(err) }
sessionManager := sessions.NewManager(store)
```

Cambiar o resetear la contraseña invalida sesiones existentes mediante hash de autenticación. Para revocar de forma inmediata todas las sesiones de un usuario en varias réplicas (incluidas cookies firmadas), activa el versionado de sesiones con una caché compartida:

```go
versionStore := auth.NewCacheSessionVersionStore(sharedCache)
defer auth.SetSessionVersioning(versionStore)()
err := auth.RevokeUserSessions(ctx, user.ID) // sube la versión del usuario
err = auth.RevokeSession(ctx, sessionStore, sessionID)
```

La recuperación usa enlaces firmados con expiración y validadores de contraseña configurables.

## 4. MFA y OAuth2/OIDC

```go
// TOTP compatible con aplicaciones authenticator (RFC 6238)
secret, err := auth.GenerateTOTPSecret()
totp := auth.DefaultTOTP(secret)
code, err := totp.Code(time.Now())
if !totp.Verify(code, time.Now()) { /* segundo factor incorrecto */ }
uri := totp.URL("Mi aplicación", "ada@example.com") // otpauth://...

// OAuth2/OIDC con descubrimiento, PKCE y verificación de id_token
provider, err := oauth.Discover(ctx, "https://idp.example.com",
    os.Getenv("OIDC_CLIENT_ID"), os.Getenv("OIDC_CLIENT_SECRET"),
    "https://app.example.com/accounts/oidc/callback/",
    "openid", "email", "profile")
state, _ := oauth.RandomState()
verifier, _ := oauth.RandomCodeVerifier()
challenge := oauth.CodeChallengeS256(verifier)
authURL := provider.AuthCodeURL(state, url.Values{
    "code_challenge": {challenge}, "code_challenge_method": {"S256"},
})
_ = authURL
token, err := provider.Exchange(ctx, code, url.Values{"code_verifier": {verifier}})
claims, err := provider.VerifyIDToken(ctx, token.IDToken, nonce)
userInfo, err := provider.FetchUserInfo(ctx, token.AccessToken)
_, _ = claims, userInfo
```

El paquete `oauth` implementa descubrimiento, intercambio de código, PKCE y verificación RS256 de id_token contra JWKS/clave pública.

### SAML 2.0 y LDAP

El inicio de sesión SAML 2.0 SP-initiated está disponible con `auth.BuildSAMLAuthnRequest`, `auth.ParseSAMLResponse`, `auth.SAMLMetadata` y `auth.SAMLLoginHandlers`. Las respuestas o aserciones deben incluir una firma RSA XMLDSig válida con el certificado del IdP; se validan condiciones, audiencia, emisor, destinatario e `InResponseTo`, y los identificadores de petición consumidos se rechazan para evitar repeticiones. También se incluyen Single Logout (`BuildSAMLLogoutRequest`, `ParseSAMLLogoutRequest`, `ParseSAMLLogoutResponse`, `SAMLLogoutHandlers`), aserciones y NameID cifrados (AES-CBC/GCM con clave RSA y `SPPrivateKey`), artifact binding SOAP (`BuildSAMLArtifactResolve`, `ParseSAMLArtifactResponse`) y metadatos del IdP (`ParseSAMLIdPMetadata`, `SAMLConfigFromIdPMetadata`).

```go
config := auth.SAMLConfig{
    EntityID: "https://app.example.com",
    IdPEntityID: "https://idp.example.com",
    SSOURL: "https://idp.example.com/sso",
    ACSURL: "https://app.example.com/accounts/saml/acs/",
    IdPCertificatePEM: idpCertPEM,
}
start, callback := auth.SAMLLoginHandlers(auth.SAMLOptions{Config: config})
```

También están disponibles el backend LDAP con librería estándar (`auth.NewLDAPBackend`, `auth.RegisterLDAPBackend`, `ldap://`, `ldaps://`, StartTLS y bind directo con `UserDNFormat`), SASL `PLAIN`/`EXTERNAL`, búsqueda paginada (`PageSize`), referidos (`FollowReferrals`), cambio de contraseña RFC 3062 (`LDAPPasswordModify`/`ChangePassword`) e introspección de esquema (`FetchLDAPSchema`), además de los proveedores sociales OAuth/OIDC (`auth.GoogleProvider`, `auth.GitHubProvider`, `auth.NewOIDCSocialProvider`).

El login social exige una dirección que el proveedor dé por verificada
(`email_verified`); `SocialLoginOptions.AllowUnverifiedEmail` lo relaja para los
proveedores que verifican sin indicarlo. El servicio consumidor de aserciones
SAML recibe un POST desde otro sitio, así que exímelo de CSRF:

```go
foundry.CSRF{Exempt: auth.SAMLCSRFExempt(samlConfig, "/saml/slo/")}
```

Define `Settings.SiteURL` (por ejemplo `https://example.com`) para que los
correos de recuperación y verificación lleven enlaces absolutos.

## 5. Defensas web y multi-tenant

```go
security := middleware.NewSecurity(middleware.SecurityOptions{
    HSTSSeconds:           31536000,
    SSLRedirect:           true,
    XFrameOptions:         "DENY",
    ReferrerPolicy:        "same-origin",
    ContentSecurityPolicy: "default-src 'self'; script-src 'self' 'nonce-{{nonce}}'",
})
handler := security.Process(router)

// Permisos por objeto
auth.RegisterObjectPermission(auth.ObjectPermissionFunc(
    func(ctx context.Context, user *auth.User, codename string, object any) (bool, error) {
        proyecto, ok := object.(*Proyecto)
        return ok && codename == "change_proyecto" && proyecto.TenantID == user.TenantID, nil
    },
))

// Auditoría de peticiones mutantes
auditLog := audit.NewLog(connection)
_ = auditLog.Install(ctx)
auditMW := audit.Middleware(auditLog, audit.MiddlewareOptions{})
handler = auditMW(handler)
```

Añade `middleware.CSRF`, cookies `Secure`/`HttpOnly`/`SameSite`, `middleware.RateLimit`, CSP con nonce, `check --deploy` y helpers de `tenancy` para aislar datos por tenant. Los tests negativos cubren permisos de objeto, CSRF, sesiones y rate limiting.

## 6. Más ejemplos: sesiones, cookies y hashers

### Configurar middleware de seguridad y sesiones

```go title="settings.go"
var sessionManager = sessions.NewCookieManager(os.Getenv("SESSION_SECRET"))

var Settings = foundry.Settings{
    SecretKey:          os.Getenv("FOUNDRY_SECRET_KEY"),
    SessionCookieSecure: true,
    Middleware: []foundry.Middleware{
        middleware.Security{
            HSTSSeconds:           31536000,
            SSLRedirect:           true,
            XFrameOptions:         "DENY",
            ReferrerPolicy:        "same-origin",
            ContentSecurityPolicy: "default-src 'self'; script-src 'self' 'nonce-{{nonce}}'",
        },
        middleware.Session{Manager: sessionManager},
        middleware.CSRF{},
        middleware.Messages{},
        middleware.Authentication{},
    },
}
```

### Rutas de autenticación

```go title="urls.go"
root := foundry.Patterns(
    foundry.Path("accounts/login/", auth.LoginView, "login"),
    foundry.Path("accounts/logout/", auth.LogoutView, "logout"),
    foundry.Path("perfil/", auth.LoginRequired(func(w http.ResponseWriter, r *web.Request) {
        user, _ := auth.CurrentUser(r)
        views.Render(w, r, "perfil.html", foundry.D{"user": user})
    })),
)
```

### Cambiar el algoritmo de contraseñas al arrancar

```go title="main.go"
if err := auth.SetDefaultAlgorithm(auth.Argon2Algorithm); err != nil {
    log.Fatal(err)
}
if err := auth.Install(ctx, connection); err != nil {
    log.Fatal(err)
}
```

!!! warning "CSRF y formularios multipart"
    El middleware CSRF lee `csrfmiddlewaretoken` tanto de formularios URL-encoded como `multipart/form-data`. En vistas propias incluye `{% csrf_token %}` dentro de cada `<form method="post">`; nunca desactives CSRF para formularios de navegador.

