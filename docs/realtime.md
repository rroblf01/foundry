# Realtime guide

Foundry's `channels` package provides in-process pub/sub rooms, Server-Sent
Events and a dependency-free RFC 6455 WebSocket server.

## 1. Hub and rooms

```go
hub := channels.NewHub()
defer hub.Close()

subscription := hub.Subscribe("project:42", 32)
defer subscription.Close()

hub.Publish("project:42", "task.updated", []byte(`{"id":7}`))
hub.PublishJSON("project:42", "task.created", map[string]any{"id": 8})

for message := range subscription.Messages() {
    log.Printf("%s: %s", message.Event, message.Data)
}
```

Messages are copied on publish. Slow subscribers drop messages once their
buffer is full instead of blocking publishers. `RoomCount` reports subscribers
and `Close` terminates every subscription.

## 2. Server-Sent Events

```go
handler := channels.SSE(channels.SSEOptions{
    Hub: hub,
    Room: func(r *web.Request) string { return "project:" + r.Param("id") },
    KeepAlive: 15 * time.Second,
    Retry: 3 * time.Second,
})
root.Handle("/projects/<int:id>/events/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
    handler(w, &web.Request{Request: r, Params: map[string]string{"id": "42"}})
}))
```

The handler sets `text/event-stream`, disables proxy buffering, sends
keep-alive comments, writes `event:`/`data:` frames and stops when the request
context is cancelled. The room defaults to the request path when `Room` is nil.

## 3. WebSocket

```go
handler := channels.WebSocket(channels.WebSocketOptions{
    Hub:  hub,
    Room: func(r *web.Request) string { return "project:" + r.Param("id") },
})
```

The client connects with a standard WebSocket upgrade. Text messages are JSON
envelopes:

```json
{"event":"task.created","data":{"id":8}}
```

The server publishes the envelope to the room and broadcasts published room
messages back to every connected client. Control frames (ping/pong/close) are
handled, fragmented messages are reassembled, and messages are capped at 1 MiB.

For custom protocols use `channels.Upgrade`, `Conn.ReadMessage`,
`Conn.WriteMessage`, `Conn.WriteJSON` and `Conn.Close`.

## 4. Security

- **Authentication and authorization:** wrap SSE and WebSocket handlers with
  `auth.LoginRequired`, `auth.PermissionRequired` or a custom middleware. The
  `Room` callback receives the request, so enforce tenant/room ownership there;
  the room name alone is not an authorization boundary.
- **WebSocket Origin checks:** browser WebSocket handshakes with an `Origin`
  header are rejected unless the origin matches the request host. Use
  `WebSocketOptions.AllowedOrigins` for explicit trusted origins or
  `WebSocketOptions.CheckOrigin` for custom policy. Requests without an
  `Origin` header (non-browser clients) are allowed by default. Low-level
  callers can use `UpgradeWithOptions`; plain `Upgrade` enforces the same-origin
  default.
- **SSE line safety:** `SSE` normalizes CR/CRLF in payloads to `data:` lines
  and strips line breaks from event names so stored data cannot inject forged
  SSE fields. Browsers identify an SSE request with `Accept:
  text/event-stream`, which also lets session middleware stream rather than
  buffer the response.

## 5. Scaling across instances

A `Hub` is local by default, but it can be connected to a `channels.Broker`:

```go
pool, _ := postgres.OpenDSN(ctx, dsn)
broker := channels.NewPostgresBroker(pool) // LISTEN/NOTIFY (8 KB payload cap)

// Or Redis Pub/Sub with a pooled client:
// redisClient, _ := redis.NewClient(redis.Options{Addr: "127.0.0.1:6379"})
// broker := channels.NewRedisBroker(redisClient)

hub := channels.NewHub()
cancel, err := hub.Connect(ctx, broker, "myapp")
if err != nil { log.Fatal(err) }
defer cancel()
```

Local subscribers still receive messages immediately. `Hub.PublishContext`
forwards an envelope to the broker and returns transport errors; `Publish`
keeps its fire-and-forget signature. Remote messages are delivered to local
subscribers and self-echoes are ignored using a per-hub origin id. Connect
several application instances to the same broker topic to share rooms.

`PostgresBroker` encodes payloads as base64 inside PostgreSQL notifications,
so a single message is limited to roughly 5.9 KiB of raw data (the PostgreSQL
`NOTIFY` payload limit is 8000 bytes). `channels.NewRedisBroker(client)` uses
Redis Pub/Sub for larger payloads and decouples realtime fan-out from the
database; Pub/Sub is fire-and-forget, so use a durable transport when delivery
must survive subscriber disconnects. Any custom broker can implement the small
`Publish(ctx, topic, payload)` / `Subscribe(ctx, topic, handler)` pair. Broker
transport errors are isolated from local delivery, so a broker outage degrades
to per-instance rooms.
