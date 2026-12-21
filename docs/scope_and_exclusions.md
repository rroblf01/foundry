# Scope, deliberate divergences and exclusions

Foundry aims to be a Django-style batteries-included framework for Go, not a
line-by-line port of every Django feature. This page records the deliberate
differences so applications can plan around them. Anything listed here has an
alternative pattern or a documented scope boundary; tests cover the supported
alternative where practical.

## ORM and models

- **Multi-table inheritance covers embedded concrete parent models.** A child
  model that embeds a registered parent model gets a child table containing a
  `<parent>_ptr_id` primary-key foreign key (ON DELETE CASCADE) plus child-only
  columns. Queries/jointures load inherited fields automatically, save/delete
  handle both rows, and migrations autodetect the parent-before-child link.
  Parent must have a single-column primary key, child cannot redefine an
  inherited column/field, and inherited M2M relations are accessed through the
  parent model (not copied to the child). Abstract field embedding and proxy
  models (`Meta.ProxyOf`) remain available.
- **SQLite FTS3/4 and FTS5 extensions are supported through a built-in FTS5
  subset.** `CREATE VIRTUAL TABLE ... USING fts5(...)` creates a native virtual
  table backed by an ordinary content B-tree and a shadow inverted index;
  inserts/updates/deletes maintain the index; `MATCH` supports terms, phrases,
  prefixes (`term*`), `AND`/`OR`/`NOT` and table or column matching;
  `DROP TABLE` removes the shadow index. The engine implements unicode
  word tokenization (no stemming/diacritic folding), does not expose BM25/rank
  columns, `snippet()`/`highlight()` auxiliary functions, custom tokenizers or
  other virtual-table modules; `search.SQLiteRanked` applies portable ranking
  after the FTS match. FTS3/4 syntax and `sqlite3` interoperability of the
  custom virtual-table metadata are not claimed.
- **The built-in SQLite engine uses an incremental B-tree path for common
  rowid-table writes.** Single-row appends, updates and deletes without foreign
  keys or overflow cells update table/index trees in place (including page
  splits, separator maintenance and small constant multi-row INSERT batches);
  large multi-row batches, foreign-key tables, overflow payloads, `WITHOUT
  ROWID` tables and multi-row matches fall back to the verified full
  table/index rebuild. Simple single-table SELECTs stream rows for
  filtering/projection/counting and ungrouped `COUNT`/`SUM`/`AVG`/`MIN`/`MAX`
  aggregates without materializing the whole table, and integer primary-key
  equality lookups/updates/deletes use direct rowid paths, while joins, CTEs,
  windows and complex grouped/ordered queries use the general evaluator. Use PostgreSQL/MySQL for write-heavy or multi-million-row
  workloads and keep SQLite datasets sized accordingly.
- **Composite primary keys cannot be targeted by `ForeignKey`/`OneToOne`**,
  matching the existing relation validation; use a single-column key for
  relations.
- **PostgreSQL-only extension types** outside the documented set fall back to
  text or require custom `db/postgres.Config.TypeDecoders`.

## Auth and identity

- **SAML 2.0 covers SP-initiated SSO with signed XML responses/assertions.**
  `BuildSAMLAuthnRequest`, `ParseSAMLResponse`, `SAMLMetadata` and
  `SAMLLoginHandlers` implement HTTP-Redirect AuthnRequest, HTTP-POST
  Response/Assertion, RSA XMLDSig over SHA-1/256/384/512, exclusive/inclusive
  canonical XML, Issuer/Audience/Conditions/Recipient/InResponseTo validation
  and request-ID replay protection. Single Logout, artifact resolution,
  encrypted assertions/NameIDs and IdP metadata XML parsing are not included.
  OAuth2/OIDC social login, generic OIDC discovery, LDAP simple bind/search
  (`ldap://`, `ldaps://`, StartTLS, direct-DN binding) and email verification
  remain built in.
- **LDAP support covers simple bind and user search.** SASL, password modify
  extended operations, referrals, paged search and schema introspection are not
  implemented; use the LDAP server's directory search with
  `UserFilterAttribute` or `UserDNFormat`.
