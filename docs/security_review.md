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
