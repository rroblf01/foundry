---
description: Practical Foundry recipes: multi-tenant SaaS, JWT API, custom admin, jobs, realtime, uploads, health and Swagger UI.
---

# Practical recipes

Complete, ready-to-adapt examples. Each recipe lists the files you touch and links to the detailed guide.

## 1. Multi-tenant SaaS

**Files:** `settings.go`, `blog/tenant.go`, `blog/views.go`, `blog/admin.go`.

```go title="settings.go"
Middleware: []foundry.Middleware{
    middleware.Security{},
    middleware.Session{Manager: sessionManager},
    middleware.CSRF{},
    middleware.Messages{},
    middleware.Authentication{},
    tenancy.Middleware(tenancy.MiddlewareOptions{
        Resolver: tenancy.HeaderResolver("X-Tenant", lookupTenant),
        Required: true,
    }),
},
```

```go title="blog/views.go"
func ListProjects(w http.ResponseWriter, r *web.Request) {
    qs := tenancy.Scope(r.Context(), foundry.Objects[Project](), "TenantID")
    projects, err := qs.OrderBy("Name").All(r.Context())
    if err != nil {
        web.ServerError(w, r, err)
        return
    }
    views.Render(w, r, "projects/list.html", foundry.D{"projects": projects})
}
```

```go title="blog/admin.go"
func init() {
    if err := admin.RegisterWith[Project](admin.DefaultSite, admin.Options{
        ListDisplay:  []string{"Name", "TenantID", "Active"},
        SearchFields: []string{"Name"},
    }, admin.TypedHooks[Project]{
        GetQueryset: func(ctx context.Context, qs *orm.QuerySet[Project]) *orm.QuerySet[Project] {
            return tenancy.Scope(ctx, qs, "TenantID")
        },
    }); err != nil {
        log.Fatal(err)
    }
}
```

Add tests that try to read and modify another tenant's data; they must fail with 403/404. For strong isolation, use PostgreSQL RLS.

## 2. JSON API with JWT and Swagger UI

**Files:** `blog/api.go`, `urls.go`, `settings.go`.

```go title="blog/api.go"
func API() *api.Router {
    serializer, err := api.NewSerializer[Post]()
    if err != nil { panic(err) }
    jwtAuth := &api.JWTAuth{
        Secret: []byte(os.Getenv("JWT_SECRET")),
        Issuer: "my-app",
        TTL:    24 * time.Hour,
    }
    router := api.NewRouter("api")
    if err := router.Register("posts", &api.ViewSet[Post]{
        Serializer:     serializer,
        Queryset:       func(*web.Request) *orm.QuerySet[Post] { return orm.Objects[Post]() },
        Authenticator:  jwtAuth,
        Permission:     func(_ *web.Request, p *api.Principal) bool { return p != nil && p.Subject != "" },
        SearchFields:   []string{"Title", "Body"},
        OrderingFields: []string{"Title", "Created"},
        FilterFields:   []string{"Published"},
    }); err != nil { panic(err) }
    return router
}
```

```go title="urls.go"
apiRouter := blog.API()
openAPI := api.OpenAPIOptions{Title: "Blog API", Version: "1.0.0"}
root := foundry.Patterns(
    foundry.Path("openapi.json", apiRouter.OpenAPIHandler(openAPI)),
    foundry.Path("docs/", apiRouter.SwaggerUIHandler(api.SwaggerUIOptions{
        Enabled: os.Getenv("API_DOCS") == "true",
        SpecURL: "/openapi.json",
    })),
    foundry.Include("", apiRouter.URLs()),
)
```

Test with `curl -H "Authorization: Bearer $TOKEN" http://127.0.0.1:8000/api/posts/`. The Swagger UI is at `/docs/` only when `API_DOCS=true`; otherwise it returns 404.

## 3. Form with upload and CSRF

**Files:** `blog/forms.go`, `blog/views.go`, `blog/templates/blog/upload.html`.

```go title="blog/views.go"
func Upload(w http.ResponseWriter, r *web.Request) {
    form := forms.New(
        forms.Char("Title", forms.Required()),
        forms.File("Attachment", forms.Required()),
    )
    if r.Method == http.MethodPost {
        if err := form.BindRequest(r.Request); err != nil {
            web.BadRequest(w, r, "Could not read the form")
            return
        }
        if form.IsValid() {
            // form.CleanedData()["Attachment"].(*files.UploadedFile)
            views.Redirect(w, r, "/documents/", false)
            return
        }
    }
    views.Render(w, r, "blog/upload.html", foundry.D{"form": form})
}
```

