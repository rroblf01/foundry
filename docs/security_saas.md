# Security and SaaS guide

This guide covers Foundry's security and multi-tenant layer: modern password
hashers, TOTP, OAuth2/OIDC, SAML/LDAP, object permissions, audit logging and
tenant scoping.

## 1. Password hashers

`contrib/auth` verifies every supported format through `CheckPassword`:

| Algorithm | Function | Encoded form |
|---|---|---|
| PBKDF2-SHA256 | `HashPasswordWith` | `pbkdf2_sha256$iterations$salt$hash` |
| Argon2id | `HashArgon2` / `HashArgon2With` | `$argon2id$v=19$m=...,t=...,p=...$salt$hash` |
| scrypt | `HashScrypt` / `HashScryptWith` | `scrypt$n$r$p$salt$hash` |
| bcrypt | `HashBcrypt` / `HashBcryptWith` | `$2a$...` |

`HashPassword` uses `DefaultAlgorithm`; change it at startup:

```go
if err := auth.SetDefaultAlgorithm(auth.Argon2Algorithm); err != nil {
    log.Fatal(err)
}
```

`auth.NeedsRehash(encoded)` reports hashes produced by another algorithm so a
login handler can transparently upgrade them. Argon2id, scrypt, bcrypt,
Blake2b and Blowfish are vendored under `internal/` with the Go Authors' BSD
license; the module still has no external dependencies.

## 2. TOTP (RFC 6238)

```go
secret, _ := auth.GenerateTOTPSecret()
totp := auth.DefaultTOTP(secret)
code, _ := totp.Code(time.Now())
if !totp.Verify(submitted, time.Now()) {
    // reject
}
uri := totp.URL("Acme", "ada@example.com") // otpauth:// provisioning URI
```

`TOTP` supports SHA1/SHA256/SHA512, 6–10 digits, configurable periods and a
`Skew` window. The implementation is validated against the RFC 4226 and
RFC 6238 vectors.

## 3. OAuth2 / OIDC

```go
provider, err := oauth.Discover(ctx, "https://accounts.example.com",
    clientID, clientSecret, "https://app.example.com/callback")

state, _ := oauth.RandomState()
redirect := provider.AuthCodeURL(state)

token, err := provider.Exchange(ctx, code)
claims, err := provider.VerifyIDToken(ctx, token.IDToken, nonce)
user, err := provider.FetchUserInfo(ctx, token.AccessToken)
```

- Authorization-code flow with `client_secret_basic` and optional PKCE
  (`oauth.RandomCodeVerifier`, `oauth.CodeChallengeS256`).
- OIDC discovery (`.well-known/openid-configuration`) and JWKS caching.
- RS256 ID-token verification with `iss`, `aud`, `exp` and `nonce` checks.
- `Config.PublicKey` verifies tokens without a JWKS endpoint.

### SAML 2.0 and LDAP

SAML 2.0 SP-initiated SSO is available through `auth.BuildSAMLAuthnRequest`,
`auth.ParseSAMLResponse`, `auth.SAMLMetadata` and `auth.SAMLLoginHandlers`.
Responses or assertions must carry a valid RSA XMLDSig verified with the
configured IdP certificate; conditions, audience, issuer, recipient and
InResponseTo are checked, and consumed request IDs are rejected on replay.
Single Logout (`BuildSAMLLogoutRequest`/`ParseSAMLLogoutRequest`/
`ParseSAMLLogoutResponse`, `SAMLLogoutHandlers`), encrypted assertions and
NameIDs (`SPPrivateKey`, AES-CBC/GCM with RSA key transport), SOAP artifact
resolution (`BuildSAMLArtifactResolve`/`ParseSAMLArtifactResponse`) and IdP
metadata parsing (`ParseSAMLIdPMetadata`/`SAMLConfigFromIdPMetadata`) are
included.

```go
fixture := auth.SAMLConfig{
    EntityID: "https://app.example.com",
    IdPEntityID: "https://idp.example.com",
    SSOURL: "https://idp.example.com/sso",
    ACSURL: "https://app.example.com/accounts/saml/acs/",
    IdPCertificatePEM: idpCertPEM,
}
start, callback := auth.SAMLLoginHandlers(auth.SAMLOptions{Config: fixture})
```

