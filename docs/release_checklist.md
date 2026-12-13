# v1.0.0 release checklist

This is the concrete gate for the roadmap acceptance criteria. Run it from the
repository root on the release commit.

## Code quality

- [ ] `gofmt -l .` prints nothing.
- [ ] `go vet ./...` passes.
- [ ] `go test -race -count=1 ./...` passes.
- [ ] `go mod tidy -diff` prints nothing and `TestNoExternalDependencies`
      passes.

## Databases

- [ ] PostgreSQL 16 matrix passes:

  ```sh
  TEST_DATABASE_URL='postgres://foundry:foundry@127.0.0.1:5433/foundry?sslmode=disable' \
    go test -count=1 -p 1 ./orm ./migrations ./forms ./contrib/admin \
    ./fixtures ./sessions ./cache ./testcase ./contrib/auth ./db/postgres \
    ./db/sqlite ./internal/query ./i18n
  ```

- [ ] PostGIS union oracle passes:

  ```sh
  TEST_POSTGIS_URL='postgres://foundry:foundry@127.0.0.1:5434/foundry?sslmode=disable' \
    go test ./db/postgres -run TestGeometryUnionPostGISOracle -v
  ```

- [ ] SQLite parser and record fuzzers run for at least 30 seconds without
      findings.

## Admin

- [ ] `go test ./contrib/admin -run 'TestAdminCheckCatalog|TestAdminHTMLGolden|TestNegative|TestAdminChangelistQueryBudget'`
      passes.
- [ ] `docs/admin_checks.md` matches the source (enforced by
      `TestAdminCheckCatalog`).
- [ ] Negative permission tests cover changelist, add, change, delete, object
      history, autocomplete and bulk actions; inline visibility is covered by
      `TestInlinePermissions`.
- [ ] Golden HTML covers dashboard, changelist, add, change, delete and object
      history (`UPDATE_GOLDEN=1` regenerates them intentionally).
- [ ] Changelist query budget stays at two queries for a plain admin
      (`TestAdminChangelistQueryBudget`).
- [ ] One-million-row benchmark completes and is recorded:

  ```sh
  go test ./contrib/admin -run '^$' -bench BenchmarkAdminChangelistMillion -benchtime=1x
  ```

- [ ] Playwright + axe smoke suite passes against the blog example:

  ```sh
  cd tools/a11y
  npm ci
  npx playwright install --with-deps chromium
  A11Y_BASE_URL=http://127.0.0.1:8000 npm test
  ```

## Internationalization

- [ ] `go test ./formats` passes, including `TestCLDRLocaleIntegrity`.
- [ ] `formats.SupportedLocales()` reports at least 650 identifiers.
- [ ] The 117 CLDR locales without Gregorian date data are documented as
      explicit fallbacks in `docs/parity_audit.md`.

## Documentation and release

- [ ] `README.md`, `CHANGELOG.md` and `docs/parity_audit.md` match the code.
- [ ] `docs/roadmap.md` marks the completed phases.
- [ ] CI is green on `main` for `test`, `fuzz`, `postgres`, `postgis` and
      `a11y`.
- [ ] Tag `v1.0.0` with release notes and publish benchmarks.

## Explicit exclusions

- ASGI is not implemented: Go's goroutines and `net/http` replace it.
- SQLite FTS is out of scope.
- Provider-specific SQL beyond the documented opt-in helpers is out of scope.
