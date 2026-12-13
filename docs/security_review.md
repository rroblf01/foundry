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

## Residual risks and post-1.0.0 work

These production-hardening items remain on the roadmap and are explicitly
outside the v1.0.0 release gate:

- Global (non-auth) request rate limiting.
- Streaming multipart uploads for very large files.
- Per-request CSP nonces for inline scripts.