`auth.NewLDAPBackend` / `auth.RegisterLDAPBackend` provide standard-library
LDAP simple bind and subtree search with `ldap://`, `ldaps://`, StartTLS and
direct-DN (`UserDNFormat`) modes, plus SASL `PLAIN`/`EXTERNAL` binds, RFC 2696
paged search (`PageSize`), referral chasing (`FollowReferrals`), RFC 3062
password modify (`LDAPPasswordModify`/`ChangePassword`) and schema
introspection (`FetchLDAPSchema`). Social OAuth/OIDC login is provided by
`auth.GoogleProvider`, `auth.GitHubProvider`, `auth.NewOIDCSocialProvider` and
`auth.SocialLoginHandlers`.

### Global session revocation

`contrib/auth` already invalidates sessions after password changes through
`SessionAuthHash`, and `SessionStore` can delete stored sessions for a user.
For stateless signed-cookie sessions or cache-backed stores across replicas,
enable optional per-user session versioning backed by a shared cache:

```go
versionStore := auth.NewCacheSessionVersionStore(sharedCache)
defer auth.SetSessionVersioning(versionStore)()
// Password resets and explicit revocations increment the version:
err := auth.RevokeUserSessions(ctx, user.ID)
// Revoke one stored server-side session:
err = auth.RevokeSession(ctx, sessionStore, sessionID)
```

Application code can also assign `auth.SessionVersioning = versionStore`
during startup. Login stores the current version in the session and every
authenticated request compares it; bumping the version immediately invalidates
every session for that user on all instances reading the same cache.
`SetSessionVersioning` returns a restore function for tests. Use a shared
Redis/database cache and never a per-process `LocMemCache` for multi-instance
deployments.

## 4. Object permissions

```go
auth.RegisterObjectPermission(auth.ObjectPermissionFunc(
    func(ctx context.Context, user *auth.User, codename string, object any) (bool, error) {
        post, ok := object.(*Post)
        return ok && codename == "change_post" && post.OwnerID == user.ID, nil
    },
))

if !user.HasObjectPerm(ctx, "change_post", post) {
    // 403
}
```

Superusers always pass. With no checkers, object checks fall back to the
global permission. Checkers run in registration order; an error denies access.

## 5. Audit log

```go
auditLog := audit.NewLog(connection)
if err := auditLog.Install(ctx); err != nil {
    log.Fatal(err)
}
id, err := auditLog.Record(ctx, audit.Entry{
    ActorID: user.ID, Actor: user.Username, Action: "change_post",
    ObjectType: "post", ObjectID: "42", Changes: `{"title":"new"}`,
})
entries, err := auditLog.List(ctx, audit.Filter{ActorID: user.ID, Limit: 50})
```

`audit.Middleware` records every mutating request after it completes, with
actor, action, object, IP and user agent. `List` filters by actor, action,
object, time range and pagination. Entries are append-only.

## 6. Multi-tenancy

```go
tenants := map[string]*tenancy.Tenant{"acme": {ID: 1, Slug: "acme"}}
resolver := tenancy.HeaderResolver("X-Tenant", func(ctx context.Context, slug string) (*tenancy.Tenant, error) {
    return tenants[slug], nil
})
handler = tenancy.Middleware(tenancy.MiddlewareOptions{Resolver: resolver, Required: true})(handler)

posts, err := tenancy.Scope(ctx, orm.Objects[Post](), "TenantID").All(ctx)
```

`SubdomainResolver` derives the slug from `acme.example.com`. `Scope` applies
the tenant filter only when a tenant is present; combine it with
`tenancy.Require` when every request must be tenant-scoped. For stronger
isolation, also enable PostgreSQL row-level security or separate schemas.

## 7. Deployment checklist

- Use Argon2id or scrypt for new passwords and rehash on login.
- Require TOTP for staff and privileged accounts.
- Validate OAuth `state` and `nonce`, and allow-list redirect URLs.
- Register object checkers for every mutable model.
- Ship audit entries to append-only storage and alert on failures.
- Scope every tenant query and test cross-tenant access negatively.
