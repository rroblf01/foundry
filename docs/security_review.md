# Security review for v1.0.0

Scope: authentication, authorization, sessions, CSRF, security headers, SQL
construction, uploads and the admin surface. Method: code review plus the
negative tests listed below.

## Authentication

- PBKDF2 password hashing with per-password salts and configurable iterations.
- Session auth hashes invalidate existing sessions after password changes and
  resets.
- Login and password-reset attempts are rate limited.
- `next` redirects are restricted to same-origin absolute paths.
- Remote-user and allow-inactive backends are opt-in.

Evidence: `contrib/auth` tests, including `TestNegativeModelViewPermissions`,
login rate-limit tests and password-reset tests.

## Authorization

- Staff/superuser gate for every admin route.
- Permission codenames for view/add/change/delete.
- Object-level hooks for change and delete.
- Actions, inlines and autocomplete endpoints check their own permissions.
- Negative tests cover changelist, add, change, delete, object history,
  autocomplete and bulk actions; inline visibility is covered by
  `TestInlinePermissions`.

## Sessions and CSRF

- CSRF middleware validates every state-changing admin request.
- Session cookies are HTTP-only and configurable as secure.
- Session rotation on password change.
- Logout is POST-only.

## Headers and transport

- HSTS, SSL redirect, `X-Content-Type-Options: nosniff`, frame options,
  referrer policy and CSP are implemented by the security middleware.
- Secure-cookie settings are covered by the deploy checks (`W012`/`W016`).

## SQL and data handling

- Queries are parameterized through the ORM and driver; no user input is
  concatenated into SQL in the reviewed paths.
- JSON, binary, file and image fields validate type, extension, size and image
  dimensions.

## Findings

No critical or high-severity issues were found in the reviewed v1.0.0 scope.
The negative permission matrix, CSRF/session tests, security-header tests and
rate-limit tests pass.

## Production hardening (post-1.0.0)

- Global fixed-window rate limiting is available as
  `middleware.RateLimit` and through
  `serve --rate-limit N --rate-window 1m` (optionally
  `--rate-limit-trust-proxy`).
- CSP nonces are generated per request when the policy contains `{{nonce}}` or
  `$NONCE`; handlers can read the value with `middleware.CSPNonce`.
- Large uploads can bypass in-memory buffering with
  `files.StreamToStorage` and `files.StreamMultipart`. Forms and the admin use
  `BindStreamingRequest`, which reads `MultipartReader` parts into temporary
  files; `Form.Close`/`FormSet.Close` remove them. The legacy buffered
  `BindRequest` remains for compatibility.

## Multi-instance and new-surface review (unreleased)

- Rate limiters (`middleware.RateLimit`, login, password reset and API
  throttles) use in-memory counters by default and can opt into a shared cache
  backend. The shared path uses atomic `Add`/`Incr` counters with bounded TTLs,
  namespaces keys, fails back to local counters on cache errors and bumps a
  generation counter on reset. Deployments that need global limits must
  configure a shared backend on every instance and use the same `SecretKey`
  (also required for social-login state cookies).
- Social login uses signed, HttpOnly, `SameSite=Lax` state cookies with a
  10-minute lifetime, PKCE `S256`, server-side code exchange, optional email
  domain allowlists, optional user-creation disablement and rejection of
  inactive accounts. State is signed with the configured `SecretKey` using
  constant-time HMAC comparison.
- Email verification tokens are HMAC-signed, tied to the user's current email
  address, expire after `EmailVerificationTimeout` (3 days) and are checked
  with constant-time comparison; the mounted view is GET-only.
- SAML 2.0 response verification requires an RSA XMLDSig over the Response or
  Assertion, confirms the reference points at the exact signed element,
  enforces an algorithm allow-list, checks Issuer/Audience/Conditions/
  Recipient/InResponseTo/expiry and rejects multiple assertions or unsigned
  responses. Consumed request ids are tracked in memory or a shared cache to
  reject replay; the handler stores a signed HttpOnly SameSite=Lax state
  cookie. Single Logout, encrypted assertions/NameIDs, SOAP artifact resolution
  and IdP metadata parsing are implemented with explicit configuration;
  remaining out-of-scope items are documented in `docs/scope_and_exclusions.md`.
- API multipart bodies are capped by `MaxBodyBytes` (32 MiB default); nested
  relation writes run inside the serializer transaction and roll back on
  validation failures. Cursor tokens are unsigned and only affect pagination.
- Realtime broker forwarding isolates transport errors from local delivery and
  ignores self-echoes by hub origin. `PostgresBroker` rejects payloads above
  the PostgreSQL `NOTIFY` limit instead of truncating.
