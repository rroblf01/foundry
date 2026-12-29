# Cookbook

Short recipes for common Foundry applications.

## 1. Multi-tenant SaaS

- Resolve the tenant from a header or subdomain with `tenancy.Middleware`.
- Scope every queryset with `tenancy.Scope(ctx, qs, "TenantID")`.
- Add object-permission checkers that compare `TenantID` and owner fields.
- Store files under a tenant prefix in `files.S3Storage`.
- Audit tenant changes with `audit.Middleware`.
- Test cross-tenant reads and writes negatively.

## 2. JSON API

- Generate a `forms.ModelForm`-backed `api.Serializer`.
- Register a `api.ViewSet` with `FilterFields`, `SearchFields` and
  `OrderingFields`.
- Require `api.JWTAuth` or `api.StaticTokenAuth`.
- Serve `router.OpenAPI(...)` at `/openapi.json`.
- Optionally serve `router.SwaggerUIHandler(...)` at `/docs/`; toggle
  `SwaggerUIOptions.Enabled` with configuration to show or hide it.
- Use `page`/`page_size` and return the standard `count/next/previous/results`
  envelope.

## 3. Admin customization

- Start from `docs/admin_guide.md`.
- Use `Options.Get*` hooks for per-request columns and read-only fields.
- Use `TypedHooks[T].GetQueryset` for tenant or permission scoping.
- Add a `DisplayFuncs` entry for computed columns.
- Add `SensitiveFields` for secrets and confirm masking in lists and history.
- Add a `Preview` to destructive actions and test dry runs.

## 4. Background work

- Install `jobs.Queue` during deploy.
- Enqueue small JSON payloads with `MaxAttempts`.
- Run one or more `jobs.Worker` processes with a handler registry.
- Use `queue.AddSchedule(ctx, name, interval, payload, startAt)` for periodic tasks and call `scheduler.RunOnce(ctx)` from a ticker loop.
- Keep handlers idempotent; jobs may retry after a crash.

## 5. Authentication and MFA

- Call `auth.SetDefaultAlgorithm(auth.Argon2Algorithm)` at startup and rehash on login with
  `auth.NeedsRehash`.
- Store a TOTP secret per user; verify with `auth.DefaultTOTP(secret).Verify`.
- Offer the `totp.URL` provisioning URI as a QR payload.
- For OAuth/OIDC use `oauth.Discover`, validate `state` and `nonce`, then map
  `sub`/`email` to `auth.User`.

## 6. Search

- Start with portable `search.Filter` for small tables.
- Use `search.PostgresRanked` for ranked PostgreSQL full-text search.
- Add an expression index on the same `to_tsvector` expression for large
  tables.
- Keep `SearchFields` restricted to textual schema fields.

## 7. Files and email

- Use `files.S3Storage` with `Prefix` and `BaseURL` for uploads.
- Use `email.SendGrid`, `Mailgun` or `Postmark` with credentials from the
  environment.
- Verify delivery failures in tests with an `httptest` provider endpoint.

## 8. Realtime

- `channels.SSE` for one-way dashboards and notifications.
- `channels.WebSocket` for bidirectional rooms.
- Publish from jobs or API handlers with `hub.PublishJSON`.
- For multiple instances, bridge the hub with `channels.NewRedisBroker` or `channels.NewPostgresBroker`.

## 9. Deployment

- Build one static binary; run `check --deploy` and `migrate --lint`.
- Use `serve` with TLS behind a reverse proxy.
- Run migrations as a separate step, then start workers and the web process.
- Scrape `/healthz`, `/readyz` and `/metrics`, and keep audit entries in append-only storage.
- Back up PostgreSQL/MySQL and uploaded files before destructive migrations.

## 10. Testing

- Use `testcase` for isolated SQLite/PostgreSQL schemas.
- Use `testclient` for request-level tests.
- Use `httptest` for OAuth, S3 and email provider integrations.
- Run `go test -race ./...`, the coverage floor and the fuzz smoke target in CI.
