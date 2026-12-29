# Post-v3.18 improvements review

v3.18.0 completed the F1–F10 performance backlog. The items below were
reviewed for value and fit with Foundry's zero-dependency, opt-in architecture.

## Implemented after review

Items 1 (fragment cache tag), 2 (keyset/cursor pagination), 3 (request-scoped
loader), 5 (cgroup memory budget), 6 (session revocation/versioning) and 7
(online migration helpers) are implemented with tests and documentation. Item
8 is covered by the concrete wiring guide in
[cluster-scaling.md](cluster-scaling.md) instead of a new package, because
topology and secret/cache wiring are application-specific.

The original design notes follow for reference; the API examples above are
authoritative:

- **Fragment cache:** `Engine.FragmentCache` +
  `{% cache key timeout [tags...] %}{% endcache %}` +
  `Engine.InvalidateFragmentTag`.
- **Cursor pagination:** `QuerySet.PageByCursor(ctx, limit, cursor)`.
- **Request loader:** `orm.NewLoader[T]()` (`Load`, `LoadMany`, `Prime`,
  `Invalidate`, `Clear`, configurable `BatchWindow`/`MaxBatch`).
- **Memory budget:** `serve` applies 90% of a finite cgroup limit unless
  `GOMEMLIMIT`/`GOGC` is set.
- **Session revocation:** `auth.SessionVersioning`,
  `auth.NewCacheSessionVersionStore`, `auth.RevokeUserSessions` and
  `auth.RevokeSession`.
- **Online migrations:** `Concurrently` on index operations, `--lock-timeout`,
  `--statement-timeout`, `ApplyOptions.LockWait`/`StatementTimeout` and
  `migrations.BatchedBackfill`.

## Deferred

Item 4 (template-to-Go code generation / typed contexts) is deliberately not
implemented now: compiled expressions and cached access plans already remove
the repeated reflection in the hot path, while a code generator would add a
large build-time surface and generated-code drift risk. Revisit it only if
profiles on uncached dynamic pages show reflection remains dominant.

## Original design notes

## 1. Template fragment cache tag (implemented)

Add a `{% cache key ttl [tags...] %}` template tag backed by `cache.Cache`
(including `TieredCache`) with:

- byte-budgeted entries and local singleflight;
- tag-based invalidation (`DeleteTag`) and Pub/Sub propagation;
- opt-in per-template or per-block enablement, defaulting to disabled.

**Why:** complements full-page caching for authenticated pages where only a
card list, sidebar or price block is shared; reduces rendering and DB work with
bounded memory.

**Files:** `templates/parser.go`, `templates/render.go`, `cache/`.

## 2. Keyset/cursor pagination in the ORM (implemented)

Add cursor pagination helpers using deterministic ordered keys
(`(created_at, id)` etc.):

- `QuerySet.After(...)`/`PageByCursor` returning `(items, nextCursor, error)`;
- optional approximate/cached totals or `HasMore` instead of `COUNT(*)`;
- validation of matching `OrderBy` fields and direction.

**Why:** `OFFSET` scans and discards rows on deep catalog pages; keyset keeps
cost constant. Btrady mitigates with page caching but rare filters and deep
pages remain `OFFSET`.

**Files:** `orm/queryset.go`, `orm/paginate.go`.

## 3. Request-scoped DataLoader / identity map (implemented)

Provide a small generic per-request loader:

- cache loaded entities by model+primary key for the request lifetime;
- coalesce identical queries in flight;
- expose a loader for batch-by-ID queries with a configurable window.

**Why:** avoids duplicate queries from templates/services within one request
without retaining cross-request memory; complements `orm.Batch` by making
batching automatic for repeated lookups.

**Files:** `orm/loader.go` (new), context helpers in `web.RequestState`.

## 4. Template-to-Go code generation / typed contexts (deferred)

Optional build-time generator that turns parsed templates into Go render
functions or typed context structs, eliminating remaining reflection and
`map[string]any` lookups.

**Why:** largest remaining single-app CPU win for uncached dynamic pages and
forms; low impact where full-page HTML caches already exist.

**Files:** `templates/` plus `cmd/foundry` generator.

## 5. Runtime memory budget from cgroups (implemented)

Read `/sys/fs/cgroup/memory.max` (v2) / memory limit (v1) in `serve` and
configure `debug.SetMemoryLimit` and a memory-aware GC target when the user has
not explicitly set `GOMEMLIMIT`/`GOGC`.

**Why:** prevents OOM kills and uncontrolled heap growth in containers without
requiring per-deployment tuning (Btrady currently sets `GOGC=75` and
`GOMEMLIMIT=256MiB` manually).

**Files:** `cmd`/`serve`, new `runtimeutil` helper, docs.

## 6. Authentication session revocation/versioning (implemented)

Add an optional per-user session version or revocation set integrated with
`contrib/auth` and cache session stores:

- increment version on password change, logout-all, suspension or deletion;
- invalidate sessions across replicas through cache/Pub/Sub;
- expose helpers to revoke a single session.

**Why:** immediate “logout everywhere” and ban enforcement in clusters; cookie
or Redis sessions currently have rotation but no global per-user revocation.

## 7. Online migration helpers (implemented)

Add explicit helpers/checks for zero-downtime schema changes:

- PostgreSQL `CREATE INDEX CONCURRENTLY` option for index operations;
- migration lock timeout and statement timeout settings;
- batched backfill helper and expand/contract documentation/checklist.

**Why:** large tables cannot take long locks during rolling deployments.

## 8. Cluster bootstrap recipe/package (documented recipe)

A `foundrycluster` (or documented setup helper) that wires from one config:
tiered cache + invalidation, Redis sessions, broker, presence, rate limits,
singleton leases, readiness/drain and OTLP exporter.

**Why:** reduces boilerplate and configuration drift when enabling the
v3.18 primitives; no new runtime primitive required.

---

## Application-level work that is not framework work

Some scaling work belongs in each application rather than Foundry:

- Btrady moving WebRTC/SSE room state, rate limits, sessions and caches to
  Redis/PG broker mode;
- Btrady moving `media/` to `files.S3Storage` or a shared volume;
- configuring PgBouncer/read replicas and per-replica pool sizes;
- moving image processing/cleanup into `jobs.Worker` processes;
- wiring OTLP collectors and production dashboards;
- adding keyset pagination to application-specific catalog queries if not
  covered by the future ORM helper.

Foundry already ships the underlying bridges for these; the application must
choose topology and operate the external services.