```html title="blog/templates/blog/upload.html"
<form method="post" enctype="multipart/form-data">
  {% csrf_token %}
  {{ form.AsDiv|safe }}
  <button type="submit">Upload</button>
</form>
```

The CSRF token is also validated on multipart requests; for very large files use `BindStreamingRequest` and `defer form.Close()`.

## 4. Background jobs

**Files:** `main.go`, `jobs.go`, `settings.go`.

```go title="main.go"
ctx := context.Background()
connection, err := orm.Connection(ctx, "default")
if err != nil { log.Fatal(err) }
queue := jobs.NewQueue(connection)
if err := queue.Install(ctx); err != nil { log.Fatal(err) }

worker := jobs.NewWorker(queue, map[string]jobs.Handler{
    "send-email": func(ctx context.Context, payload []byte) error {
        return sendEmail(ctx, payload)
    },
})
go func() {
    if err := worker.Run(ctx); err != nil && ctx.Err() == nil {
        log.Println(err)
    }
}()

scheduler := &jobs.Scheduler{Queue: queue, PollInterval: time.Minute}
go func() {
    for {
        if _, err := scheduler.RunOnce(ctx); err != nil {
            log.Println(err)
        }
        select {
        case <-ctx.Done():
            return
        case <-time.After(time.Minute):
        }
    }
}()
```

Register tasks with `queue.AddSchedule(ctx, "digest", 24*time.Hour, nil, time.Now())` and enqueue jobs with `queue.Enqueue(ctx, "send-email", payload, jobs.MaxAttempts(5))`, where `payload` is `[]byte`. The worker retries with exponential backoff (configurable through `Worker.Backoff`) up to `MaxAttempts`.

## 5. Realtime with SSE and WebSocket

**Files:** `realtime.go`, `urls.go`, `templates/chat.html`.

```go title="urls.go"
hub := channels.NewHub()
root := foundry.Patterns(
    foundry.Path("events/", auth.LoginRequired(channels.SSE(channels.SSEOptions{
        Hub: hub, Room: func(r *web.Request) string { return "room:" + r.URL.Query().Get("room") },
    }))),
    foundry.Path("ws/", auth.LoginRequired(channels.WebSocket(channels.WebSocketOptions{
        Hub: hub, Room: func(r *web.Request) string { return "room:" + r.URL.Query().Get("room") },
    }))),
)
```

The browser must use the same origin for WebSocket; if you need another domain, configure `AllowedOrigins`/`CheckOrigin`. Publish with `hub.PublishJSON("room:chat", "message", map[string]any{"text": "hello"})`.

## 6. Health, metrics and traces

**Files:** `urls.go`, `main.go`, `settings.go`.

```go title="urls.go"
exporter := observability.NewExporter()
exporter.ServiceName = "myapp"
registry := middleware.NewMetricsRegistry()

root := foundry.Patterns(
    foundry.Path("healthz", web.Adapt(foundry.LivenessHandler())),
    foundry.Path("readyz", web.Adapt(foundry.ReadinessHandler(map[string]func(context.Context) error{
        "database": func(ctx context.Context) error {
            conn, err := orm.Connection(ctx, "default")
            if err != nil { return err }
            return conn.Ping(ctx)
        },
    }))),
    foundry.Path("metrics", web.Adapt(registry.Handler())),
)

var handler http.Handler = root
handler = middleware.RequestID{}.Process(handler)
handler = middleware.AccessLog{Logger: slog.Default()}.Process(handler)
handler = exporter.Tracing().Process(handler)
handler = exporter.Metrics().Process(handler)
handler = middleware.Metrics{Observe: registry.Observe}.Process(handler)
handler = middleware.Recoverer{}.Process(handler)
```

Schedule `exporter.Flush(ctx)` every 10 seconds in a goroutine and point readiness to `/readyz` in Kubernetes.

## 7. Custom admin panel

**Files:** `blog/admin.go`, `blog/admin_site.go`, `urls.go`.

