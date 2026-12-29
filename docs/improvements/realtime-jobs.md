# Real-time and background jobs improvements

Implemented in Foundry v3.18.0 on top of `channels` (Hub, WebSocket, SSE,
Redis/Postgres brokers) and `jobs` (queues and workers).

## Distributed presence

`channels.Presence` (in `channels/presence.go`) provides room membership with
TTL heartbeats:

```go
type Presence interface {
    Join(ctx context.Context, room, member string, ttl time.Duration) error
    Leave(ctx context.Context, room, member string) error
    Members(ctx context.Context, room string) ([]string, error)
    Count(ctx context.Context, room string) (int, error)
    CountPrefix(ctx context.Context, roomPrefix string) (int, error)
}
```

Three implementations:

- `NewInMemoryPresence()`: single-instance rooms with expiry cleanup;
- `NewRedisPresence(client)`: sorted sets scored by expiry plus Redis Lua
  cleanup and `SCAN` prefix counts, supports multiple application nodes;
- `NewPostgresPresence(connection)` / `DBPresence`: SQL table with expiry
  timestamps and `Install(ctx)` for schema creation (also usable with SQL DB
  drivers where supported).

Typical uses are WebRTC viewer slots, broadcaster ownership/grace windows,
presence lists and global counters per room prefix. Members carry a timeout
and are cleaned lazily; heartbeats refresh TTL.

## SSE replay and `Last-Event-ID`

`channels.ReplayBuffer` (in `channels/replay.go`) keeps a bounded per-room
ring of events:

- `Add(room, event, data, at)` assigns monotonic IDs (or `Record(id, ...)`
  accepts an explicit ID);
- `Since(room, lastID)` returns events after `lastID` in order;
- SSE integration parses the request `Last-Event-ID` header and replays missed
  events before streaming live messages, then continues with assigned IDs so
  reconnecting clients do not lose or duplicate events;
- buffer size is bounded; oldest events are evicted explicitly.

## Distributed peer/room messaging

`channels` gained `MemberRoom` and `PublishMember` helpers on top of the
existing `Broker` interface (in-memory, Redis Pub/Sub and PostgreSQL LISTEN/
NOTIFY brokers). A peer connected to node A can receive a targeted message
published from node B without adding application-specific routing tables.
Redis/Postgres brokers already support cross-instance fan-out for Hub rooms;
presence adds the missing membership/capacity view.

## Singleton leases for periodic tasks

`jobs.Singleton` (in `jobs/singleton.go`) coordinates one active leader across
workers/instances:

```go
leader, ok, err := singleton.Acquire(ctx)
if !ok { return } // another node owns the lease
defer leader.Release()
ctx = leader.Context() // cancelled when lease is lost
token := leader.FencingToken()
```

Available lease stores:

- `NewInMemoryLeaseStore()` for tests/single process;
- `NewDBLeaseStore(connection)` with `Install(ctx)` (SQL table with primary
  name, owner, fencing token and expiry);
- `NewRedisLeaseStore(client)` with Lua scripts for atomic acquire/renew/
  release and token checks.

`Acquire` performs initial claim; a background renewal keeps the lease alive
while the task runs; `Lost()` closes and the leader context is cancelled on
renewal failure. `FencingToken` increments on each new owner so workers can
reject stale writes. `Run(ctx, fn)` combines the cycle. This is suitable for
auction closers, cleanup jobs, sitemap rebuilds or any periodic singleton task
in a multi-replica deployment.

## Graceful drain

`web.Drain` (in `web/drain.go`) coordinates shutdown:

- `NewDrain()` creates an inactive drain; `Start()` flips it to draining and
  closes `Done()`;
- `Draining()` is used by readiness handlers (`foundry.ReadinessHandlerWithDrain`)
  to return 503 immediately;
- `Middleware` attaches the drain context to requests, so SSE/WebSocket
  handlers can select on `web.DrainDone(ctx)` and close cleanly;
- `OnStart(hook)` registers callbacks for notification/logging.

The production `serve` command wires signals to stop accepting new
connections, wait for in-flight requests and terminate active streams within a
timeout.

## Verification

- `channels/presence_replay_test.go`: in-memory/Redis/DB presence TTL and
  prefix counters, replay ordering and reconnect.
- `jobs/singleton_test.go`: exclusive acquisition, renewal, lost-lease
  cancellation, fencing tokens and release.
- `web/drain_test.go`: readiness flip, middleware cancellation and handler
  shutdown.
- Redis/Postgres broker integration tests pass with the service suite.
