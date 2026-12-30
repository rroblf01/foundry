# Services guide

This guide covers Foundry's application services: persistent jobs and
schedules, S3 storage, HTTP email providers, Redis/tiered cache and search.

## 1. Jobs and workers

The `jobs` package stores jobs in the same database as the application.

```go
queue := jobs.NewQueue(connection)
if err := queue.Install(ctx); err != nil {
    log.Fatal(err)
}

id, err := queue.Enqueue(ctx, "send-welcome", payload,
    jobs.MaxAttempts(5),
    jobs.RunAt(time.Now().Add(time.Minute)),
)
```

Run a worker in every application instance (or a dedicated process):

```go
worker := jobs.NewWorker(queue, map[string]jobs.Handler{
    "send-welcome": func(ctx context.Context, payload []byte) error {
        return sendWelcome(ctx, payload)
    },
})
go worker.Run(ctx) // stops when ctx is cancelled
```

- PostgreSQL reserves work with `FOR UPDATE SKIP LOCKED`; SQLite uses a write
  transaction. Multiple workers are safe.
- Failed jobs retry with exponential backoff (1s, 2s, ... capped at one hour)
  until `MaxAttempts`. `Worker.Backoff` replaces the policy.
- `Worker.OnError` receives handler failures. `Worker.RunOnce` processes one
  job and is convenient in tests and CLI commands.
- Job states: `pending`, `running`, `done`, `failed`.

### Periodic schedules

```go
if err := queue.AddSchedule(ctx, "daily-digest", 24*time.Hour, nil, time.Now()); err != nil {
    log.Fatal(err)
}
scheduler := &jobs.Scheduler{Queue: queue, PollInterval: time.Minute}
go func() {
    for {
        if _, err := scheduler.RunOnce(ctx); err != nil {
            log.Println(err)
        }
        select {
        case <-ctx.Done():
            return
        case <-time.After(scheduler.PollInterval):
        }
    }
}()
```

`Scheduler.RunOnce` enqueues every due schedule and advances `next_run`. The
schedule table is `foundry_jobs_schedules`; jobs are `foundry_jobs`. Both are
created by `Queue.Install`.

### Singleton jobs with leases and fencing

For periodic or one-shot work that must run on only one node at a time, wrap it
with `jobs.Singleton`. The lease is renewed while the callback runs; losing the
lease cancels the callback context and returns `jobs.ErrLeaseLost`. Each
acquisition gets a monotonically increasing `FencingToken` that can be stored or
checked by writes:

```go
store := jobs.NewDBLeaseStore(connection) // or NewInMemoryLeaseStore / NewRedisLeaseStore(client)
leader := &jobs.Singleton{Store: store, Name: "daily-digest", TTL: 30 * time.Second}
ran, err := leader.Run(ctx, func(ctx context.Context, lease jobs.Lease) error {
    // Include lease.FencingToken in guarded writes/updates.
    return runDigest(ctx, lease.FencingToken)
})
_ = ran // false when another node holds the lease
```

`DefaultLease` is five minutes. The DB and Redis stores are safe across
processes; an expired lease can be taken over immediately, with token
incremented so stale workers are fenced.

## 2. S3 storage

`files.S3Storage` implements `files.Storage` with AWS Signature Version 4 and
no external SDK.

```go
storage := files.NewS3Storage("my-bucket", "eu-west-1", accessKey, secretKey)
storage.Prefix = "uploads"
storage.BaseURL = "https://cdn.example.com/uploads"
files.DefaultStorage = storage
```

For MinIO or another S3-compatible service:

```go
storage.Endpoint = "http://127.0.0.1:9000"
storage.PathStyle = true
```

- `Save` hashes the object, streams it through a temporary file and returns the
  stored key (including `Prefix`).
- `Open`, `Delete`, `Exists` and `URL` use the returned key.
- `SessionToken` enables temporary credentials.
- `Path` returns an error: S3 objects have no local path.
- `PresignedURL(method, key, expires)` creates signed GET/PUT/HEAD URLs valid
  for up to 7 days; the secret key never appears in the URL.
