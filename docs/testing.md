# Testing Foundry

Foundry's test suite uses only the Go toolchain and SQLite/PostgreSQL servers
you already have. Nothing is installed on the operating system.

## Testing a whole project

`foundry.NewHandler(settings)` returns the handler `runserver` serves, with the middleware stack, so the test client goes through sessions, CSRF and authentication like a browser:

```go
handler, err := foundry.NewHandler(Settings)
if err != nil {
    t.Fatal(err)
}
client := testclient.New(handler)
response, err := client.Get("/")
```

## Quick checks

```sh
go vet ./...
go test ./...
go test -race ./...
```

`go test ./...` also enforces the zero-dependency rule in `deps_test.go`:
`go.mod` must not contain `require` or `replace` directives and every import
must be standard library or `github.com/rroblf01/foundry/v3/...`.

## Full local integration stack

`docker-compose.yml` starts PostgreSQL 17 with `pgvector`, PostGIS 16,
MariaDB 11, MySQL 8.4, Redis, Memcached, Mailpit, MinIO, S3Mock,
mock-oauth2-server, SimpleSAMLphp and OpenLDAP. The helper waits for every
service, creates the MinIO bucket on first use and seeds the LDAP fixture:

```sh
tools/integration.sh up     # or: make integration-up
tools/integration.sh test   # or: make integration-test
tools/integration.sh down   # or: make integration-down (removes volumes)
```

Integration tests are gated by their usual `TEST_*` variables and skip cleanly
when a service is absent. Set `TEST_REQUIRE_SERVICES` to a comma-separated list
of variables (for example `TEST_DATABASE_URL,TEST_MYSQL_URL`) to make a
missing required dependency fail the test instead of skipping. CI sets this
list in every service job so a broken container cannot turn into a green run.

## PostgreSQL integration tests

The PostgreSQL suite needs a reachable server. CI runs the full matrix against
PostgreSQL 14, 15, 16 and 17 using `pgvector/pgvector:pgNN`, enabling
`hstore`, `citext`, `ltree`, `pg_trgm` and `vector` before the suite:

```sh
docker compose up -d postgres
export TEST_DATABASE_URL='postgres://foundry:foundry@127.0.0.1:5432/foundry?sslmode=disable'
export TEST_REQUIRE_SERVICES=TEST_DATABASE_URL
go test -count=1 -p 1 ./orm ./migrations ./forms ./contrib/admin ./fixtures \
  ./sessions ./cache ./testcase ./contrib/auth ./contrib/postgres ./db/postgres \
  ./db/sqlite ./internal/query ./i18n ./api ./jobs ./search ./audit ./tenancy \
  ./oauth ./channels
```

Tests that need PostgreSQL skip when `TEST_DATABASE_URL` is unset. Extension
tests and channel/worker load tests run in the PostgreSQL job; local
`docker-compose.yml` applies `deploy/postgres/init-extensions.sql` to the
fresh PostgreSQL volume.

### MySQL and MariaDB matrix

CI runs the same integration packages against MariaDB 10.11, MariaDB 11,
MySQL 8.0 and MySQL 8.4. The `mysql` job sets `TEST_MYSQL_URL` and
`TEST_MYSQL_ADMIN_URL`; MySQL 8 engines also receive `TEST_MYSQL8_URL` for the
`caching_sha2_password` and TLS tests. `TEST_REQUIRE_MYSQL=1` prevents a
missing admin DSN from silently selecting SQLite in `testcase`.

### PostGIS union oracle

The geometry union is checked against PostGIS itself. Start a PostGIS image and
point `TEST_POSTGIS_URL` at it:

```sh
docker run -d --name foundry-postgis \
  -e POSTGRES_DB=foundry -e POSTGRES_USER=foundry -e POSTGRES_PASSWORD=foundry \
  -p 5434:5432 postgis/postgis:16-3.4
export TEST_POSTGIS_URL='postgres://foundry:foundry@127.0.0.1:5434/foundry?sslmode=disable'
go test ./db/postgres -run TestGeometryUnionPostGISOracle -v
```

CI runs the oracle and GIS suite against PostGIS 14/3.4, 15/3.4, 16/3.4
and 17/3.5.

The oracle compares our area and symmetric difference with
`ST_Union(ST_MakeValid(...))` for overlapping, non-convex, holed, shared-vertex,
self-tangent and disjoint polygons, overlapping MultiPolygons, polygon-only
GeometryCollections and disjoint multi-part unions, plus a deterministic
100-case randomized suite of partially overlapping radial polygons
(`TestGeometryUnionRandomPostGISOracle`). The test skips when `TEST_POSTGIS_URL` is
unset or PostGIS cannot be enabled.

