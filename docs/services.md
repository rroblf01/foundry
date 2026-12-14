# Services guide

This guide covers the v2.3 application services: persistent jobs, S3 storage,
HTTP email providers and database search.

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
go scheduler.Run(ctx)
```

`Scheduler.RunOnce` enqueues every due schedule and advances `next_run`. The
schedule table is `foundry_jobs_schedules`; jobs are `foundry_jobs`. Both are
created by `Queue.Install`.

## 2. S3 storage

`files.S3Storage` implements `files.Storage` with AWS Signature Version 4 and
no external SDK.

```go
storage := files.NewS3Storage("my-bucket", "eu-west-1", accessKey, secretKey)
storage.Prefix = "uploads"
storage.BaseURL = "https://cdn.example.com/uploads"
forms.DefaultStorage = storage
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
- Presigned URLs and multipart uploads are not implemented; use a CDN/public
  bucket or add a presigner above this storage.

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

## 4. Search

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