- **Social login identities are matched by verified email** (and provider
  subject claims are retained in `SocialUser.Claims`); there is no separate
  third-party identity table.

## GIS

- The built-in GIS layer targets **PostGIS geometry/point fields, spatial
  lookups, EWKT/WKT/EWKB, PostGIS migrations and a PostGIS raster subset**
  (`Raster`, `RasterBand`, `RasterField`, raster HEXWKB codec, pixel access,
  geotransform, bounds and band statistics). Spatial reference system tables,
  topology, out-db raster bands, overviews and map algebra are not part of the
  core; use raw PostGIS SQL through `orm.Raw` for those operations.
- **SQLite includes a SpatiaLite subset**: the BLOB-Geometry codec
  (start/end markers, SRID, MBR, Point/LineString/Polygon/multi/collections in
  2D/Z/M/ZM), automatic detection in `Geometry.SetDatabaseValue`,
  `GeometryField` storage/scanning, and built-in SQL functions
  `GeomFromText`/`MakePoint`/`AsText`/`AsEWKT`/`ST_SRID`/`ST_GeometryType`/
  `X`/`Y`/`ST_Intersects`/`ST_Contains`/`ST_Within`/`ST_Disjoint`/`ST_Touches`/
  `ST_Equals`/`ST_Overlaps`/`ST_Crosses`/`ST_Covers`/`ST_CoveredBy`/`ST_Distance`/
  `ST_DWithin`/`ST_Area`/`ST_Length`/`ST_Perimeter`/`ST_IsEmpty`/
  `ST_NumGeometries`, wired into ORM spatial lookups on SQLite. Tiny-point and
  compressed SpatiaLite classes, R*Tree indexes, VirtualOGR/VirtualShape and
  the rest of the SpatiaLite function catalogue are not implemented.
- PostgreSQL uses PostGIS geometry/raster columns; SQLite stores SpatiaLite
  BLOB geometry and raster HEXWKB in TEXT/BLOB columns; MySQL geometry/raster
  columns remain text fallbacks without spatial functions.

## HTTP, async and deployment

- **ASGI is not implemented or needed.** Foundry is a Go HTTP framework built
  on `net/http`; goroutines, context cancellation, streaming middleware, SSE
  and WebSocket handlers replace Python's ASGI contract.
- There is no built-in Python-style WSGI/ASGI worker protocol or
  `gunicorn`/`uvicorn` equivalent. Use a Go binary behind `serve` (TLS and
  graceful shutdown included) or a reverse proxy.
- Blocking database queries are not automatically offloaded to goroutines;
  pass the request/operation `context.Context` so cancellation and deadlines
  propagate through the ORM and drivers. See [Concurrency and cancellation](concurrency.md).

## API and admin

- The API layer is JSON-oriented with multipart form uploads; XML/YAML
  renderers and GraphQL are not included. Nested writes support single-column
  relations and run in a transaction; composite-key nested writes must use
  their own endpoints.
- Admin CSV import/export handlers validate through `ModelForm` but do not add
  authorization by themselves; wrap them with the same permission middleware as
  admin views.

## Database and provider-specific SQL

- SQLite/PostgreSQL/MySQL/MariaDB are the tested database matrix. Oracle,
  SQL Server and CockroachDB are not shipped backends.
- Provider-specific SQL extensions are opt-in helpers (`db/postgres`,
  `contrib/postgres`, `contrib/gis`, `search`) rather than blindly serialized
  portable SQL. Raw SQL helpers validate schema identifiers where documented.

## What is intentionally left to deployment or community

- An independent external security audit, infrastructure/proxy hardening and
  threat-model-specific policies are deployment responsibilities; see
  [Security review](security_review.md) and [SECURITY.md](https://github.com/rroblf01/foundry/blob/main/SECURITY.md).
- Third-party integrations live in separate Go modules that import Foundry;
  see [Ecosystem and package map](ecosystem.md).
- English documentation lives in `docs/`, is built directly into `site/en/`
  with strict MkDocs, and is covered by `docs/versioning.md`; the Spanish
  MkDocs site is checked into `site/`.
