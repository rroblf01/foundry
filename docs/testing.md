# Testing Foundry

Foundry's test suite uses only the Go toolchain and SQLite/PostgreSQL servers
you already have. Nothing is installed on the operating system.

## Quick checks

```sh
go vet ./...
go test ./...
go test -race ./...
```

`go test ./...` also enforces the zero-dependency rule in `deps_test.go`:
`go.mod` must not contain `require` or `replace` directives and every import
must be standard library or `github.com/rroblf01/foundry/v2/...`.

## PostgreSQL integration tests

The PostgreSQL suite needs a reachable server. The repository ships a
`docker-compose.yml` for local use:

```sh
docker compose up -d postgres
export TEST_DATABASE_URL='postgres://foundry:foundry@127.0.0.1:5432/foundry?sslmode=disable'
go test ./orm ./migrations ./forms ./contrib/admin ./fixtures ./sessions ./cache \
  ./testcase ./contrib/auth ./db/postgres ./db/sqlite ./internal/query ./i18n
```

Tests that need the server skip themselves when `TEST_DATABASE_URL` is unset.
PostgreSQL extension tests (`hstore`, `citext`, `ltree`, `pg_trgm`, `vector`)
skip when an extension is unavailable. CI uses the `pgvector/pgvector:pg16`
image and runs `CREATE EXTENSION IF NOT EXISTS pg_trgm` plus
`CREATE EXTENSION IF NOT EXISTS vector` before the integration suite; locally
you can do the same with `psql`.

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

The oracle compares our area and symmetric difference with
`ST_Union(ST_MakeValid(...))` for overlapping, non-convex, holed, shared-vertex,
self-tangent and disjoint polygons, overlapping MultiPolygons, polygon-only
GeometryCollections and disjoint multi-part unions, plus a deterministic
100-case randomized suite of partially overlapping radial polygons
(`TestGeometryUnionRandomPostGISOracle`). The test skips when `TEST_POSTGIS_URL` is
unset or PostGIS cannot be enabled.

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
go run ./cmd/foundry migrate --lint
go run ./cmd/foundry migrate --lint blog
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

The smoke suite covers templates, admin with one million rows, ORM
create/filter/aggregate/first, nested JOIN lookups, form binding, the squash
optimizer and the migration graph:

```sh
go test ./benchmarks ./contrib/admin ./orm ./forms ./migrations \
  -run '^$' -bench . -benchtime=1x -count=1
```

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
go run ./cmd/foundry showmigrations --graph
go run ./cmd/foundry showmigrations --graph blog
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
blog example. It is a separate Node tool, so the Go module stays
dependency-free. Visual, screen-reader and zoom checks that still need a human
remain a manual pre-release step; see `docs/browser_accessibility.md`.
