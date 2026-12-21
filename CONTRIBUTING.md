# Contributing to Foundry

Thanks for helping improve Foundry. The project is a Django-inspired web
framework for Go with **zero third-party dependencies**; every import must be
from the Go standard library or from `github.com/rroblf01/foundry/v3/...`.

## Development setup

Requirements: Go 1.27+ and (for database integration tests) PostgreSQL,
PostGIS and MySQL/MariaDB.

```sh
go build ./...
go vet ./...
go test -race -count=1 ./...
```

Run tests with `TZ=UTC` when touching date/time code:

```sh
TZ=UTC go test -race -count=1 ./...
```

Database and protocol integration tests are opt-in:

- `TEST_DATABASE_URL` — PostgreSQL (with `pg_trgm`, `vector`, `hstore`,
  `citext` and `ltree` extensions).
- `TEST_POSTGIS_URL` — PostGIS oracle tests.
- `TEST_MYSQL_URL`, `TEST_MYSQL8_URL`, `TEST_MYSQL_ADMIN_URL` — MySQL/MariaDB.
- `TEST_REDIS_ADDR`, `TEST_MEMCACHED_ADDR`, `TEST_SMTP_ADDR`,
  `TEST_SMTP_API_URL`, `TEST_S3_ENDPOINT`, `TEST_OIDC_ISSUER`,
  `TEST_SAML_*`, `TEST_LDAP_*` — protocol and shared-cache suites.
- `TEST_REQUIRE_SERVICES=TEST_DATABASE_URL,TEST_MYSQL_URL` turns missing
  required services into failures instead of skips.
- `TEST_REQUIRE_POSTGRES=1` / `TEST_REQUIRE_MYSQL=1` make missing databases
  fail instead of skip.

`docker compose up -d` starts every service used by CI; `tools/integration.sh
up` waits for them and seeds OpenLDAP, and `tools/integration.sh test` runs all
integration suites. See `docs/testing.md`.

Useful checks:

```sh
gofmt -l .
make verify       # vet + race tests
make coverage     # coverage floor (68%)
make fuzz-smoke   # short fuzzing pass
```

## Ground rules

- Do not add modules to `go.mod` (`deps_test.go` enforces this). Implement
  functionality in-tree if it is needed by the framework.
- Keep changes consistent with the surrounding package and API conventions.
- Add focused tests for behavior changes and regression tests for bug fixes.
  Prefer table-driven tests and `httptest` for HTTP code.
- Update documentation and `CHANGELOG.md` under the unreleased section when
  public API, commands, settings or behavior change. English guides live in
  `docs/`; the Spanish documentation site lives in `docs-es/` and is rebuilt
  with `make docs-build` (`site/` is checked in).
- Do not introduce secrets, credentials or personal data in tests or fixtures.
- Follow the [Code of Conduct](CODE_OF_CONDUCT.md).

## Commits and pull requests

- Write commit subjects in English, preferably imperative and scoped:
  `feat(api): add cursor pagination`, `fix(csrf): accept multipart tokens`.
- Keep each commit coherent and keep the test suite green.
- Describe the problem, the approach and how it was verified in the pull
  request. Link issues when relevant.
- Breaking changes to exported API require a major version plan and a note in
  the migration guide.
- Security issues must follow [SECURITY.md](SECURITY.md), not public PRs.

## Adding a package or feature

1. Check `docs/parity_audit.md` and `docs/roadmap.md` to see whether the area
   has an existing design or documented divergence.
2. Implement the smallest complete API, with zero external dependencies.
3. Add tests, including negative/security cases for HTTP or auth code.
4. Document the feature in the relevant guide, `README.md` status list and
   `CHANGELOG.md`.
5. If the API should be reachable from the root `foundry` package, add an
   alias/wrapper and cover it in `root_aliases_test.go`.

## Governance

Until a formal maintainer team is listed, final review and release decisions
are made by the repository maintainer. Contributions are reviewed for
correctness, API fit, security, zero-dependency compliance and documentation.