- `UploadMultipart` uploads large objects in parts, and `Save` switches to
  multipart automatically above `MultipartThreshold` (64 MiB by default).
- `PartSize` controls the multipart chunk size (8 MiB by default).

### Image processing

`files` also provides standard-library image resizing and thumbnails for JPEG,
PNG and GIF:

```go
thumb, format, err := files.Thumbnail(content, 320)
banner, format, err := files.Resize(content, files.ResizeOptions{
    Width: 1200, Height: 400, Fit: "cover", Format: "jpeg", Quality: 82,
})
```

`Fit` supports `contain` (default, preserves aspect inside the box), `cover`
(crops to fill) and `fill` (stretches). `ImageDimensions` returns width, height
and format without decoding the full image.

## 3. Transactional email providers

The existing `email.Backend` interface has HTTP implementations:

```go
email.DefaultBackend = &email.SendGrid{APIKey: os.Getenv("SENDGRID_KEY")}
// or
email.DefaultBackend = &email.Mailgun{APIKey: key, Domain: "mg.example.com"}
// or
email.DefaultBackend = &email.Postmark{ServerToken: token}
```

All providers call `Message.Validate`, support text/HTML bodies, CC/BCC,
`Reply-To` and attachments, and report non-2xx responses as errors. `Endpoint`
overrides the default API URL for proxies and tests.

## 4. Redis client, locks and cache

The `redis` package is a pooled RESP2 client with no external dependencies:

```go
client, err := redis.NewClient(redis.Options{
    Addr:     "127.0.0.1:6379",
    Username: "app",       // optional ACL username
    Password: "secret",
    DB:       1,
    PoolSize: 10,
})
// Or: options, err := redis.ParseURL("rediss://user:pass@host:6380/1")
if err := client.Ping(ctx); err != nil { log.Fatal(err) }
defer client.Close()
```

- Commands: `Do`, `Pipeline` (`Do` then `Exec`), `Scan`, `Subscribe`/`Receive` Pub/Sub, and `Script` (`EVALSHA` with `EVAL` fallback).
- Credentials/TLS: ACL `AUTH`, `SELECT`, `CLIENT SETNAME`, TLS with system roots or custom `TLSConfig`, dial/read/write timeouts and context cancellation.
- Locks: `client.TryLock(ctx, key, ttl)` uses `SET NX PX`; `Lock.Unlock` and `Lock.Extend` compare the owner token in Lua so another process cannot release or renew your lock.
- `cache.LocMemCache.MaxBytes` bounds local memory with LRU eviction and reports `bytes`/`evictions` stats. `cache.NewTieredCache(local, remote)` adds L1/L2 reads with optional promotion (`Promote`), graceful L2 failure fallback (`StrictL2` to opt out), Pub/Sub invalidation (`SubscribeInvalidation`) and distributed `GetOrSetDistributed` using Redis locks while keeping local singleflight first.
- `cache.RedisCache` is built on this client: `Settings.CacheBackend = "redis"` supports `CacheServers` URLs or plain addresses plus `CachePassword`/`CacheDB`/`CacheTLS`/pool options. Bulk operations use pipelines, `Clear` scans only the configured prefix/version, and `IncrementWindow` provides atomic fixed-window counters for `RateLimit`, `Throttle` and login limits.
- `client.Stats()` and `cache.RedisCache.Stats()` report pool and command counters; pass them to `observability.StatsHandler`.

## 5. Search

Portable search uses `icontains` OR across fields:

```go
posts, err := search.Filter(orm.Objects[Post](), term, "Title", "Body").All(ctx)
```

With no fields it searches every text field (`CharField`, `TextField`,
`SlugField`, `EmailField`, `URLField`).

PostgreSQL full-text search uses `to_tsvector('simple', ...)`,
`plainto_tsquery` and `ts_rank`:

```go
posts, err := search.PostgresRanked[Post](ctx, term, "Title", "Body")
count, err := search.PostgresCount[Post](ctx, term)
```

The `simple` dictionary does not stem; add a PostgreSQL expression index on the
same vector for large tables. Field names are validated against the model
schema, and table/column identifiers are quoted from that schema.

