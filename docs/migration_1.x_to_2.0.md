# Migrating from Foundry 1.x to 2.0

> **Status:** 2.0.0 is released. The import path is now
> `github.com/rroblf01/foundry/v2`; 1.1.x remains available at
> `github.com/rroblf01/foundry` for projects that have not migrated yet. This
> document is the upgrade guide and the API-freeze policy for the 2.x line.

## 1. Compatibility policy

- **1.x** follows semantic versioning for the public Go API. New options and
  packages are additive; bug fixes do not change behavior silently.
- **2.0** is the first frozen API line. Exported identifiers follow semantic
  versioning: breaking changes require a major release and a deprecation
  window of at least one minor release. The module path carries the `/v2`
  suffix required by Go modules.
- Deprecated identifiers carry a `Deprecated:` comment with the replacement
  and the first version where removal is planned.
- Internal packages (`internal/...`) are not part of the compatibility
  contract. Generated locale data, migrations and examples are updated with
  the library.

## 2. Module path migration

2.0 is published as `github.com/rroblf01/foundry/v2`. Go requires the major
version suffix for v2+, so every import must move:

```go
import "github.com/rroblf01/foundry"    // 1.x
import "github.com/rroblf01/foundry/v2" // 2.x
```

The same applies to subpackages (`/orm`, `/forms`, `/contrib/admin`, ...) and
to generated projects. Update `go.mod`:

```sh
go mod edit -module example.com/myapp
go get github.com/rroblf01/foundry/v2@v2.0.0
```

Then rewrite imports with your editor, `gofmt -w`, and run `go mod tidy`. The
command-line tool is now `github.com/rroblf01/foundry/v2/cmd/foundry@v2.0.0`.

## 3. Before upgrading

1. Read `CHANGELOG.md` for every release between your version and the target.
2. Run the full gate on a staging copy:

   ```sh
   go build ./...
   go vet ./...
   go test -race ./...
   go run . check --deploy
   go run . migrate --plan
   go run . migrate --lint
   ```

3. Back up the database and uploaded files.
4. Keep the previous binary available for rollback.

## 4. Deprecations carried into 2.0

The following symbols are deprecated. The 2.0 freeze keeps them so the module
path change is the only required migration; removal is planned for 3.0.

| API | Replacement | Status |
|---|---|---|
| `orm.InBulk`, `(*QuerySet).InBulk`, `foundry.InBulk` | `orm.InBulkBy[T, K]` or `orm.InBulkKeys` | Deprecated in 1.1.19; retained through 2.x, removal in 3.0 |
| `sqlite.ErrWithoutRowID` | none; `WITHOUT ROWID` is supported and the sentinel is no longer returned | Deprecated in 1.1.19; retained through 2.x, removal in 3.0 |

The compatibility tests in `orm/deprecated_test.go` still exercise both
`InBulk` forms, and `TestInBulkIsDocumentedAsDeprecated` enforces the
`Deprecated:` documentation.

## 5. Transition points after 2.0

The module path is the only breaking change in 2.0. The following areas are
forward-looking guidance for 2.x and 3.0. Each item lists the 1.x/2.x form,
the intended form and the migration action.

### 5.1 Bulk helpers

- 1.x: `orm.InBulk[T](ctx, []int64)` keeps an `int64` key signature for
  compatibility.
- 2.0: prefer `InBulkBy[T, K]` for arbitrary comparable keys and
  `InBulkKeys` for composite keys.
- Action: replace `InBulk` calls that use non-integer keys with `InBulkBy`.
  Integer-key calls remain supported.

### 5.2 Static-only admin options

- 1.x: `ListDisplay`, `ListFilter`, `SearchFields`, `Ordering` and
  `ReadOnlyFields` are static; the `Get*` hooks recompute them per request.
- 2.0: the hooks are the preferred form for request-dependent behavior;
  static fields remain for simple registrations.
- Action: move tenant/role-dependent lists to the `Get*` hooks. No code change
  is required for static configurations.

### 5.3 Admin checks

- 1.x: the `admin.E*` identifier is stable and catalogued in
  `docs/admin_checks.md`.
- 2.0: identifiers remain stable; new checks require a matrix update or a
  reported bug. Removed checks are documented in the changelog and the parity
  matrix.
- Action: fix new errors before deploying; warnings can be accepted with a
  documented reason.

### 5.4 Locale data

- 1.x: curated and generated locale data in `formats`; runtime registration
  via `RegisterLocale`.
- 2.0: generated data may be regenerated from a newer CLDR release. Use
  `RegisterLocale` for project overrides instead of editing generated files.
- Action: re-run `tools/genlocales`, `tools/genpluralrules.py` and
  `tools/genpluraldecimals.py` only when updating CLDR; do not patch generated
  files by hand.

### 5.5 Database engine features

- 1.x: SQLite supports raw `SELECT`, recursive and non-recursive CTEs,
  subqueries, joins, aggregates and index DDL. Recursive evaluation is
  iterative, deduplicates `UNION` results, and fails with `ErrNotSupported`
  after 1,000 iterations when a recursive member never terminates. PostGIS
  unions overlap-safe MultiPolygon and polygon-only GeometryCollection values,
  merging their parts iteratively.
- 2.0: unsupported paths continue to return `ErrNotSupported`; they are not
  silently approximated.
- Action: bound recursive queries with a `WHERE` predicate. Mixed geometry
  collections (points, lines and polygons together) still use their component
  parts and are not dissolved by the polygon union.

## 6. Step-by-step upgrade

1. Change every import to `github.com/rroblf01/foundry/v2`, update the
   module requirement to `v2.0.0` and run `go mod tidy` (Foundry has no
   external dependencies; a non-empty `require` block is an error).
2. Compile and run the full test suite.
3. Run `go run . check --deploy` and resolve all errors.
4. Review `go run . migrate --plan` and `--lint`. Apply migrations in a
   maintenance window when they are destructive.
5. Start the new binary with the old binary still available.
6. Verify login, admin changelists, change forms, history/revert, static files,
   metrics and the health endpoint.
7. Remove the old binary only after the rollback window.

## 7. Rollback

- Stop the new binary and restore the previous binary.
- If migrations are not backward compatible, restore the database backup
  taken in step 2. `migrate --unapply` works for reversible migrations only;
  check the migration's `RunPython`/`RunSQL` reverse before relying on it.
- Restore uploaded files if a migration rewrote storage paths.

## 8. API freeze checklist (2.0)

```
[x] Public packages build and are documented with godoc.
[x] Deprecated identifiers have a replacement and removal version (3.0).
[x] Examples compile against the frozen /v2 API.
[x] Migration guide documents the module-path change.
[x] Changelog lists the 2.0.0 release.
[x] CI gates (race, PostgreSQL, PostGIS, coverage, fuzz, a11y) are green.
[x] Tag v2.0.0 with release notes.
```