```go title="blog/admin.go"
func init() {
    _ = admin.Register[Post](admin.Options{
        VerboseName:  "Posts",
        ListDisplay:  []string{"Title", "Slug", "Published", "Created"},
        ListFilter:   []string{"Published", "Created"},
        SearchFields: []string{"Title", "Body", "^Slug"},
        Ordering:     []string{"-Created"},
        Fieldsets: []admin.Fieldset{
            {Name: "Content", Classes: "wide", Fields: []admin.Field{{Name: "Title"}, {Name: "Slug"}, {Name: "Body"}}},
            {Name: "Publication", Classes: "tab", Fields: []admin.Field{{Name: "Published"}}},
            {Name: "Audit", Classes: "tab", Fields: []admin.Field{{Name: "Created"}}},
        },
        Actions: []admin.Action{{
            Name: "publish", Label: "Publish selected",
            Run: func(ctx context.Context, ids []int64) error {
                _, err := foundry.Objects[Post]().Filter("ID__in", ids).Update(ctx, "Published", true)
                return err
            },
        }},
    })
}
```

## 8. Living documentation

The documentation for this site is one more recipe: `docs/` in Markdown, `mkdocs.en.yml` with search and `site/en/` generated by `mkdocs build --strict`. See [Edit documentation](contribuir.md) for the paths and the workflow with `.venv-docs`.

## 9. Multi-instance scaling and performance

**Files:** `main.go`, `settings.go`, `urls.go`.

```go title="main.go"
ctx := context.Background()
redisClient, _ := redis.NewClient(redis.Options{Addr: "127.0.0.1:6379"})
redisCache := cache.NewRedisCache("127.0.0.1:6379")

// Shared realtime rooms, presence and SSE replay
hub := channels.NewHub()
hub.SetReplayBuffer(channels.NewReplayBuffer(256))
detach, _ := hub.Connect(ctx, channels.NewRedisBroker(redisClient), "myapp")
defer detach()
presence := channels.NewRedisPresence(redisClient)
_ = presence // pass it to handlers that manage peers

// L1/L2 cache with cross-instance invalidation
tiered := cache.NewTieredCache(cache.NewLocMemCache("app"), redisCache)
tiered.InvalidationClient = redisClient
stopInvalidation, _ := tiered.SubscribeInvalidation(ctx)
defer stopInvalidation()

// Periodic task active on a single replica
singleton := &jobs.Singleton{Name: "daily-digest", Store: jobs.NewRedisLeaseStore(redisClient)}
_, _ = singleton.Run(ctx, func(ctx context.Context, lease jobs.Lease) error {
    return sendDailyDigest(ctx)
})
```

- `channels.NewRedisBroker`/`Hub.Connect` share rooms across nodes; add `channels.Presence` (`NewRedisPresence`/`NewPostgresPresence`) for peers and `channels.NewReplayBuffer` to resume SSE. See [Realtime and plugins](guias/tiempo-real.md).
- `cache.NewTieredCache` combines an L1 `LocMemCache` (set `MaxBytes`) with L2 Redis; `SubscribeInvalidation` propagates deletes over Pub/Sub. `{% cache %}` template fragments use `Engine.FragmentCache` and `Engine.InvalidateFragmentTag`; see [Templates, views and static files](guias/plantillas-vistas.md).
- `jobs.Singleton` with `jobs.NewRedisLeaseStore` or `jobs.NewDBLeaseStore` keeps a single worker active and exposes `FencingToken`/context cancellation; see [Application services](guias/servicios.md).
- Graceful shutdown: `foundry.NewDrain` + `foundry.ReadinessHandlerWithDrain` (503 while draining); pass `Drain` in `ProductionOptions` and select on `web.DrainDone(ctx)` in streams. See [Deployment and observability](guias/despliegue.md).
- Query diagnostics: `orm.SetQueryObserver`/`foundry.SetQueryObserver` for `QueryEvent`, and `middleware.SlowQuery` for slow queries, N+1 and optional `Explain`. Use `QuerySet.PageByCursor` for deep keyset pagination and `orm.NewLoader[T]` per request for identity mapping and batching; see [Models and ORM](guias/modelos-orm.md).

For a complete topology and checklist, see [Scaling an application with Foundry](improvements/cluster-scaling.md).