## Protocol integration tests

Real protocol tests are env-gated and skip unless the matching server is
configured. They exercise SMTP delivery through Mailpit, S3 upload/download and
multipart/presigned requests through both S3Mock and real MinIO,
OAuth/OIDC discovery plus PKCE login against mock-oauth2-server, SP-initiated
SAML login against SimpleSAMLphp, LDAP search/bind plus direct DN bind against
OpenLDAP, and concurrent increments against real Redis, Memcached and
database-backed caches. CI runs storage, auth protocols, cache and PostgreSQL
channel-broker tests as separate jobs, plus a production TLS server smoke
test against `examples/blog`.

```sh
# SMTP (Mailpit HTTP API is used as the outbox)
docker run -d --name foundry-smtp -p 1025:1025 -p 8025:8025 axllent/mailpit:latest
TEST_SMTP_ADDR=127.0.0.1:1025 TEST_SMTP_API_URL=http://127.0.0.1:8025 \
  go test ./email -run TestSMTPBackendIntegration -v

# S3-compatible (S3Mock with an initial bucket)
docker run -d --name foundry-s3 -p 9090:9090 \
  -e COM_ADOBE_TESTING_S3MOCK_STORE_INITIAL_BUCKETS=foundry-test adobe/s3mock:latest
TEST_S3_ENDPOINT=http://127.0.0.1:9090 TEST_S3_BUCKET=foundry-test \
  TEST_S3_ACCESS_KEY=foo TEST_S3_SECRET_KEY=bar \
  go test ./files -run TestS3StorageIntegration -v

# MinIO (the integration test signs bucket creation when missing)
docker run -d --name foundry-minio -p 9000:9000 -p 9001:9001 \
  -e MINIO_ROOT_USER=foundry -e MINIO_ROOT_PASSWORD=foundry123 \
  elestio/minio:latest server /data --console-address :9001
TEST_S3_ENDPOINT=http://127.0.0.1:9000 TEST_S3_BUCKET=foundry-test \
  TEST_S3_ACCESS_KEY=foundry TEST_S3_SECRET_KEY=foundry123 \
  go test ./files -run TestS3StorageIntegration -v

# OAuth2/OIDC login flow (discovery, PKCE, token, ID token/userinfo)
docker run -d --name foundry-oauth -p 18081:8080 ghcr.io/navikt/mock-oauth2-server:latest
TEST_OIDC_ISSUER=http://127.0.0.1:18081/default \
  go test ./contrib/auth -run TestSocialLoginOIDCIntegration -v

# SAML 2.0 login flow (SimpleSAMLphp test IdP)
docker run -d --name foundry-saml -p 18082:8080 -p 18443:8443 \
  -e SIMPLESAMLPHP_SP_ENTITY_ID=http://127.0.0.1:18083/sp \
  -e SIMPLESAMLPHP_SP_ASSERTION_CONSUMER_SERVICE=http://127.0.0.1:18083/sp/acs \
  -e SIMPLESAMLPHP_SP_SINGLE_LOGOUT_SERVICE=http://127.0.0.1:18083/sp/logout \
  kristophjunge/test-saml-idp:latest
TEST_SAML_IDP_URL=http://127.0.0.1:18082 \
  TEST_SAML_SP_ENTITY_ID=http://127.0.0.1:18083/sp \
  TEST_SAML_SP_ACS_URL=http://127.0.0.1:18083/sp/acs \
  go test ./contrib/auth -run TestSAMLSimpleSAMLphpIntegration -v

# Real Redis/Memcached shared cache concurrent increments and Redis client features
docker run -d --name foundry-redis -p 16379:6379 redis:7-alpine
docker run -d --name foundry-memcached -p 11211:11211 memcached:1.6-alpine
TEST_REDIS_ADDR=redis://127.0.0.1:16379/0 TEST_MEMCACHED_ADDR=127.0.0.1:11211 \
  go test -race ./cache -run 'TestRedisCacheIntegrationLoad|TestMemcachedCacheIntegrationLoad' -v
TEST_REDIS_URL=redis://127.0.0.1:16379/1 \
  go test -race ./redis ./channels ./sessions ./middleware -run Integration -v

# LDAP search/bind and direct DN bind (OpenLDAP)
docker run -d --name foundry-ldap -p 1389:389 \
  -e LDAP_ORGANISATION='Foundry Test' -e LDAP_DOMAIN='example.com' \
  -e LDAP_ADMIN_PASSWORD='admin' -e LDAP_TLS=false osixia/openldap:1.5.0
docker exec -i foundry-ldap ldapadd -x -H ldap://127.0.0.1:389 \
  -D 'cn=admin,dc=example,dc=com' -w admin < contrib/auth/testdata/ldap/users.ldif
TEST_LDAP_URL=ldap://127.0.0.1:1389 TEST_LDAP_BASE_DN=dc=example,dc=com \
  TEST_LDAP_BIND_DN=cn=admin,dc=example,dc=com TEST_LDAP_BIND_PASSWORD=admin \
  TEST_LDAP_USERNAME=alice TEST_LDAP_PASSWORD=secret \
  TEST_LDAP_EMAIL=alice@example.com \
  TEST_LDAP_USER_DN_FORMAT='uid=%s,ou=people,dc=example,dc=com' \
  TEST_LDAP_DIRECT_USERNAME=bob \
  go test ./contrib/auth -run TestLDAPBackendIntegration -v
```

