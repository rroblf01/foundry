# Migrating from Foundry 2.x to 3.0

> **Status:** 3.0.0 is released. The module is published as
> `github.com/rroblf01/foundry/v3`; 2.x remains available at
> `github.com/rroblf01/foundry/v2`.

## 1. Module path

Go requires the major-version suffix, so update every import:

```go
import "github.com/rroblf01/foundry/v2"    // 2.x
import "github.com/rroblf01/foundry/v3"    // 3.x
```

Subpackages (`/orm`, `/forms`, `/api`, `/contrib/admin`, ...), example modules
and generated projects use the same `/v3` suffix. Update `go.mod` with:

```sh
go get github.com/rroblf01/foundry/v3@v3.0.0
go mod tidy
```

The command-line tool is `github.com/rroblf01/foundry/v3/cmd/foundry@v3.0.0`.

## 2. Removed deprecated APIs

The deprecation window announced in 2.x ended with this release:

| Removed | Replacement |
|---|---|
| `orm.InBulk`, `(*QuerySet).InBulk`, `foundry.InBulk` | `orm.InBulkBy[T, K]` or `orm.InBulkKeys` |
| `sqlite.ErrWithoutRowID` | none; `WITHOUT ROWID` is supported and the sentinel is no longer returned |

Replace integer-key calls with `InBulkBy[T, int64]`; composite keys use
`InBulkKeys`. Remove error comparisons against `ErrWithoutRowID`.

## 3. New capabilities (non-breaking)

- MySQL/MariaDB backend: `EngineMySQL` / `mariadb`, `db/mysql`, `dbshell`.
- Realtime: `channels.Hub`, `channels.SSE`, `channels.WebSocket`.
- Plugins: `plugins.Registry`, lifecycle, middleware, routes and hooks.
- Ecosystem guides: `docs/realtime.md`, `docs/plugins.md`, `docs/cookbook.md`
  and `docs/ecosystem.md`.

## 4. Upgrade checklist

```sh
go build ./...
go vet ./...
go test -race ./...
go run . check --deploy
go run . migrate --plan
go run . migrate --lint
```

1. Back up the database and uploaded files.
2. Rewrite imports to `/v3` and run `go mod tidy`.
3. Replace removed bulk helpers with `InBulkBy`/`InBulkKeys`.
4. Run the full gate on staging, then deploy the binary and migrations.
5. Keep the previous binary for rollback.

## 5. API freeze

The 3.x line continues the 2.x semantic-versioning policy: identifiers are
frozen, breaking changes need a new major and a deprecation window of at least
one minor release. Deprecated identifiers must carry a `Deprecated:` comment
with their replacement and removal version.