Use `PostgresRankedConfig`/`PostgresCountConfig` to choose another dictionary
such as `english` or `spanish`; dictionary names are validated before being
embedded in SQL. MySQL/MariaDB FULLTEXT indexes are supported by
`MySQLRanked`/`MySQLCount` using `MATCH ... AGAINST (... IN NATURAL LANGUAGE
MODE)`.

SQLite supports native FTS5 virtual tables, including BM25 ranking,
`snippet()`, `highlight()` and configurable `unicode61`/`ascii`/`porter`
tokenizers:

```sql
CREATE VIRTUAL TABLE posts_fts USING fts5(title, body);
INSERT INTO posts_fts (title, body) VALUES ('Hello', 'World');
SELECT rowid, title FROM posts_fts WHERE posts_fts MATCH 'hello OR world';
```

```go
posts, err := search.SQLiteRanked[Post](ctx, term, "Title", "Body")
```

`SQLiteRanked` issues a `MATCH` query against the FTS5 table and applies
portable relevance ranking (earlier fields weigh more). The built-in engine
supports terms, quoted phrases, prefixes (`term*`), `AND`/`OR`/`NOT`, table or
column matching, updates/deletes with shadow-index rebuild and `DROP TABLE`
cleanup. `bm25()`, `snippet()` and `highlight()` SQL functions, column weights
and `unicode61`/`ascii`/`porter` tokenizers (with `remove_diacritics`,
`tokenchars` and `separators`) are implemented; FTS3/4 and the trigram tokenizer
are not. For tables without an FTS5 table, `search.PortableRanked[T]`
filters with `icontains` and orders matches with `search.Rank`; `search.Rank`
can also reorder an already-loaded slice without another query.

## Signing

`signing` is Django's `django.core.signing`: values are tamper-proof, not
encrypted. Use a different salt per purpose.

```go
signer := signing.New("unsubscribe")            // uses Settings.SecretKey
token, err := signer.Dumps(map[string]int{"user": 7})
var data map[string]int
err = signer.Loads(token, 24*time.Hour, &data)  // signing.ErrExpired / ErrBadSignature
```

## Mail to staff, flush and session expiry

- `email.MailAdmins(ctx, subject, text)` and `email.MailManagers` use
  `Settings.Admins`, `Managers`, `ServerEmail` and `EmailSubjectPrefix`.
- `go run . sendtestemail you@example.com` (or `--admins`) checks the mail
  settings; the command is available when the project imports `email`.
- `go run . flush` deletes all rows of the installed models and keeps the
  schema. Pass `--no-input` to skip the confirmation.
- `session.SetExpiry(d)` overrides the session lifetime; `0` ends it with the
  browser and a negative value restores the default.

Attach files with `message.Attach(name, contentType, data)` (an empty type is
guessed) or `message.AttachFile(path)`.

## Logging, server errors and session cookie settings

- Server errors (`ServerError`, panics) are logged with `slog`; add your own
  observer with `web.OnServerError`. When the project imports `email`, `Debug`
  is off and `Settings.Admins` is set, they are also mailed to the admins.
- `LogLevel`, `LogFormat` (`text`/`json`) or `Logger` configure the logger.
- `SessionCookieName`, `SessionCookieAge`, `SessionCookieDomain`,
  `SessionCookiePath`, `SessionCookieSameSite`, `SessionExpireAtBrowserClose`
  and `SessionSaveEveryRequest` mirror Django's settings.

## Behaviour to rely on

- `NamespaceCache.Clear` removes only its namespace; on backends that cannot
  list keys (memcached, custom) it returns `cache.ErrClearUnsupported`.
- Job schedules need an interval of at least one second.
- A worker whose claim expired does not record its result; `OnError` receives
  `jobs.ErrClaimLost`.
- The audit middleware records the connection address. Behind a proxy that
  replaces `X-Forwarded-For`, set `MiddlewareOptions.TrustForwardedFor`.
- `tenancy.Scope` leaves the query unfiltered when there is no tenant;
  `tenancy.ScopeStrict` matches nothing instead.
