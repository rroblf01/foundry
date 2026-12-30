# Migrations guide

Foundry migrations mirror Django's workflow: `makemigrations`, `migrate`,
`showmigrations`, `sqlmigrate`, linting, squashing and now fake/initial-fake
runs, cross-process locking and operation simplification.

## 1. Standard workflow

```sh
go run . makemigrations
go run . migrate --plan
go run . migrate
go run . showmigrations --plan
go run . migrate --lint
```

- `makemigrations --empty/--merge/--squash/--check/--run-python/--name`.
- `migrate --plan`, `--unapply <app>`, `--rollback N`, `--lint`.
- `showmigrations --plan/--graph`.
- `sqlmigrate <app> <name>` prints SQL without applying it; a unique prefix
  such as `0002` is enough.
- `makemigrations --dry-run` prints the files without writing them.

## 2. Faking migrations

Use `--fake` when the database schema already matches the migration:

```sh
go run . migrate --fake
go run . migrate myapp --fake
```

The migration operations are applied to the in-memory state and recorded in
`foundry_migrations`, but no DDL/DML is executed. `--fake` cannot be combined
with `--plan`, `--lint`, `--unapply` or `--rollback`.

`--fake-initial` is safer for adopting an existing database:

```sh
go run . migrate --fake-initial
```

For migrations whose name ends in `initial`, Foundry checks whether every table
created by `CreateModel` already exists. Only then is the migration recorded as
faked; otherwise it runs normally. Table detection uses `sqlite_master` on
SQLite and `information_schema.tables` on PostgreSQL/MySQL.

## 3. Migration locking

Every non-plan migration run acquires a row in `foundry_migration_lock`.
- A second concurrent run receives `migrations.ErrLocked`.
- Locks older than `MigrationLock.TTL` (default one hour) are treated as stale
  and replaced.
- The lock is released after success or failure.
- `ApplyOptions.SkipLock` disables locking for controlled maintenance scripts.

The lock is created automatically and works on SQLite, PostgreSQL and
MySQL/MariaDB.

### Online and zero-downtime helpers

- PostgreSQL indexes can use `migrations.CreateIndex{..., Concurrently: true}` (or `AddIndex` with `Index.Concurrently`), which emits `CREATE INDEX CONCURRENTLY`. Migrations containing concurrent indexes run outside a transaction automatically; explicitly setting `Atomic: true` on such a migration is rejected. SQLite/MySQL reject `Concurrently`.
- `migrate --lock-timeout=10s` sets `ApplyOptions.LockWait` so a migration run waits for another holder to release `foundry_migration_lock` instead of failing immediately with `ErrLocked`.
- `migrate --statement-timeout=30s` sets `ApplyOptions.StatementTimeout` for PostgreSQL atomic migrations (`SET LOCAL statement_timeout`).
- `migrations.BatchedBackfill(ctx, connection, table, primaryKey, batchSize, fn)` iterates integer primary keys in committed batches and invokes `fn(ctx, tx, ids)` per batch, keeping locks short for online backfills. Use idempotent updates and a separate deploy step; combine with the expand/contract pattern: add nullable/new columns, deploy code writing both, backfill in batches, then enforce constraints and remove old columns in a later migration.

## 4. Optimizing one migration

```sh
go run . optimizemigration myapp 0002_combined --check
go run . optimizemigration myapp 0002_combined
```

`optimizemigration` runs the migration optimizer over that migration's
operations (rename folding, repeated `AlterField`, `AddField`/`RemoveField`
pairs, elidable `RunPython`, etc.) and rewrites the generated Go file in place.
The previous file is kept as `<name>.go.bak`. `--check` reports whether the
migration can be optimized without writing. Migrations containing closures or
other non-serializable operations are reported as errors.

## 5. Squashing and graph checks

`makemigrations --squash` uses the same optimizer across an app and writes a
replacement migration. `showmigrations --graph` prints dependencies, branches,
leaves and missing edges. `migrate --lint` reports destructive operations,
missing backfills, irreversible operations and partially applied squashed
migrations.

## 6. Backend notes

- SQLite and PostgreSQL are the primary development/production targets.
- MySQL/MariaDB use `BIGINT AUTO_INCREMENT` recorder IDs and `DATETIME(6)`
  timestamps; `migrate --fake-initial` works via `information_schema`.
- All DDL operations run inside a transaction unless `Atomic` is false.

## Migrating to a specific migration

As in Django, name a migration (a unique prefix is enough) or `zero`:

```sh
go run . migrate blog 0002   # apply up to 0002, or revert everything after it
go run . migrate blog zero   # revert the whole app
```

Migrations of other apps that depend on a reverted one are reverted first.

## Renaming fields and models

When a field or model disappears and an identical one appears, `makemigrations`
asks whether it was renamed, as Django does, and generates `RenameField` or
`RenameModel` so the data is kept. Without a terminal it assumes **no**, prints a
warning and you can confirm explicitly:

```sh
go run . makemigrations --rename Post.Title:Headline --rename Article:Story
```

Rename a model and its fields in two separate runs. The implicit join tables
involved are renamed with the model (`AlterJoinTable`), so many-to-many links
are kept.

After a forward `migrate` (and after `flush`) the content types and the
add/change/delete/view permissions of every model are created, as Django does.
`flush` keeps the migration history.
