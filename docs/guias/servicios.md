---
description: Run background jobs, store files in S3, send mail with HTTP providers and use caching and search.
---

# Application services

> Run background jobs, store files in S3, send mail with HTTP providers and use caching and search.

!!! abstract "Files you are going to create or modify"
    - `main.go` — installs the queue with `queue.Install(ctx)` and starts workers/scheduler.
    - `jobs.go` — registers job handlers and periodic tasks.
    - `settings.go` — database, SMTP/S3 credentials and cache.
    - `tools/` — operational scripts and the `tools/bench_http.py` benchmark.
    - `media/` — local storage when not using S3.

## 1. Persistent jobs

```go
queue := jobs.NewQueue(connection)
if err := queue.Install(ctx); err != nil { log.Fatal(err) }

id, err := queue.Enqueue(ctx, "send-welcome", []byte(payload),
    jobs.MaxAttempts(5),
    jobs.RunAt(time.Now().Add(time.Minute)),
)
_ = id

worker := jobs.NewWorker(queue, map[string]jobs.Handler{
    "send-welcome": func(ctx context.Context, payload []byte) error {
        return sendWelcome(ctx, payload)
    },
})
go func() {
    if err := worker.Run(ctx); err != nil && !errors.Is(err, context.Canceled) {
        log.Println("worker:", err)
    }
}()

// Periodic tasks
if err := queue.AddSchedule(ctx, "daily-digest", 24*time.Hour, nil, time.Now()); err != nil {
    log.Fatal(err)
}
scheduler := &jobs.Scheduler{Queue: queue, PollInterval: time.Minute}
go func() {
    ticker := time.NewTicker(time.Minute)
    defer ticker.Stop()
    for {
        if _, err := scheduler.RunOnce(ctx); err != nil {
            log.Println("scheduler:", err)
        }
        select {
        case <-ctx.Done():
            return
        case <-ticker.C:
        }
    }
}()
```

PostgreSQL reserves work with `FOR UPDATE SKIP LOCKED` and SQLite uses a write transaction, so multiple workers are safe. Failed jobs retry with exponential backoff (1s, 2s, ... up to 1 hour) until `MaxAttempts`; `Worker.OnError`, `Worker.RunOnce` and `Worker.Backoff` control error handling, testing and the retry policy. Job states are `pending`, `running`, `done` and `failed`. The tables are `foundry_jobs` and `foundry_jobs_schedules`, created by `Queue.Install`.

For work that must run on a single node, use `jobs.Singleton` with a `LeaseStore` (`NewInMemoryLeaseStore`, `NewDBLeaseStore(conn)` or `NewRedisLeaseStore(client)`; `DBLeaseStore.Install(ctx)` creates its table). It renews the lease while running, cancels the context and returns `jobs.ErrLeaseLost` if it is lost, and exposes a monotonic `FencingToken` to protect writes; the default `TTL` is `jobs.DefaultLease` (5 minutes). `Singleton.Run` returns `ran=false` when another node holds the lease.

## 2. Storage and S3

```go
storage := files.NewS3Storage("my-bucket", "eu-west-1", accessKey, secretKey)
storage.Prefix = "uploads"
storage.BaseURL = "https://cdn.example.com/uploads"
files.DefaultStorage = storage

// MinIO / compatible:
storage.Endpoint = "http://127.0.0.1:9000"
storage.PathStyle = true

// Direct streaming upload (stored name, bytes, error):
key, written, err := files.StreamToStorage(storage, "uploads", r.Body)
_, _ = key, written
```

Local disk or memory storage also implements `files.Storage`. S3 uses SigV4 without an external SDK (it supports session tokens), stores objects with a hash and returns the key with its prefix, and supports `PresignedURL` (GET/PUT/HEAD up to 7 days) and multipart uploads (`UploadMultipart`; `Save` switches automatically above `MultipartThreshold`, 64 MiB by default, with a `PartSize` of 8 MiB). `Open`, `Delete`, `Exists` and `URL` use the returned key; `Path` returns an error because S3 objects have no local path.

### Image processing

`files` also includes resizing and thumbnails with the standard library for JPEG, PNG and GIF:

```go
thumb, format, err := files.Thumbnail(content, 320)
banner, format, err := files.Resize(content, files.ResizeOptions{
    Width: 1200, Height: 400, Fit: "cover", Format: "jpeg", Quality: 82,
})
```

`Fit` supports `contain` (default, preserves the aspect ratio inside the box), `cover` (crops to fill) and `fill` (stretches). `ImageDimensions` returns width, height and format without decoding the full image.

## 3. Email

```go
email.DefaultBackend = &email.SendGrid{APIKey: os.Getenv("SENDGRID_KEY")}
// &email.Mailgun{APIKey: key, Domain: "mg.example.com"}
// &email.Postmark{ServerToken: token}
// Included backends: console, SMTP, locmem and HTTP.

msg := &email.Message{
    From:    "Team <team@example.com>",
    To:      []string{"user@example.com"},
    Cc:      []string{"copy@example.com"},
    ReplyTo: []string{"support@example.com"},
    Subject: "Hello",
    Text:    "Content",
    HTML:    "<p>Content</p>",
}
err := email.Send(ctx, msg)
```

