---
description: Write isolated tests with SQLite, PostgreSQL or MySQL, load fixtures, use factories and run fuzzing, benchmarks and migration checks.
---

# Testing, fixtures and quality

> Write isolated tests with SQLite, PostgreSQL or MySQL, load fixtures, use factories and run fuzzing, benchmarks and migration checks.

!!! abstract "Files that you are going to create or modify"
    - `blog/models_test.go` — model and ORM tests with `testcase.New(t)`.
    - `blog/views_test.go` — HTTP tests with `testclient.New(handler)`.
    - `testdata/fixture.json` — fixtures for `env.LoadFixtureData` or `go run . loaddata`.
    - `internal/.../_test.go` — unit tests for internal packages.
    - `Makefile` — `test`, `test-race`, `coverage`, `fuzz-smoke` and `verify` targets.

## 1. Isolated test environments

```go
func TestCrearPost(t *testing.T) {
    env := testcase.New(t) // isolated SQLite per test, cleaned up when it finishes
    post := &Post{Title: "Hello", Slug: "hello", Published: true}
    if err := foundry.Create(env.Ctx, post); err != nil { t.Fatal(err) }
    total, err := foundry.Objects[Post]().Count(env.Ctx)
    if err != nil || total != 1 { t.Fatalf("total=%d err=%v", total, err) }
}
```

Environment options: `WithSQLite(path)`, `WithPostgres(dsn)`, `WithPostgresFromEnv()`, `WithMySQL(dsn)`, `WithMySQLAdmin(adminDSN)`, `WithMySQLFromEnv()`, `WithModels(...)`, `WithMigrations(...)`, `WithoutSchema()`. The environment creates a temporary schema/database, installs it as the default database and removes it when the test ends. `env.Transaction(t, func(ctx context.Context) { ... })` (method of `*testcase.Environment`) runs with rollback and even rolls back if there is a panic.

## 2. Fixtures and factories

```json
[
  {"model":"blog.Post","pk":10,"fields":{"Title":"Hello","Slug":"hello","Published":true}}
]
```

```go
env := testcase.New(t)
env.LoadFixtureData(t, []byte(fixtureJSON))

factory := testcase.NewFactory(t, func(p *Post, seq int) {
    p.Title = fmt.Sprintf("Post %d", seq)
    p.Slug = fmt.Sprintf("post-%d", seq)
})
post := factory.Create(env.Ctx, func(p *Post) { p.Published = true })
lote := factory.CreateMany(env.Ctx, 5)
factory.Reset()
```

Fixtures support natural keys, relations and M2M, transactions and sequence resets; `dumpdata` exports them. Factories go hand in hand with `testcase.Set(post, "Title", "new")` for complex-typed fields.

## 3. Testclient and checks

```go
client := testclient.New(handler)
resp, err := client.Get("/blog/")
if err != nil { t.Fatal(err) }
if resp.StatusCode != 200 { t.Fatalf("status=%d", resp.StatusCode) }
resp, err = client.Post("/accounts/login/", url.Values{
    "username": {"admin"},
    "password": {"pw"},
})
if err != nil { t.Fatal(err) }
// The client keeps cookies, follows redirects optionally and resolves CSRF.
```

```bash
go vet ./...
go test -race -count=1 ./...
go test -coverprofile=/tmp/cover.out ./...
go run . check
```

`testclient` supports cookies, redirects, CSRF and session login. Project checks include settings, models, fields and admin; `check --deploy` validates production security.

## 4. Fuzzing, benchmarks and migrations

```bash
# SQLite fuzzers (SQL parser and record decoding)
go test ./db/sqlite -run '^$' -fuzz FuzzParseSQL -fuzztime=30s
go test ./db/sqlite -run '^$' -fuzz FuzzDecodeRecord -fuzztime=30s

# Benchmarks (templates, middleware, ORM, cache, admin 1M, forms, migrations)
go test ./benchmarks ./contrib/admin ./orm ./forms ./migrations ./templates \
  -run '^$' -bench . -benchtime=1x
go test ./benchmarks ./orm ./templates -run '^$' -bench . -benchmem -count=5

# Migration lint and graph
go run . migrate --lint
go run . showmigrations --graph
```

`TestAllocationBudgets` in `benchmarks/alloc_test.go` fails if the template/middleware/cache/ORM hot paths exceed generous allocation limits; the observer-disabled ORM benchmark confirms that leaving `orm.SetQueryObserver` set to `nil` adds no wrapper allocations. To validate an external application such as Btrady against PostgreSQL 17, add a local `replace` in its `go.mod` and run `go test ./...` with `TEST_DATABASE_URL` (the general method is in `docs/testing.md#benchmarks`); Btrady's measurements and results are in `docs/improvements/benchmarks.md`.

