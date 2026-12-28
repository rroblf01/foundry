# Performance improvements

This folder tracks the performance work planned from the profiling of Btrady against PostgreSQL 17 and the HTTP benchmark of Foundry. Each page records what was implemented, how it was verified and what remains as future work.

## Implemented in this pass

| Area | Improvement | Main files | Status |
| --- | --- | --- | --- |
| PostgreSQL driver | Reuse one read buffer per connection for protocol messages | `db/postgres/conn.go` | Done |
| PostgreSQL driver | Decode `DataRow` messages in one pass without a temporary `[][]byte` | `db/postgres/protocol.go` | Done |
| PostgreSQL driver | Expose `RemainingRows` and `ScanValues` on result rows | `db/postgres/conn.go` | Done |
| ORM | Preallocate result slices to the exact remaining row count | `orm/queryset.go`, `db/postgres/conn.go` | Done |
| ORM | Fast scalar scanner for integer foreign keys and nullable pointers, including `SelectRelated` joins | `orm/scan.go`, `orm/relations.go` | Done |
| HTTP | Pool `gzip.Writer` instances across compressed responses | `middleware/gzip.go` | Done |
| Templates | Precompute lowercase filter lookup keys, skip empty argument allocations and look up custom filters without re-lowercasing | `templates/parser.go`, `templates/filters.go`, `templates/template.go` | Done |

## Documents

- [PostgreSQL driver](postgresql-driver.md)
- [ORM scanning and query execution](orm.md)
- [Templates and HTTP middleware](templates-and-http.md)
- [Benchmarks and verification](benchmarks.md)
- [Pending backlog](pending.md)

## Principles

1. No third-party dependencies: all changes stay in the standard library and Foundry packages.
2. Keep the existing so no caller-visible API or semantic change is required.
3. Fall back to the generic reflection scanner when a model uses JSON, custom named types, composite keys or unsupported column shapes.
4. Validate every change with the unit suite, race detector where relevant, SQLite/PostgreSQL tests and benchmarks.