## SQLite tests and the sqlite3 oracle

The native SQLite engine is tested directly. Some SQL-generation tests compare
Foundry's output with the `sqlite3` command-line tool, which is used only as an
oracle:

```sh
sqlite3 --version
go test ./db/sqlite ./internal/query ./orm
```

No SQLite library is linked into Foundry; the pager, B-tree, journal and index
code live in `db/sqlite`.

## Migration lint

`migrate --lint` analyses registered migrations without touching the database:

```sh
go run . migrate --lint
go run . migrate --lint blog
```

It reports destructive operations, missing backfills for non-nullable fields,
irreversible `RunPython`/`RunSQL`, duplicate fields and dependency cycles.
The command exits non-zero when any finding is present.

## Coverage floor

`tools/check_coverage.sh` runs the suite with a cover profile and fails below the
repository floor (currently 68%, override with `COVERAGE_MIN`):

```sh
tools/check_coverage.sh
COVERAGE_MIN=75 tools/check_coverage.sh
```

CI uses the same script. The lowest-covered packages are printed for triage.

## Continuous fuzzing

The `fuzz-nightly` workflow runs the SQLite parser/record fuzzers for five
minutes and form binding/decimal plural fuzzers for three minutes, caching
`~/.cache/go-build/fuzz` between runs and uploading failing corpora. Locally:

```sh
make fuzz-smoke
```

## Benchmarks

The smoke suite covers templates (including a 24-card list with an include and
filters, and a detail page), middleware anonymous GETs with/without cookie,
ORM scans (`auth.User` and a `Listing` model with `SelectRelated`+`Only`,
including observer-disabled), cache L1/L2 hit/miss/invalidation, admin with one
million rows, form binding, the squash optimizer and the migration graph:

```sh
go test ./benchmarks ./contrib/admin ./orm ./forms ./migrations ./templates \
  -run '^$' -bench . -benchtime=1x -count=1
```

Run allocation-focused benchmarks with `-benchmem` and compare repeated runs
on the same machine (keep the machine idle, use `-count=5` and compare
ns/op, B/op and allocs/op; a third-party benchstat is optional and not a
project dependency):

```sh
go test ./benchmarks ./orm ./templates -run '^$' -bench . -benchmem -count=5 \
  > /tmp/foundry-bench.txt
# CPU and allocation profiles for one hot benchmark:
go test ./benchmarks -run '^$' -bench BenchmarkTemplateList24Include \
  -benchtime=2s -cpuprofile /tmp/cpu.out -memprofile /tmp/mem.out
go tool pprof -top /tmp/cpu.out
```

`TestAllocationBudgets` in `benchmarks/alloc_test.go` fails when
template/middleware/cache/ORM hot paths exceed generous allocation ceilings, so
accidental per-row or per-request allocations are caught by `go test ./...`
and `go test -race ./...`. The observer-disabled ORM benchmark confirms that
leaving `orm.SetQueryObserver` nil adds no wrapper allocations.

### Optional PostgreSQL 17 end-to-end validation

For a large PostgreSQL-backed application, keep an end-to-end check after
framework changes (adapt paths and endpoints to your own project):

```sh
# In an application module that imports Foundry:
go mod edit -replace github.com/rroblf01/foundry/v3=/path/to/foundry
go test ./...                                                 # SQLite suite
TEST_DATABASE_URL='postgres://user:pass@127.0.0.1:5432/app?sslmode=disable' \
  go test ./...                                               # PostgreSQL suite
go build -trimpath -tags production -ldflags='-s -w' -o /tmp/app .
# Run /tmp/app serve --addr 127.0.0.1:8090 with the benchmark database, then:
wrk -t4 -c64 -d6s --latency http://127.0.0.1:8090/
```

