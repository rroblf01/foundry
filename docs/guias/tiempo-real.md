---
description: Publish events with a room hub, serve Server-Sent Events, mount RFC 6455 WebSockets and extend Foundry with plugins.
---

# Realtime and plugins

> Publish events with a room hub, serve Server-Sent Events, mount RFC 6455 WebSockets and extend Foundry with plugins.

!!! abstract "Files you are going to create or modify"
    - `realtime.go` — creates the `channels.Hub` and the SSE/WebSocket handlers.
    - `urls.go` — mounts `/events/` and `/ws/` protected with `auth.LoginRequired`.
    - `settings.go` — middleware, sessions and static files.
    - `templates/` — page with `EventSource` or `new WebSocket(...)` if you serve the client.

## 1. Room hub

```go
hub := channels.NewHub()
defer hub.Close()

sub := hub.Subscribe("project:42", 32)
defer sub.Close()

hub.Publish("project:42", "task.updated", []byte(`{"id":7}`))
hub.PublishJSON("project:42", "task.created", map[string]any{"id": 8})

for msg := range sub.Messages() {
    log.Printf("%s: %s", msg.Event, msg.Data)
}
```

Messages are copied on publish and slow subscribers drop messages when their buffer is full, so a slow client does not block the application. `RoomCount` reports subscribers and `Close` closes every subscription.

## 2. Server-Sent Events

```go
handler := channels.SSE(channels.SSEOptions{
    Hub:       hub,
    Room:      func(r *web.Request) string { return "project:" + r.Param("id") },
    KeepAlive: 15 * time.Second,
    Retry:     3 * time.Second,
})
root := foundry.Patterns(foundry.Path("projects/<int:id>/events/", handler))
```

The handler sends `Content-Type: text/event-stream`, disables proxy buffering, sends keep-alive comments and `event:`/`data:` frames, and stops when the request context is cancelled. If `Room` is nil, the room defaults to the request path. In nginx do not buffer these routes.

## 3. WebSocket

```go
wsHandler := channels.WebSocket(channels.WebSocketOptions{
    Hub:  hub,
    Room: func(r *web.Request) string { return "project:" + r.Param("id") },
})
root := foundry.Patterns(foundry.Path("ws/projects/<int:id>/", wsHandler))
```

The client sends text messages with the JSON envelope:

```json
{"event":"task.created","data":{"id":8}}
```

The server publishes the envelope to the room and broadcasts published room messages to all connected clients. Ping/pong/close, fragmented messages and a 1 MiB limit are handled. As with SSE, if `Room` is nil the room defaults to the request path. For custom protocols use `channels.Upgrade`, `Conn.ReadMessage`, `Conn.WriteMessage`, `Conn.WriteJSON` and `Conn.Close` directly.

## 3.1 Presence, SSE replay and drain

`channels.Presence` keeps room members with TTL/heartbeat (`InMemoryPresence`, `RedisPresence` and `NewPostgresPresence`, which accepts any `db.DB`). `Join`/`Leave`/`Members`/`Count`/`CountPrefix` work for WebRTC or global counters; crashed clients expire on their own. For peer-targeted messages use `channels.MemberRoom(id)` and `hub.PublishMember(id, event, payload)`.

`channels.NewReplayBuffer(size)` (256 by default) enables monotonic IDs and SSE resume with `Last-Event-ID`: `hub.SetReplayBuffer(buffer)` and pass `Replay: buffer` in `SSEOptions`. Memory is bounded by the number of events per room.

For graceful shutdown create `drain := foundry.NewDrain()`, mount `web.Adapt(foundry.ReadinessHandlerWithDrain(checks, drain))` and pass `Drain` in `ProductionOptions` (or assign `settings.Drain` to share it with `serve`). While draining, readiness returns 503, SSE/WebSocket streams exit when the channel closes (`web.DrainDone(r.Context())`) and in-flight requests finish before `ShutdownTimeout`. `drain.OnStart` lets you close rooms or your own resources.

