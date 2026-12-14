# Migrating from Foundry 1.x to 2.0

> **Status:** 2.0 is not released yet. This document is the upgrade guide and
> the API-freeze policy for the 2.0 line. It is updated as breaking changes are
> accepted; until 2.0 is tagged, 1.1.x remains the stable line.

## 1. Compatibility policy

- **1.x** follows semantic versioning for the public Go API. New options and
  packages are additive; bug fixes do not change behavior silently.
- **2.0** is the first frozen API line. Once tagged, exported identifiers in
  the packages below follow semantic versioning: breaking changes require a
  major release and a deprecation window of at least one minor release.
- Deprecated identifiers carry a `Deprecated:` comment with the replacement
  and the first version where removal is planned.
- Internal packages (`internal/...`) are not part of the compatibility
  contract. Generated locale data, migrations and examples are updated with
  the library.

## 2. Before upgrading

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

## 3. Deprecations in the 1.x line

The following symbols are deprecated in 1.1.x. They remain fully functional
until 2.0, so upgrading within 1.x requires no code changes.

| API | Replacement | Status |
|---|---|---|
| `orm.InBulk`, `(*QuerySet).InBulk`, `foundry.InBulk` | `orm.InBulkBy[T, K]` or `orm.InBulkKeys` | Deprecated in 1.1.19; removal in 2.0 |
| `sqlite.ErrWithoutRowID` | none; `WITHOUT ROWID` is supported and the sentinel is no longer returned | Deprecated in 1.1.19; removal in 2.0 |

The compatibility tests in `orm/deprecated_test.go` still exercise both
`InBulk` forms, and `TestInBulkIsDocumentedAsDeprecated` enforces the
`Deprecated:` documentation.

## 4. Known 2.0 transition points

The following areas are candidates for the 2.0 cleanup. Each item lists the
1.x form, the intended 2.0 form and the migration action. Items are only
breaking once the 2.0 release notes confirm them.

### 4.1 Bulk helpers

- 1.x: `orm.InBulk[T](ctx, []int64)` keeps an `int64` key signature for
  compatibility.
- 2.0: prefer `InBulkBy[T, K]` for arbitrary comparable keys and
  `InBulkKeys` for composite keys.
- Action: replace `InBulk` calls that use non-integer keys with `InBulkBy`.
  Integer-key calls remain supported.

### 4.2 Static-only admin options

- 1.x: `ListDisplay`, `ListFilter`, `SearchFields`, `Ordering` and
  `ReadOnlyFields` are static; the `Get*` hooks recompute them per request.
- 2.0: the hooks are the preferred form for request-dependent behavior;
  static fields remain for simple registrations.
- Action: move tenant/role-dependent lists to the `Get*` hooks. No code change
  is required for static configurations.

### 4.3 Admin checks

- 1.x: the `admin.E*` identifier is stable and catalogued in
  `docs/admin_checks.md`.
- 2.0: identifiers remain stable; new checks require a matrix update or a
  reported bug. Removed checks are documented in the changelog and the parity
  matrix.
- Action: fix new errors before deploying; warnings can be accepted with a
  documented reason.

### 4.4 Locale data

- 1.x: curated and generated locale data in `formats`; runtime registration
  via `RegisterLocale`.
- 2.0: generated data may be regenerated from a newer CLDR release. Use
  `RegisterLocale` for project overrides instead of editing generated files.
- Action: re-run `tools/genlocales`, `tools/genpluralrules.py` and
  `tools/genpluraldecimals.py` only when updating CLDR; do not patch generated
  files by hand.

### 4.5 Database engine features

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

## 5. Step-by-step upgrade

1. Update the module requirement and run `go mod tidy` (Foundry has no
   external dependencies; a non-empty `require` block is an error).
2. Compile and run the full test suite.
3. Run `go run . check --deploy` and resolve all errors.
4. Review `go run . migrate --plan` and `--lint`. Apply migrations in a
   maintenance window when they are destructive.
5. Start the new binary with the old binary still available.
6. Verify login, admin changelists, change forms, history/revert, static files,
   metrics and the health endpoint.
7. Remove the old binary only after the rollback window.

## 6. Rollback

- Stop the new binary and restore the previous binary.
- If migrations are not backward compatible, restore the database backup
  taken in step 2. `migrate --unapply` works for reversible migrations only;
  check the migration's `RunPython`/`RunSQL` reverse before relying on it.
- Restore uploaded files if a migration rewrote storage paths.

## 7. API freeze checklist (2.0)

```
[ ] Public packages reviewed and documented with godoc.
[ ] Deprecated identifiers have a replacement and removal version.
[ ] Examples compile against the frozen API.
[ ] Migration guide updates every breaking change.
[ ] Changelog lists removals and renames.
[ ] CI gates (race, PostgreSQL, PostGIS, coverage, fuzz, a11y) are green.
[ ] Tag v2.0.0 with release notes.
```