Record the test environment (Go version, PostgreSQL 17, CPU, `DB_MAX_OPEN_CONNS`,
`DB_MAX_IDLE_CONNS`, `GOMEMLIMIT`) alongside results; recent performance
notes are in `docs/improvements/benchmarks.md`.

## i18n fixtures

The plural suites are generated from CLDR `plurals.json`:

```sh
python3 tools/genpluralrules.py
python3 tools/genpluraldecimals.py
```

`TestPluralCategoryMatchesCLDRSamples` covers the `@integer` fixture and
`TestPluralCategoryMatchesCLDRDecimals` the `@decimal` fixture.

## Migration graph and squash

`showmigrations --graph` prints the dependency graph without touching the
database and flags missing dependencies, cycles and apps with more than one
leaf (a branch requiring `makemigrations --merge`):

```sh
go run . showmigrations --graph
go run . showmigrations --graph blog
```

`makemigrations --squash` folds rename/alter chains and removes elidable
`RunPython` operations. `--no-optimize` keeps the original sequence.

## Make targets

```sh
make vet            # go vet ./...
make test           # go test ./...
make test-race      # go test -race ./...
make test-sqlite    # SQLite engine/compiler/ORM tests
make test-postgres  # PostgreSQL integration matrix (PG_URL override)
make verify         # vet + race suite
```

## Release criteria

A release is ready when all of the following hold:

1. `gofmt -l .` is empty.
2. `go vet ./...` passes.
3. `go test -race ./...` passes.
4. `make test-postgres` passes against PostgreSQL 14+ and the PostGIS oracle
   passes with `TEST_POSTGIS_URL` set.
5. `go.mod` has no dependencies (`TestNoExternalDependencies`).
6. `docs/parity_audit.md`, `README.md` and `CHANGELOG.md` describe the release.
7. No ambiguous `TODO` or stale "not supported" notes remain in documentation.

## Admin accessibility checks

Foundry does not add a browser-automation dependency. The documented
alternative is HTTP-level structural accessibility testing in
`contrib/admin/accessibility_test.go`. It covers the dashboard, changelist,
add/change forms, delete confirmation, object history and bulk-action
confirmation, asserting:

- the `lang` attribute and skip link,
- the `main` landmark,
- column `scope` attributes,
- `aria-label` values for search, actions and row selection,
- `<label for>` associations for form fields.

The Playwright + axe browser smoke suite in `tools/a11y` runs in CI against the
blog example and covers both the admin and the public server-rendered CRUD
(`/posts/`): list/search, add form, validation errors, detail/edit, delete
confirmation, CSRF rejection and axe WCAG checks. The CI `test` job also runs
`go vet -tags production ./...` and `go build -tags production ./...`; the
a11y and production jobs build with `-tags production` and assert development
commands (`runserver`, `shell`) are unavailable. The real external-service
matrix (PostgreSQL, MySQL/MariaDB, PostGIS, S3Mock/MinIO, SMTP/OIDC/SAML/LDAP,
Redis/Memcached) runs in GitHub Actions jobs. It is a separate Node tool, so
the Go module stays dependency-free. Visual, screen-reader and zoom checks that still need a human
remain a manual pre-release step; see `docs/browser_accessibility.md`.

## Assertions

```go
response, _ := client.Get("/posts/")
response.AssertContains(t, "First post")    // also checks for status 200
response.AssertNotContains(t, "Draft")

response, _ = client.Get("/old/")
response.AssertRedirects(t, "/posts/")

testcase.AssertNumQueries(t, ctx, 2, func(ctx context.Context) {
    _, _ = orm.Objects[Post]().PrefetchRelated("Tags").All(ctx)
})
```

`AssertNumQueries` counts only queries run with the context passed to the
function.

The rest of Django's test assertions:

```go
response.AssertTemplateUsed(t, "posts/list.html") // also parents and includes
response.AssertTemplateNotUsed(t, "admin/base.html")
response.AssertInHTML(t, `<h1>Posts</h1>`)
response.AssertJSON(t, `{"count": 1}`)
testclient.AssertHTMLEqual(t, got, want)

testcase.AssertFormError(t, form, "title", "This field is required.")
testcase.OverrideSettings(t, func(s *conf.Settings) { s.Debug = true })
testcase.CaptureOnCommitCallbacks(t, ctx, true, func(ctx context.Context) {
    // code that calls orm.OnCommit
})
```

`AssertTemplateUsed` sees templates rendered with `views.Render` or
`Engine.RenderRequest` for the request. `OverrideSettings` is global, so it
does not belong in parallel tests, and components that read a setting when they
were built keep their value.
