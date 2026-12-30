---
description: Integrates users and permissions, secure sessions, password recovery, MFA TOTP, OAuth2/OIDC, and Foundry's web defenses.
---

# Authentication and security

> Integrates users and permissions, secure sessions, password recovery, MFA TOTP, OAuth2/OIDC, and Foundry's web defenses.

!!! abstract "Files that you are going to create or modify"
    - `settings.go` — session middleware, CSRF, messages, authentication and security.
    - `urls.go` — login/logout routes and views protected with `auth.LoginRequired`.
    - `main.go` — creates the `sessions.Manager` and the router/engine.
    - `blog/views.go` — uses `auth.CurrentUser(r)` and `auth.PermissionRequired`.
    - `contrib/auth` — users, groups, permissions, hashers, TOTP, OAuth/OIDC and password reset.

## 1. Install authentication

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

The login, logout, password change and password recovery views and forms are localized and protected with CSRF and rate limiting. Create the first superuser with `go run . createsuperuser --username admin --email admin@example.com --password admin`.

## 2. Permissions and groups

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

Registered models automatically receive permissions `add_`, `change_`, `delete_` and `view_`. `contrib/auth` includes pluggable backends, email/remote/allow-inactive, permission synchronization by signals, and custom user model adapters.

## 3. Passwords and sessions

```go
hash, err := auth.HashPassword("mi contraseña")
if !auth.CheckPassword(hash, "mi contraseña") { /* reject */ }
if auth.NeedsRehash(hash) { /* upgrade to the current algorithm */ }

// Available algorithms: PBKDF2, Argon2id, scrypt, bcrypt
hashArgon, err := auth.HashArgon2With("secreto", 2, 64*1024, 4)
hashScrypt, err := auth.HashScryptWith("secreto", 32768, 8, 1)
hashBcrypt, err := auth.HashBcryptWith("secreto", 10)
```

By default the example uses signed-cookie sessions (`sessions.NewCookieManager(secret)`); for server-side sessions create the store and manager:

```go
store, err := sessions.NewDBStore(ctx, connection)
if err != nil { log.Fatal(err) }
sessionManager := sessions.NewManager(store)
```

Changing or resetting the password invalidates existing sessions through an authentication hash. To immediately revoke all sessions for a user across replicas (including signed cookies), enable session versioning backed by a shared cache:

```go
versionStore := auth.NewCacheSessionVersionStore(sharedCache)
defer auth.SetSessionVersioning(versionStore)()
err := auth.RevokeUserSessions(ctx, user.ID) // increments the user's version
err = auth.RevokeSession(ctx, sessionStore, sessionID)
```

Recovery uses signed links with expiration and configurable password validators.

## 4. MFA and OAuth2/OIDC

```go
// TOTP compatible con aplicaciones authenticator (RFC 6238)
secret, err := auth.GenerateTOTPSecret()
totp := auth.DefaultTOTP(secret)
code, err := totp.Code(time.Now())
if !totp.Verify(code, time.Now()) { /* wrong second factor */ }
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

The `oauth` package implements discovery, code exchange, PKCE, and RS256 verification of id_token against JWKS/public key.

### SAML 2.0 and LDAP

SAML 2.0 SP-initiated login is available with `auth.BuildSAMLAuthnRequest`, `auth.ParseSAMLResponse`, `auth.SAMLMetadata`, and `auth.SAMLLoginHandlers`. Responses or assertions must include a valid RSA XMLDSig signature with the IdP certificate; conditions, audience, issuer, recipient, and `InResponseTo` are validated, and consumed request identifiers are rejected to prevent replay attacks. Single Logout (`BuildSAMLLogoutRequest`, `ParseSAMLLogoutRequest`, `ParseSAMLLogoutResponse`, `SAMLLogoutHandlers`), encrypted assertions and NameIDs (AES-CBC/GCM with RSA key transport and `SPPrivateKey`), SOAP artifact binding (`BuildSAMLArtifactResolve`, `ParseSAMLArtifactResponse`) and IdP metadata (`ParseSAMLIdPMetadata`, `SAMLConfigFromIdPMetadata`) are included.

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

The LDAP backend with standard library (`auth.NewLDAPBackend`, `auth.RegisterLDAPBackend`, `ldap://`, `ldaps://`, StartTLS and direct bind with `UserDNFormat`), SASL `PLAIN`/`EXTERNAL`, RFC 2696 paged search (`PageSize`), referral chasing (`FollowReferrals`), RFC 3062 password modify (`LDAPPasswordModify`/`ChangePassword`) and schema introspection (`FetchLDAPSchema`), plus the OAuth/OIDC social providers (`auth.GoogleProvider`, `auth.GitHubProvider`, `auth.NewOIDCSocialProvider`) are also available.

Social logins require an address the provider vouches for (`email_verified`);
`SocialLoginOptions.AllowUnverifiedEmail` relaxes that for providers that verify
addresses without saying so. The SAML assertion consumer service receives a
cross-site POST, so exempt it from CSRF:

```go
foundry.CSRF{Exempt: auth.SAMLCSRFExempt(samlConfig, "/saml/slo/")}
```

Set `Settings.SiteURL` (for example `https://example.com`) so that password
reset and verification emails carry absolute links.

## 5. Web and multi-tenant defenses

```go
security := middleware.NewSecurity(middleware.SecurityOptions{
    HSTSSeconds:           31536000,
    SSLRedirect:           true,
    XFrameOptions:         "DENY",
    ReferrerPolicy:        "same-origin",
    ContentSecurityPolicy: "default-src 'self'; script-src 'self' 'nonce-{{nonce}}'",
})
handler := security.Process(router)

// Object permissions
auth.RegisterObjectPermission(auth.ObjectPermissionFunc(
    func(ctx context.Context, user *auth.User, codename string, object any) (bool, error) {
        proyecto, ok := object.(*Proyecto)
        return ok && codename == "change_proyecto" && proyecto.TenantID == user.TenantID, nil
    },
))

// Audit mutating requests
auditLog := audit.NewLog(connection)
_ = auditLog.Install(ctx)
auditMW := audit.Middleware(auditLog, audit.MiddlewareOptions{})
handler = auditMW(handler)
```

Adds `middleware.CSRF`, `Secure`/`HttpOnly`/`SameSite` cookies, `middleware.RateLimit`, CSP with nonce, `check --deploy` and `tenancy` helpers to isolate data by tenant. Negative tests cover object permissions, CSRF, sessions, and rate limiting.

## 6. More examples: Sessions, cookies, and hashers

### Configure security and session middleware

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

### Authentication routes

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

### Change the password algorithm at startup

```go title="main.go"
if err := auth.SetDefaultAlgorithm(auth.Argon2Algorithm); err != nil {
    log.Fatal(err)
}
if err := auth.Install(ctx, connection); err != nil {
    log.Fatal(err)
}
```

!!! warning "CSRF and multipart forms"
    The CSRF middleware reads `csrfmiddlewaretoken` from both URL-encoded forms and `multipart/form-data`. In custom views, include `{% csrf_token %}` within each `<form method="post">`; never disable CSRF for browser forms.