## 4. Scaling and plugins

```go
// Multiple instances: connect an external broker to the local hub.
go func() {
    for msg := range brokerMessages {
        hub.Publish(msg.Room, msg.Event, msg.Data)
    }
}()

// Plugin with lifecycle, hooks, middleware and routes.
type AuditPlugin struct{ plugins.Base }

func (AuditPlugin) Name() string { return "audit" }
func (AuditPlugin) Init(ctx *plugins.Context) error {
    ctx.Registry.AddMiddleware(myMiddleware)
    ctx.Registry.AddRoutes(foundry.Path("audit/", auditView))
    ctx.Registry.AddHook("after-save", func(ctx context.Context, payload any) error {
        return nil
    })
    return nil
}

registry := plugins.NewRegistry()
_ = registry.Register(AuditPlugin{})
_ = registry.Load(ctx, map[string]map[string]any{"audit": {}})
_ = registry.Start(ctx)
defer registry.Stop(ctx)
```

The hub is per process; for multiple nodes use `channels.NewRedisBroker(client)` or `channels.NewPostgresBroker(pool)` (or another broker) and connect it with `Hub.Connect`. Redis Pub/Sub does not have the 8 KB `NOTIFY` limit and is fire-and-forget, so durable delivery needs another transport; `PostgresBroker` uses JSON with base64 in `NOTIFY` (8000-byte limit, ~5.9 KiB of payload). `Hub.PublishContext` returns broker transport errors while `Publish` keeps its fire-and-forget signature; remote messages are delivered to local subscribers, self-echoes are ignored using a per-hub origin id and a broker failure degrades to per-instance rooms. Any custom broker implements the `Publish(ctx, topic, payload)` / `Subscribe(ctx, topic, handler)` pair, where `handler` is `func(payload []byte)`. `plugins` offers registration with initialization order, hooks, middleware and extension routes.

## 5. More examples: protection and JavaScript client

### Protected routes and `Origin` policy

```go title="urls.go"
hub := channels.NewHub()
events := channels.SSE(channels.SSEOptions{
    Hub:       hub,
    Room:      func(r *web.Request) string { return r.URL.Query().Get("room") },
    KeepAlive: 15 * time.Second,
})
socket := channels.WebSocket(channels.WebSocketOptions{
    Hub:            hub,
    Room:           func(r *web.Request) string { return r.URL.Query().Get("room") },
    AllowedOrigins: []string{"https://app.example.com"},
})

root := foundry.Patterns(
    foundry.Path("events/", auth.LoginRequired(events), "events"),
    foundry.Path("ws/", auth.LoginRequired(socket), "ws"),
)
```

### Security

- **WebSocket Origin checks:** a browser handshake with an `Origin` header is rejected unless it matches the request host. Use `WebSocketOptions.AllowedOrigins` for explicit trusted origins or `WebSocketOptions.CheckOrigin` for a custom policy. Requests without `Origin` (non-browser clients) are allowed by default. `UpgradeWithOptions` configures the policy for low-level calls; `Upgrade` enforces the same-origin default.
- **SSE line safety:** `SSE` normalizes CR/CRLF in payloads to `data:` lines and strips line breaks from event names so stored data cannot inject forged SSE fields. Browsers identify SSE with `Accept: text/event-stream`, which lets session middleware stream instead of buffering.

### JavaScript client

```javascript title="static/js/realtime.js"
const source = new EventSource("/events/?room=chat");
source.addEventListener("task.created", (event) => {
  console.log("new task:", JSON.parse(event.data));
});

const socket = new WebSocket("wss://app.example.com/ws/?room=chat");
socket.addEventListener("open", () => {
  socket.send(JSON.stringify({ event: "task.created", data: { id: 8 } }));
});
```

!!! warning "Authentication and rooms"
    `auth.LoginRequired` protects the HTTP handshake; to isolate rooms per user, check the user in `Room` or wrap the handler with permission middleware (for example `auth.PermissionRequired`). The room name alone is not an authorization boundary.