Providers validate the message, support text/HTML, CC/BCC, Reply-To and attachments, and return an error on non-2xx responses. `Endpoint` overrides the API URL for proxies and tests. SMTP (`email.SMTPBackend`) includes TLS (STARTTLS or implicit TLS) and connection reuse; `email.NewAsyncBackend` provides asynchronous delivery and `email.SendTemplated` provides localized templates.

## 4. Cache and search

```go
store := cache.NewLocMemCache("")
_ = store.Set(ctx, "key", "value", 5*time.Minute)
value, ok := store.Get(ctx, "key")
_, _ = value, ok
ns := cache.NewNamespaceCache(store, "products:")
_ = ns.Set(ctx, "list", data, time.Minute)
_ = ns.Clear(ctx)

// Portable search, SQLite FTS5 or PostgreSQL full-text
results, err := search.Filter(foundry.Objects[Post](), "go", "Title", "Body").All(ctx)
posts, err := search.PostgresRanked[Post](ctx, "go", "Title", "Body")
total, err := search.PostgresCount[Post](ctx, "go")
sqlitePosts, err := search.SQLiteRanked[Post](ctx, "go", "Title", "Body")
```

Caching supports memory, file, database, memcached and redis, with expiration, namespaces, tags, atomic counters, generational invalidation and bulk operations. `LocMemCache.MaxBytes` bounds memory with LRU eviction; `TieredCache` combines a local L1 and a remote L2 with optional promotion (`Promote`), graceful degradation on L2 failures (`StrictL2` to propagate them), Pub/Sub invalidation (`SubscribeInvalidation`) and `GetOrSetDistributed` with Redis locks and local singleflight. The Redis client has a connection pool, AUTH/ACL, TLS, database selection, pipelines, Pub/Sub, Lua scripts and token-based locks (`TryLock`/`Unlock`/`Extend`). `RedisCache` supports `redis://`/`rediss://` URLs and uses prefix-bounded `SCAN`+`DEL` in `Clear`; its `IncrementWindow` implements Lua atomic windows used by `RateLimit`, `Throttle` and login limits. `middleware.PageCache` and `middleware.CacheMiddleware` cover full pages.

Portable search uses `icontains` OR; with no fields it searches every text field (`CharField`, `TextField`, `SlugField`, `EmailField`, `URLField`). SQLite supports FTS5 virtual tables with `MATCH`, `bm25()`, `snippet()`, `highlight()`, configurable tokenizers and `search.SQLiteRanked`; PostgreSQL uses `to_tsvector`/`plainto_tsquery`/`ts_rank` with field validation, and `PostgresRankedConfig`/`PostgresCountConfig` let you choose another dictionary (for example `english` or `spanish`). `MySQLRanked`/`MySQLCount` use `MATCH ... AGAINST (... IN NATURAL LANGUAGE MODE)` on FULLTEXT indexes. For tables without FTS5, `search.PortableRanked[T]` filters with `icontains` and orders with `search.Rank`, which can also reorder an already-loaded slice.

## 5. More examples: integrating jobs and cache in `main.go`

```go title="main.go"
func main() {
    connection, err := orm.Connection(context.Background(), "default")
    if err != nil {
        log.Fatal(err)
    }
    queue := jobs.NewQueue(connection)
    if err := queue.Install(context.Background()); err != nil {
        log.Fatal(err)
    }

    worker := jobs.NewWorker(queue, map[string]jobs.Handler{
        "send-email":    sendEmailHandler,
        "process-image": processImageHandler,
    })
    go worker.Run(context.Background())

    foundry.Execute(Settings)
}
```

```go title="jobs.go"
func enqueueWelcome(ctx context.Context, userID int64) error {
    queue := jobs.NewQueue(mustConnection(ctx))
    payload, _ := json.Marshal(map[string]any{"user_id": userID})
    _, err := queue.Enqueue(ctx, "send-email", payload,
        jobs.MaxAttempts(5),
        jobs.RunAt(time.Now().Add(30*time.Second)),
    )
    return err
}
```

```go title="settings.go"
email.DefaultBackend = &email.SMTPBackend{
    Host:     os.Getenv("SMTP_HOST"),
    Port:     587,
    Username: os.Getenv("SMTP_USER"),
    Password: os.Getenv("SMTP_PASSWORD"),
}
cache.Default = cache.NewLocMemCache("")
```

!!! tip "Testing a handler without a worker"
    Use `worker.RunOnce(ctx)` in a test or CLI command; it reports whether it processed a job and any queue/worker errors. Handler failures are retried up to `MaxAttempts` and reported to `Worker.OnError`. For periodic tasks use `queue.AddSchedule` and call `scheduler.RunOnce(ctx)` from your loop or cron.
