# Audit and ecosystem readiness

This page separates evidence that is reproducible from this repository from
work that necessarily requires a human maintainer or an external party. It is
intended for reviewers, auditors and prospective contributors.

## Reproducible evidence in the repository

The following gates can be run from a fresh checkout without credentials:

```sh
gofmt -l .
go vet ./...
TZ=UTC go test -race -count=1 ./...
TZ=UTC go test ./... -count=1
make fuzz-smoke
make docs-build
make coverage
```

- **Code quality:** race detector, vet, formatting and a coverage floor
  (`tools/check_coverage.sh`).
- **Database integration:** PostgreSQL (`TEST_DATABASE_URL`), PostGIS
  (`TEST_POSTGIS_URL`) and MySQL/MariaDB (`TEST_MYSQL_URL`,
  `TEST_MYSQL8_URL`, `TEST_MYSQL_ADMIN_URL`) suites run in CI when configured.
- **Security tests:** negative permission matrices, CSRF/session tests,
  security header tests, rate-limit tests, SAML signature/validation tests,
  LDAP wire tests, API JWT/OpenAPI tests, WebSocket origin checks and SSE
  sanitization tests live in the normal Go test suite.
- **Fuzzing:** SQLite SQL/record, form binding and i18n plural fuzzers have
  smoke targets in `make fuzz-smoke` and a nightly workflow.
- **Fuzzing/a11y/benchmarks:** Playwright + axe checks in `tools/a11y`, HTTP
  benchmark tooling in `tools/bench_http.py` and repository benchmark data in
  `site/assets/benchmarks.json`.
- **Documentation:** Spanish site in `site/`, versioned English site in
  `site/en/<version>/`, and strict MkDocs builds for both.
- **Release gate:** `docs/release_checklist.md`, `docs/parity_audit.md` and
  `docs/scope_and_exclusions.md` are versioned with the code.

## External security audit

No independent third-party security audit has been completed. The repository
contains a self-review (`docs/security_review.md`) and automated security
regression tests, but those are not a substitute for an independent audit.
Engaging an independent auditor, signing an engagement letter and publishing
the resulting report are external actions that only the maintainer/user can
perform.

Suggested audit scope: authentication and session handling (PBKDF2/Argon2id/
scrypt/bcrypt, TOTP, OAuth2/OIDC, SAML XMLDSig, LDAP), authorization and object
permissions, CSRF/security headers, API authentication and serializers,
template autoescaping, file upload/storage/S3 signing, SQL construction and
the custom SQLite/PostgreSQL/MySQL drivers, SAML/LDAP network clients, and
rate limiting/replay protection.

Suggested audit inputs: threat model, dependency-free supply-chain statement
(`go.mod` has no `require` lines), CI results, `docs/security_review.md`,
release notes and a deployment checklist. Until an external report exists,
the repository must not claim independent audit coverage.

## Community and ecosystem

The repository provides the pieces third parties need to build on: public Go
packages, a plugin registry (`plugins`), extension hooks for admin/forms/
templates/API/storage/email/databases, `CONTRIBUTING.md`, an issue/PR workflow
and example modules under `examples/`. Community growth, a public discussion
forum or chat, package-registry listings, third-party plugins and external
case studies require maintainer actions outside this repository (publishing
channels, enabling discussions, outreach and accepting external
contributions). The repository cannot itself create or evidence those external
outcomes; it can only keep the extension points, contribution docs and tests
ready for them.

## Current declared boundaries

Technical exclusions are recorded in [Scope and exclusions](scope_and_exclusions.md):
ASGI (replaced by Go's `net/http`), provider-specific SQL outside documented
helpers, GIS topology/SR-reference tables/R*Tree/compressed SpatiaLite blobs,
out-of-db raster bands/map algebra, SAML Single Logout/encrypted assertions/
artifact binding, LDAP SASL/paged search/password-modify, and Oracle/SQL
Server/CockroachDB backends. These are deliberate scope boundaries or future
work, not hidden fallbacks.
