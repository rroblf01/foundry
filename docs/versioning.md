# Versioning, releases and support

Foundry follows [Semantic Versioning](https://semver.org/) on the
`github.com/rroblf01/foundry/v3` module path.

## Compatibility contract

- **Major** versions may change exported API or module paths. Each major has a
  migration guide under `docs/` (for example `migration_2.x_to_3.0.md`).
- **Minor** versions add backward-compatible functionality and may add new
  optional fields to configuration/options structs.
- **Patch** versions contain bug and security fixes without API changes.
- Deprecated identifiers carry a `Deprecated:` comment naming the replacement
  and the first major version in which they may be removed. They are kept for
  at least the remainder of the current major line.
- Go toolchain: the version declared in `go.mod` is the supported minimum.
  Newer Go releases are tested in CI when available.
- Database support: SQLite, PostgreSQL (with optional PostGIS/pgvector/pg_trgm)
  and MySQL/MariaDB form the tested matrix. Features specific to one engine are
  documented as such.

## Release cadence

- Minor releases are cut when a coherent feature set is complete and CI is
  green (roughly every few weeks; there is no fixed calendar promise).
- Patch and security releases are cut as needed. Security reports follow
  [SECURITY.md](https://github.com/rroblf01/foundry/blob/main/SECURITY.md).
- Every release updates `CHANGELOG.md`, `README.md` status, documentation and
  the release gate in `docs/release_checklist.md`.
- CI gates: `gofmt`, `go vet`, race tests, coverage floor, PostgreSQL/MySQL/
  PostGIS integration suites, fuzzing, accessibility checks, examples and
  benchmark smoke tests.
- Third-party extension points are documented in `docs/ecosystem.md`; the
  core module keeps zero external dependencies, while optional integrations
  can live in separate modules that import Foundry.

## Long-term support

There is currently one active development line (`v3.x`) and no separately
staffed LTS branch. Once a stable `v4` line exists, the previous major will
receive security and critical bug fixes for at least six months after the
first `v4` minor release. Projects that need longer support should pin exact
versions and track the changelog.

## Documentation versions

English documentation is published per release under `/en/<version>/` (built
by `tools/build_docs_en.py` into `site/en/`), with `site/en/index.html` and
`site/en/versions.json` listing the available releases and `site/en/latest/`
redirecting to the newest one. The Spanish documentation site is built at the
site root from `docs-es/` with `mkdocs build --strict`. Both sites are rebuilt
in CI and validated by the repository tests; historical English version
directories are kept when a new release is built.

## Upgrading

1. Read the migration guide for the target major and the `CHANGELOG.md`
   entries for every intermediate release.
2. Run `go run . check --deploy` and `go test ./...` in the project.
3. Regenerate migrations only when the changelog says schema output changed,
   and review the diff before applying it.