- CSV import handlers do not perform authorization themselves; mount them
  behind the same permission middleware as the admin views. Imported rows are
  validated through `ModelForm`, including validators and relations, and the
  import is row-by-row unless the caller wraps it in a transaction.
- Remaining recommendations: an independent external security audit, TLS
  termination/proxy configuration review per deployment, and a shared cache
  outage policy appropriate for the threat model (the current fail-safe is
  per-process rate limiting, not fail-closed).

## Generated-application exercise (v3.12.0)

A throwaway project was created with `foundry startproject` plus
`foundry startapp reports`, migrated, seeded with benign and malicious rows and
served through the production `serve` command. The exercise covered the login
form, the generated blog, the admin changelist/forms and the public detail
route.

Checks exercised:

- SQL injection in login usernames (`' OR 1=1 --`, quoted variants and UNION
  payloads), public blog slugs, admin changelists, typed filters and ordering.
- CSRF on login and admin mutations, with missing, wrong and valid tokens in
  URL-encoded and `multipart/form-data` forms.
- Reflected and stored XSS in the blog, admin changelist and admin search.
- Tampered signed session cookies.
- `next` open-redirect payloads (`//evil.example`, `https://evil.example`).
- Static path traversal attempts against `/static/`.
- Security headers (`nosniff`, frame options, referrer policy).

Result: 47/47 manual HTTP checks passed. A functional bug was found and fixed:
`csrf.Protect` did not read `csrfmiddlewaretoken` from multipart bodies, so
file-upload forms were rejected with 403. The middleware now parses multipart
forms for the token, and `Form.BindStreamingRequest`/`FormSet.BindStreamingRequest`
fall back to the parsed form when CSRF has already consumed the body.

Regression coverage:

- `csrf`: multipart token accepted, missing/wrong token rejected.
- `forms`: streaming bind after `ParseMultipartForm`.
- `internal/scaffold`: end-to-end generated-project test covering SQL injection,
  CSRF (including multipart), XSS, session tampering and open redirects.
## Realtime and OpenAPI exercise

The generated-project audit was extended with realtime and API endpoints:

- `GET /openapi.json`: JSON content type, `nosniff`, escaped JSON, only the two
  registered `/api/posts/` paths, no admin/accounts routes and a `bearerAuth`
  security scheme.
- Optional Swagger UI: disabled by default (`404`), enabled only with
  `SwaggerUIOptions.Enabled`; embedded self-hosted assets, no inline scripts or
  external URLs, HTML escaping of title, JSON-safe spec URL, `nosniff` and
  method restrictions tested.
- API authentication: JWT wrong secret, wrong issuer, expired token,
  `alg: none`, malformed tokens and tampered payloads return 401; valid admin
  tokens return 200; a valid token for another subject returns 403 from the
  permission hook.
- API filters: injected ordering and typed filters return 400; quoted search
  terms return no rows and leave the table intact.
- WebSocket: anonymous upgrades redirect to login; cross-origin browser
  handshakes return 403 by default; same-origin and explicitly trusted origins
  upgrade successfully.
- SSE: anonymous streams redirect to login; authenticated streams require and
  receive `Accept: text/event-stream`; event names with CR/LF are sanitized and
  no forged SSE field is emitted.

Findings fixed in this exercise:

- `channels.WebSocket`/`channels.Upgrade` now validate browser `Origin` headers
  (same-origin by default; configurable with `AllowedOrigins`/`CheckOrigin`,
  plus `UpgradeWithOptions`) to prevent Cross-Site WebSocket Hijacking.
- `channels.SSE` normalizes CR/CRLF in data so payloads cannot inject forged
  SSE lines.
- API JSON responses set `X-Content-Type-Options: nosniff` and escape HTML
  characters in JSON strings.



## v3.13.0 full-stack and upgrade exercises

A generated `prodstack` project was exercised against PostgreSQL and MySQL 8.4
with the complete local service set (Redis, Memcached, Mailpit, S3Mock):
migrations, auth/admin installation, superuser creation, blog data, generated
health/readiness routes, concurrent job workers exactly-once processing, shared
cache get/set, S3 upload/download/delete, SMTP delivery and realtime hub
fan-out all passed.

A separate `upgradecheck` project simulated an existing deployed application:
an initial migration with three rows was followed by a generated `0002` field
addition with a default, `migrate --plan/--lint`, graph verification, data
preservation/default backfill, `pg_dump`/`mysqldump` backup and restore on both
PostgreSQL and MySQL. The exercise exposed and fixed migrations generated
without a dependency on the prior app leaf, which previously made
`showmigrations --graph` report a false branch; the same run also exposed and
fixed MySQL `ON DELETE CASCADE`/`jobs.Install` DDL and job-lock compatibility.
Independent external audit remains a release/time-of-engagement responsibility
and is not implied by these automated checks.
