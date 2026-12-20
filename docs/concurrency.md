# Concurrency and cancellation

Foundry uses Go's `net/http` and goroutines instead of Python's WSGI/ASGI
model. This page records the expectations for request-scoped work, database
access and background tasks.

## Request lifecycle

- Every `web.Handler` receives an `*http.Request`; use `r.Context()` for all
  database, cache, email and outbound HTTP calls.
- `context.Context` is propagated by the ORM, database drivers, migrations,
  cache/network clients, email and jobs. Cancelling a request context or
  exceeding its deadline returns the context error from blocking operations
  instead of continuing work in the background.
- Streaming handlers (SSE, WebSocket, `web.WithStreaming`) receive a cancelable
  request context and must stop when `<-r.Context().Done()` fires. The
  middleware layer detects streaming/upgrade requests and bypasses response
  buffering while preserving `http.Flusher`, `http.Hijacker`, `http.Pusher`
  and `io.ReaderFrom` where applicable.
- `serve` configures timeouts and graceful shutdown; shutdown cancels the
  listener and waits for in-flight requests according to the configured grace
  period.

## Databases and transactions

- A single `*orm.QuerySet` is safe to build and clone concurrently as long as
  callers do not mutate the same value after sharing it; create a new queryset
  per request (the generated `Queryset` hook in `api.ViewSet` does this).
- `orm.Atomic(ctx, fn)` starts a transaction (or a savepoint when nested) and
  attaches it to the context passed to `fn`. All ORM calls using that context
  stay on the transaction; use `orm.InAtomic(ctx)` to detect it. Never share a
  transaction context across goroutines.
- PostgreSQL and MySQL drivers use pooled connections and honor context
  cancellation while acquiring a connection and exchanging protocol messages.
  SQLite serializes writers with exclusive POSIX advisory locks, allows
  concurrent readers with shared locks, and checks context deadlines before
  operations.
- Model instances are ordinary values and are not safe for concurrent
  mutation without external synchronization. In particular, `RefreshFromDB`
  and `Save` mutate the receiver; protect shared instances or reload per
  request.

## Background work

- `jobs.Queue` stores jobs in the database and reserves them atomically
  (`FOR UPDATE SKIP LOCKED` on PostgreSQL, write transactions on SQLite).
  Workers heartbeat their lease while a handler runs; `RecoverStale` requeues
  jobs whose lease expired. Pass the worker context to handlers and honor
  cancellation to stop promptly during shutdown.
- `email.AsyncBackend` collects delivery errors and drains on `Close`; its
  queue is process-local, so use a persistent provider/job pipeline when
  deliveries must survive process restarts.
- `channels.Hub` is safe for concurrent Subscribe/Publish/Close. When connected
  to a `channels.Broker`, publishing uses the provided context; transport
  errors are returned by `PublishContext` and do not undo local delivery.

## Tests

Cancellation behavior is covered by driver/ORM tests (canceled query contexts
return `context.Canceled`), streaming context tests in `web`/`channels`, job
shutdown tests (`Worker.Run` returns `context.Canceled`) and async email
cancellation tests. Run the race detector for concurrency-sensitive changes:

```sh
TZ=UTC go test -race -count=1 ./...
```