The real integration suite uses a matrix of PostgreSQL 14/15/16/17 with `pgvector` and the `hstore`/`citext`/`ltree`/`pg_trgm` extensions, PostGIS 14/15/16/17 (geometry union oracle), MariaDB 10.11/11 and MySQL 8.0/8.4. The repository coverage threshold is 68% and CI runs matrices for databases, storage, authentication protocols, cache, accessibility, production with TLS, fuzzing, coverage and benchmarks.

The Playwright + axe suite in `tools/a11y` covers the admin and the server-rendered public CRUD (`/posts/`): listing/search, creation, validation errors, detail/edit, delete confirmation, CSRF rejection and axe WCAG rules. CI builds with `-tags production`, verifies that `runserver` and `shell` are unavailable in the production binary and runs the full external-service matrix in GitHub Actions.

### Local integration stack

`docker-compose.yml` starts all services: PostgreSQL 17 with `pgvector`, PostGIS 16, MariaDB 11, MySQL 8.4, Redis, Memcached, Mailpit, MinIO, S3Mock, mock-oauth2-server, SimpleSAMLphp and OpenLDAP. The script waits for each service and seeds the LDAP fixture:

```bash
tools/integration.sh up     # or make integration-up
tools/integration.sh test   # or make integration-test
tools/integration.sh down   # or make integration-down (deletes volumes)
```

Integration tests skip cleanly if their `TEST_*` variable is missing. Set `TEST_REQUIRE_SERVICES=TEST_DATABASE_URL,TEST_MYSQL_URL` (comma-separated list) to turn a missing required dependency into a failure; CI enables it in every job with services.

### Real protocol integrations

Protocol tests are gated by environment variables and skip when no server is available. They cover SMTP delivery with Mailpit, S3 upload/download, multipart and presigned URLs against S3Mock and real MinIO, OAuth/OIDC discovery + PKCE against mock-oauth2-server, SP-initiated SAML login against SimpleSAMLphp, LDAP search/bind plus direct DN bind against OpenLDAP and real concurrent counters in Redis and Memcached (the `DatabaseCache` ones run in the PostgreSQL and MySQL jobs). The `docker run` commands, the `docker compose` stack and the `TEST_*` variables are documented in `docs/testing.md` (section *Protocol integration tests*).

```bash
# Example runs
TEST_S3_ENDPOINT=http://127.0.0.1:9090 TEST_S3_BUCKET=foundry-test \
  go test ./files -run TestS3StorageIntegration -v
TEST_OIDC_ISSUER=http://127.0.0.1:18081/default \
  go test ./contrib/auth -run TestSocialLoginOIDCIntegration -v
TEST_SAML_IDP_URL=http://127.0.0.1:18082 \
  TEST_SAML_SP_ENTITY_ID=http://127.0.0.1:18083/sp \
  TEST_SAML_SP_ACS_URL=http://127.0.0.1:18083/sp/acs \
  go test ./contrib/auth -run TestSAMLSimpleSAMLphpIntegration -v
TEST_LDAP_URL=ldap://127.0.0.1:1389 TEST_LDAP_BASE_DN=dc=example,dc=com \
  TEST_LDAP_BIND_DN=cn=admin,dc=example,dc=com TEST_LDAP_BIND_PASSWORD=admin \
  TEST_LDAP_USERNAME=alice TEST_LDAP_PASSWORD=secret \
  go test ./contrib/auth -run TestLDAPBackendIntegration -v
```

## 5. More examples: complete HTTP test

```go title="blog/views_test.go"
package blog

import (
    "net/http"
    "strings"
    "testing"

    "github.com/rroblf01/foundry/v3"
    "github.com/rroblf01/foundry/v3/testcase"
    "github.com/rroblf01/foundry/v3/testclient"
)

func TestBlogIndex(t *testing.T) {
    env := testcase.New(t)
    post := &Post{Title: "Hello", Slug: "hello", Body: "Content", Published: true}
    if err := foundry.Create(env.Ctx, post); err != nil {
        t.Fatal(err)
    }

    handler := foundry.Patterns(foundry.Include("blog/", URLs))
    client := testclient.New(handler)
    resp, err := client.Get("/blog/")
    if err != nil {
        t.Fatal(err)
    }
    if resp.StatusCode != http.StatusOK {
        t.Fatalf("status = %d", resp.StatusCode)
    }
    if !strings.Contains(resp.Text(), "Hello") {
        t.Fatalf("body = %s", resp.Text())
    }
}
```

### Run the full suite

```bash title="Terminal"
go test ./... -count=1
go test -race ./... -count=1
go test -coverprofile=/tmp/cover.out ./...
go run . check
go run . check --deploy
```

!!! tip "SQLite by default, PostgreSQL/MySQL when needed"
    `testcase.New(t)` uses fast isolated SQLite. To integrate with PostgreSQL or MySQL add the `WithPostgresFromEnv()`/`WithMySQLFromEnv()` options and define the environment variables in CI.
