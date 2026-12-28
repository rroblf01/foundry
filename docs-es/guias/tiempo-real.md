---
description: Publica eventos con un hub de salas, sirve Server-Sent Events, monta WebSockets RFC 6455 y amplía Foundry con plugins.
---

# Tiempo real y plugins

> Publica eventos con un hub de salas, sirve Server-Sent Events, monta WebSockets RFC 6455 y amplía Foundry con plugins.

!!! abstract "Archivos que vas a crear o modificar"
    - `realtime.go` — crea el `channels.Hub` y los handlers SSE/WebSocket.
    - `urls.go` — monta `/eventos/` y `/ws/` protegidos con `auth.LoginRequired`.
    - `settings.go` — middleware, sesiones y estáticos.
    - `templates/` — página con `EventSource` o `new WebSocket(...)` si sirves el cliente.

## 1. Hub de salas

```go
hub := channels.NewHub()
defer hub.Close()

sub := hub.Subscribe("proyecto:42", 32)
defer sub.Close()

hub.Publish("proyecto:42", "tarea.actualizada", []byte(`{"id":7}`))
hub.PublishJSON("proyecto:42", "tarea.creada", map[string]any{"id": 8})

for msg := range sub.Messages() {
    log.Printf("%s: %s", msg.Event, msg.Data)
}
```

Los mensajes se copian al publicar y los suscriptores lentos descartan mensajes cuando su buffer está lleno, de modo que un cliente lento no bloquea la aplicación. `RoomCount` consulta suscriptores y `Close` cierra todas las suscripciones.

## 2. Server-Sent Events

```go
handler := channels.SSE(channels.SSEOptions{
    Hub:       hub,
    Room:      func(r *web.Request) string { return "proyecto:" + r.Param("id") },
    KeepAlive: 15 * time.Second,
    Retry:     3 * time.Second,
})
root := foundry.Patterns(foundry.Path("proyectos/<int:id>/eventos/", handler))
```

El handler envía `Content-Type: text/event-stream`, desactiva el buffering de proxies, manda comentarios keep-alive y frames `event:`/`data:`, y termina al cancelarse el contexto de la petición. En nginx no hagas buffering en estas rutas.

## 3. WebSocket

```go
wsHandler := channels.WebSocket(channels.WebSocketOptions{
    Hub:  hub,
    Room: func(r *web.Request) string { return "proyecto:" + r.Param("id") },
})
root := foundry.Patterns(foundry.Path("ws/proyectos/<int:id>/", wsHandler))
```

El cliente envía mensajes de texto con el sobre JSON:

```json
{"event":"tarea.creada","data":{"id":8}}
```

El servidor publica el sobre en la sala y difunde a todos los clientes conectados los mensajes publicados en esa sala. Se gestionan ping/pong/close, mensajes fragmentados y un límite de 1 MiB. Para protocolos propios usa directamente `channels.Upgrade`, `Conn.ReadMessage`, `Conn.WriteMessage`, `Conn.WriteJSON` y `Conn.Close`.

## 3.1 Presencia, reanudación SSE y drenado

`channels.Presence` mantiene miembros de sala con TTL/heartbeat (`InMemoryPresence`, `RedisPresence` y `NewPostgresPresence`). `Join`/`Leave`/`Members`/`Count`/`CountPrefix` sirven para WebRTC o contadores globales; los clientes caídos expiran solos. Para mensajes dirigidos a un peer usa `channels.MemberRoom(id)` y `hub.PublishMember(id, evento, payload)`.

`channels.NewReplayBuffer(size)` activa IDs monotónicos y reanudación SSE con `Last-Event-ID`: `hub.SetReplayBuffer(buffer)` y pasa `Replay: buffer` en `SSEOptions`. La memoria está acotada por el número de eventos por sala.

Para apagado ordenado crea `drain := foundry.NewDrain()`, monta `foundry.ReadinessHandlerWithDrain(checks, drain)` y pasa `Drain` en `ProductionOptions`. Durante el drenado readiness responde 503, los streams SSE/WebSocket salen al cerrarse el canal (`web.DrainDone(r.Context())`) y las peticiones en curso terminan antes de `ShutdownTimeout`. `drain.OnStart` permite cerrar salas o recursos propios.

## 4. Escalado y plugins

```go
// Múltiples instancias: conecta un broker externo al hub local.
go func() {
    for msg := range brokerMessages {
        hub.Publish(msg.Room, msg.Event, msg.Data)
    }
}()

// Plugin con ciclo de vida, hooks, middleware y rutas.
type AuditoriaPlugin struct{ plugins.Base }

func (AuditoriaPlugin) Name() string { return "auditoria" }
func (AuditoriaPlugin) Init(ctx *plugins.Context) error {
    ctx.Registry.AddMiddleware(miMiddleware)
    ctx.Registry.AddRoutes(foundry.Path("auditoria/", vistaAuditoria))
    ctx.Registry.AddHook("after-save", func(ctx context.Context, payload any) error {
        return nil
    })
    return nil
}

registry := plugins.NewRegistry()
_ = registry.Register(AuditoriaPlugin{})
_ = registry.Load(ctx, map[string]map[string]any{"auditoria": {}})
_ = registry.Start(ctx)
defer registry.Stop(ctx)
```

El hub es por proceso; para varios nodos usa `channels.NewRedisBroker(client)` o `channels.NewPostgresBroker(pool)` (u otro broker) y conéctalo con `Hub.Connect`. Redis Pub/Sub no limita a 8 KB; es fire-and-forget, así que para entrega duradera necesitas otro transporte. `plugins` ofrece registro con orden de inicialización, hooks, middleware y rutas de extensión.

## 5. Más ejemplos: protección y cliente JavaScript

### Rutas protegidas y política de `Origin`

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
    foundry.Path("eventos/", auth.LoginRequired(events), "events"),
    foundry.Path("ws/", auth.LoginRequired(socket), "ws"),
)
```

### Cliente JavaScript

```javascript title="static/js/realtime.js"
const source = new EventSource("/eventos/?room=chat");
source.addEventListener("tarea.creada", (event) => {
  console.log("nueva tarea:", JSON.parse(event.data));
});

const socket = new WebSocket("wss://app.example.com/ws/?room=chat");
socket.addEventListener("open", () => {
  socket.send(JSON.stringify({ event: "tarea.creada", data: { id: 8 } }));
});
```

!!! warning "Autenticación y salas"
    `auth.LoginRequired` protege el handshake HTTP; para aislar salas por usuario, comprueba el usuario en `Room` o envuelve el handler con un middleware de permisos. El handshake WebSocket de navegador exige mismo origen por defecto (`AllowedOrigins`/`CheckOrigin` para excepciones).

