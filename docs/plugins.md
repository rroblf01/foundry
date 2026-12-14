# Plugin guide

The `plugins` package lets an application assemble extensions without editing
core packages.

## 1. Define a plugin

```go
type MetricsPlugin struct {
    plugins.Base
    endpoint string
}

func (p *MetricsPlugin) Name() string { return "metrics" }

func (p *MetricsPlugin) Init(ctx *plugins.Context) error {
    p.endpoint, _ = ctx.Config["endpoint"].(string)
    ctx.Registry.AddMiddleware(metricsMiddleware())
    ctx.Registry.AddRoutes(web.Path("metrics/", metricsHandler, "metrics"))
    ctx.Registry.AddHook("after-save", func(ctx context.Context, payload any) error {
        return recordSave(ctx, payload)
    })
    return nil
}
```

`plugins.Base` provides no-op `Start`/`Stop`; implement them for background
workers. `plugins.Func` adapts a function for small plugins.

## 2. Registry lifecycle

```go
registry := plugins.NewRegistry()
if err := registry.Register(&MetricsPlugin{}); err != nil {
    log.Fatal(err)
}
if err := registry.Load(ctx, map[string]map[string]any{
    "metrics": {"endpoint": "/metrics"},
}); err != nil {
    log.Fatal(err)
}
if err := registry.Start(ctx); err != nil {
    log.Fatal(err)
}
defer registry.Stop(ctx)

root := foundry.Patterns(registry.Patterns()...)
handler := registry.Wrap(root)
```

- Names are unique and non-empty; duplicate registration fails.
- `Load` calls `Init` in registration order and passes per-plugin config.
- `Start`/`Stop` run lifecycle plugins in forward/reverse order.
- `Patterns`, `Middleware` and `RunHook` return copies so plugins cannot mutate
  the registry while requests are running.
- Hook errors stop the chain; use separate hook names for independent work.
- `plugins.Default` and `plugins.Register` provide a process-wide registry for
  small applications.

## 3. Integration points

Plugins can contribute:

- route patterns (`AddRoutes`) mounted with `foundry.Patterns`;
- HTTP middleware (`AddMiddleware`) applied with `registry.Wrap` or
  `foundry` middleware;
- ordered event hooks (`AddHook`/`RunHook`);
- background services via `Start`/`Stop`;
- configuration through `Context.Config`.

Keep plugin initialisation deterministic and do not register the same plugin
twice. A plugin should own its storage and expose health/metrics hooks rather
than mutating global settings.
