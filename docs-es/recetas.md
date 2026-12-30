---
description: Recetas prácticas de Foundry: SaaS multi-tenant, API con JWT, admin personalizado, jobs, tiempo real, subidas, salud y Swagger UI.
---

# Recetas prácticas

Ejemplos completos y listos para adaptar. Cada receta indica los archivos que se tocan y enlaza con la guía detallada.

## 1. SaaS multi-tenant

**Archivos:** `settings.go`, `blog/tenant.go`, `blog/views.go`, `blog/admin.go`.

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
func ListaProyectos(w http.ResponseWriter, r *web.Request) {
    qs := tenancy.Scope(r.Context(), foundry.Objects[Proyecto](), "TenantID")
    proyectos, err := qs.OrderBy("Nombre").All(r.Context())
    if err != nil {
        web.ServerError(w, r, err)
        return
    }
    views.Render(w, r, "proyectos/lista.html", foundry.D{"proyectos": proyectos})
}
```

```go title="blog/admin.go"
func init() {
    if err := admin.RegisterWith[Proyecto](admin.DefaultSite, admin.Options{
        ListDisplay:  []string{"Nombre", "TenantID", "Activo"},
        SearchFields: []string{"Nombre"},
    }, admin.TypedHooks[Proyecto]{
        GetQueryset: func(ctx context.Context, qs *orm.QuerySet[Proyecto]) *orm.QuerySet[Proyecto] {
            return tenancy.Scope(ctx, qs, "TenantID")
        },
    }); err != nil {
        log.Fatal(err)
    }
}
```

Añade tests que intenten leer y modificar datos de otro tenant; deben fallar con 403/404. Para aislamiento fuerte usa PostgreSQL RLS.

## 2. API JSON con JWT y Swagger UI

**Archivos:** `blog/api.go`, `urls.go`, `settings.go`.

```go title="blog/api.go"
func API() *api.Router {
    serializer, err := api.NewSerializer[Post]()
    if err != nil { panic(err) }
    jwtAuth := &api.JWTAuth{
        Secret: []byte(os.Getenv("JWT_SECRET")),
        Issuer: "mi-app",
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

Prueba con `curl -H "Authorization: Bearer $TOKEN" http://127.0.0.1:8000/api/posts/`. La UI de Swagger está en `/docs/` solo si `API_DOCS=true`; en caso contrario devuelve 404.

## 3. Formulario con subida y CSRF

**Archivos:** `blog/forms.go`, `blog/views.go`, `blog/templates/blog/subir.html`.

```go title="blog/views.go"
func Subir(w http.ResponseWriter, r *web.Request) {
    form := forms.New(
        forms.Char("Titulo", forms.Required()),
        forms.File("Adjunto", forms.Required()),
    )
    if r.Method == http.MethodPost {
        if err := form.BindRequest(r.Request); err != nil {
            web.BadRequest(w, r, "No se pudo leer el formulario")
            return
        }
        if form.IsValid() {
            // form.CleanedData()["Adjunto"].(*files.UploadedFile)
            views.Redirect(w, r, "/documentos/", false)
            return
        }
    }
    views.Render(w, r, "blog/subir.html", foundry.D{"form": form})
}
```

```html title="blog/templates/blog/subir.html"
<form method="post" enctype="multipart/form-data">
  {% csrf_token %}
  {{ form.AsDiv|safe }}
  <button type="submit">Subir</button>
</form>
```

El token CSRF se valida también en multipart; para archivos muy grandes usa `BindStreamingRequest` y `defer form.Close()`.

### Más campos y formularios en plantillas

Hay campos `URL`, `Slug`, `UUID`, `Decimal`, `JSON`, `MultipleChoiceField` y
`Hidden`; los widgets `RadioSelect()`, `CheckboxSelectMultiple()`, `Textarea()`,
`HiddenInput()` y `PasswordInput()`; y el paquete `validators` con los
validadores de Django. Un `Clean` puede devolver `*errs.ValidationError` para
asignar mensajes a campos. En plantillas no hace falta `|safe`: `{{ form }}`,
`{{ form.as_p }}`, `{% for field in form %}{{ field.label_tag }}{{ field }}{% endfor %}`
y `{{ form.email }}`.

## 4. Trabajos en segundo plano

**Archivos:** `main.go`, `jobs.go`, `settings.go`.

```go title="main.go"
ctx := context.Background()
connection, err := orm.Connection(ctx, "default")
if err != nil { log.Fatal(err) }
queue := jobs.NewQueue(connection)
if err := queue.Install(ctx); err != nil { log.Fatal(err) }

worker := jobs.NewWorker(queue, map[string]jobs.Handler{
    "enviar-correo": func(ctx context.Context, payload []byte) error {
        return enviarCorreo(ctx, payload)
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

Registra tareas con `queue.AddSchedule(ctx, "digest", 24*time.Hour, nil, time.Now())` y encola trabajos con `queue.Enqueue(ctx, "enviar-correo", payload, jobs.MaxAttempts(5))`, donde `payload` es `[]byte`. El trabajador reintenta con backoff exponencial (configurable con `Worker.Backoff`) hasta `MaxAttempts`.

## 5. Tiempo real con SSE y WebSocket

**Archivos:** `realtime.go`, `urls.go`, `templates/chat.html`.

```go title="urls.go"
hub := channels.NewHub()
root := foundry.Patterns(
    foundry.Path("eventos/", auth.LoginRequired(channels.SSE(channels.SSEOptions{
        Hub: hub, Room: func(r *web.Request) string { return "sala:" + r.URL.Query().Get("room") },
    }))),
    foundry.Path("ws/", auth.LoginRequired(channels.WebSocket(channels.WebSocketOptions{
        Hub: hub, Room: func(r *web.Request) string { return "sala:" + r.URL.Query().Get("room") },
    }))),
)
```

El navegador debe usar el mismo origen para WebSocket; si necesitas otro dominio, configura `AllowedOrigins`/`CheckOrigin`. Publica con `hub.PublishJSON("sala:chat", "mensaje", map[string]any{"texto": "hola"})`.

## 6. Salud, métricas y trazas

**Archivos:** `urls.go`, `main.go`, `settings.go`.

```go title="urls.go"
exporter := observability.NewExporter()
exporter.ServiceName = "miapp"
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

Programa `exporter.Flush(ctx)` cada 10 segundos en una goroutine y apunta readiness a `/readyz` en Kubernetes.

## 7. Panel de administración a medida

**Archivos:** `blog/admin.go`, `blog/admin_site.go`, `urls.go`.

```go title="blog/admin.go"
func init() {
    _ = admin.Register[Post](admin.Options{
        VerboseName:  "Publicaciones",
        ListDisplay:  []string{"Title", "Slug", "Published", "Created"},
        ListFilter:   []string{"Published", "Created"},
        SearchFields: []string{"Title", "Body", "^Slug"},
        Ordering:     []string{"-Created"},
        Fieldsets: []admin.Fieldset{
            {Name: "Contenido", Classes: "wide", Fields: []admin.Field{{Name: "Title"}, {Name: "Slug"}, {Name: "Body"}}},
            {Name: "Publicación", Classes: "tab", Fields: []admin.Field{{Name: "Published"}}},
            {Name: "Auditoría", Classes: "tab", Fields: []admin.Field{{Name: "Created"}}},
        },
        Actions: []admin.Action{{
            Name: "publicar", Label: "Publicar seleccionados",
            Run: func(ctx context.Context, ids []int64) error {
                _, err := foundry.Objects[Post]().Filter("ID__in", ids).Update(ctx, "Published", true)
                return err
            },
        }},
    })
}
```

## 8. Documentación viva

La documentación de este sitio es una receta más: `docs-es/` en Markdown, `mkdocs.yml` con búsqueda y `site/` generado por `mkdocs build --strict`. Consulta [Editar la documentación](contribuir.md) para las rutas y el flujo con `.venv-docs`.

## 9. Escalado multi-instancia y rendimiento

**Archivos:** `main.go`, `settings.go`, `urls.go`.

```go title="main.go"
ctx := context.Background()
redisClient, _ := redis.NewClient(redis.Options{Addr: "127.0.0.1:6379"})
redisCache := cache.NewRedisCache("127.0.0.1:6379")

// Salas compartidas en tiempo real, presencia y reanudación SSE
hub := channels.NewHub()
hub.SetReplayBuffer(channels.NewReplayBuffer(256))
detach, _ := hub.Connect(ctx, channels.NewRedisBroker(redisClient), "miapp")
defer detach()
presence := channels.NewRedisPresence(redisClient)
_ = presence // pásala a los handlers que gestionan peers

// Caché L1/L2 con invalidación entre instancias
tiered := cache.NewTieredCache(cache.NewLocMemCache("app"), redisCache)
tiered.InvalidationClient = redisClient
stopInvalidation, _ := tiered.SubscribeInvalidation(ctx)
defer stopInvalidation()

// Tarea periódica activa en una sola réplica
singleton := &jobs.Singleton{Name: "digest-diario", Store: jobs.NewRedisLeaseStore(redisClient)}
_, _ = singleton.Run(ctx, func(ctx context.Context, lease jobs.Lease) error {
    return sendDailyDigest(ctx)
})
```

- `channels.NewRedisBroker`/`Hub.Connect` reparten las salas entre nodos; añade `channels.Presence` (`NewRedisPresence`/`NewPostgresPresence`) para peers y `channels.NewReplayBuffer` para reanudar SSE. Ver [Tiempo real y plugins](guias/tiempo-real.md).
- `cache.NewTieredCache` combina una caché L1 `LocMemCache` (ajusta `MaxBytes`) con L2 Redis; `SubscribeInvalidation` propaga los borrados por Pub/Sub. Los fragmentos `{% cache %}` usan `Engine.FragmentCache` e `Engine.InvalidateFragmentTag`; ver [Plantillas, vistas y estáticos](guias/plantillas-vistas.md).
- `jobs.Singleton` con `jobs.NewRedisLeaseStore` o `jobs.NewDBLeaseStore` mantiene un solo worker activo y expone `FencingToken`/cancelación de contexto; ver [Servicios de aplicación](guias/servicios.md).
- Apagado ordenado: `foundry.NewDrain` + `foundry.ReadinessHandlerWithDrain` (503 durante el drenado); pasa `Drain` en `ProductionOptions` y observa `web.DrainDone(ctx)` en los streams. Ver [Despliegue y observabilidad](guias/despliegue.md).
- Diagnóstico de consultas: `orm.SetQueryObserver`/`foundry.SetQueryObserver` para `QueryEvent` y `middleware.SlowQuery` para consultas lentas, N+1 y `Explain` opcional. Usa `QuerySet.PageByCursor` para paginación keyset profunda y `orm.NewLoader[T]` por petición para identidad y lotes; ver [Modelos y ORM](guias/modelos-orm.md).

## Equivalencias habituales de Django

### Validación de formularios (`clean_<campo>` y `clean`)

```go
form.CleanField("title", func(value any) (any, error) {
    return strings.TrimSpace(value.(string)), nil
})
form.Clean(func(f *forms.Form) error {
    data := f.CleanedData()
    if data["password"] != data["confirm"] {
        return errors.New("Las contraseñas no coinciden.")
    }
    return nil
})
```

### `transaction.on_commit`

```go
orm.OnCommit(ctx, func() { enviarCorreo(usuario) })
```

Se ejecuta tras confirmar el bloque `Atomic` exterior y se descarta si se
deshace.

### Plantillas

Funcionan `{% load static %}`, filtros dentro de `{% if %}`,
`{% for x in lista reversed %}`, `dict.items`, `{% url "inicio" as enlace %}`,
`{{ page.has_next }}` y `{{ user }}` (con el middleware de autenticación).

### Decoradores de vistas

`web.RequireGET`, `web.RequirePOST`, `web.NeverCache`, `web.VaryOnCookie`,
`auth.LoginRequired`, `auth.UserPassesTest` y `auth.StaffMemberRequired`.

`CreateView`, `UpdateView` y `FormView` muestran como errores del formulario un
`*errs.ValidationError` devuelto al guardar. Para adjuntar archivos a un correo
usa `mensaje.Attach(nombre, tipo, datos)` o `mensaje.AttachFile(ruta)`.

Atajos: `web.FileResponse(w, r, nombre, contenido, adjunto)` sirve descargas con
soporte de rangos, `router.Redirect(w, r, "nombre", args...)` redirige por
nombre de ruta, `web.SetSignedCookie` / `r.SignedCookie(nombre, sal, maxAge)`
firman cookies y `views.GetListOr404` responde 404 si la lista está vacía.

### Aserciones de tests

```go
response.AssertContains(t, "Primer post")
response.AssertRedirects(t, "/posts/")
testcase.AssertNumQueries(t, ctx, 2, func(ctx context.Context) { /* consultas */ })

response.AssertTemplateUsed(t, "posts/list.html")
response.AssertInHTML(t, `<h1>Posts</h1>`)
response.AssertJSON(t, `{"count": 1}`)
testcase.AssertFormError(t, form, "title", "This field is required.")
testcase.OverrideSettings(t, func(s *conf.Settings) { s.Debug = true })
testcase.CaptureOnCommitCallbacks(t, ctx, true, func(ctx context.Context) { /* código con OnCommit */ })
```

### Relaciones, partes de fecha y subconsultas en filtros

```go
autores.Filter("posts__title__icontains", "go")   // relación inversa (related_name)
posts.Filter("created__year__gte", 2025)          // también __date__lt, __month__in...
posts.Filter("author__in", autores.Filter("active", true))
autores.Filter("pk__in", posts.ValuesQuery("Author"))
autores.FilterQ(orm.Exists(posts.Filter("Author", orm.OuterRef{Column: "id"})))
```

### Validar modelos

`orm.FullClean(ctx, &post)` equivale a `full_clean` (campos obligatorios,
`choices`, `max_length`, validadores y el método `Validate`). `Save` no lo llama.
`orm.Display(&post, "Status")` equivale a `get_status_display`.

### Plantillas como en Django

- `{% blocktranslate %}` (o `blocktrans`) admite `with`, `count` /
  `{% plural %}`, `trimmed` y `asvar`. Se traduce con `Engine.Translate` y
  `Engine.TranslatePlural`.
- Las fechas se muestran con el `DATETIME_FORMAT` del idioma; `date` y `time`
  aceptan nombres como `"SHORT_DATE_FORMAT"`.
- `slice` admite límites negativos, y existen `escapeseq`, `iriencode`,
  `random` y `unordered_list`.

### Correo a administradores, flush y caducidad de sesión

- `email.MailAdmins(ctx, asunto, texto)` y `email.MailManagers` usan
  `Settings.Admins`, `Managers`, `ServerEmail` y `EmailSubjectPrefix`.
- `go run . sendtestemail tu@ejemplo.com` (o `--admins`) prueba la
  configuración de correo; existe cuando el proyecto importa `email`.
- `go run . flush` borra todas las filas de los modelos instalados y conserva el
  esquema. Con `--no-input` no pide confirmación.
- `session.SetExpiry(d)` cambia la duración de la sesión; `0` la termina al
  cerrar el navegador y un valor negativo restaura la duración por defecto.

### Contexto de las vistas genéricas y mensajes

`ListView` y `DetailView` exponen `object_list`/`object` también con el nombre
del modelo (`post_list`, `post`) y admiten funciones que añaden contexto, como
`get_context_data`. Los mensajes solo se consumen cuando la plantilla lee
`messages`. `auth.LoginRedirectURL` y `auth.LogoutRedirectURL` equivalen a los
ajustes de Django, y el login renueva el token CSRF.

### Orden aleatorio, `reverse()` y `set()`

`OrderBy("?")` baraja las filas, `Reverse()` invierte el orden y
`post.Tags.Set(ctx, a, b)` sustituye una relación muchos a muchos, como `set()`.

`{% querystring page=2 %}`, `{% resetcycle %}` y `{% get_static_prefix %}`
funcionan como en Django.

### Anotaciones y prefetch personalizado

```go
rows, err := orm.Objects[Autor]().
	Alias("libros", orm.AggregateOf("libros", orm.CountAgg(""))).
	Filter("libros__gt", 1).
	OrderBy("-libros").
	Annotated(ctx) // []orm.Annotated[Autor]; rows[0].Int("libros")

autores, err := orm.Objects[Autor]().PrefetchWith(
	orm.Prefetch("libros", orm.Objects[Libro]().OrderBy("-año"), "Recientes")).All(ctx)
```

`Alias` debe ir antes del `Filter`, `Exclude` u `OrderBy` que lo use (las
expresiones `Q` no ven los alias). El campo de destino es un slice declarado con
`foundry:"-"`.

### Logs, errores del servidor y cookie de sesión

- Los errores del servidor (`ServerError`, panics) se registran con `slog`; con
  `web.OnServerError` se pueden observar. Si el proyecto importa `email`,
  `Debug` está desactivado y hay `Settings.Admins`, también se envían por correo.
- `LogLevel`, `LogFormat` (`text`/`json`) o `Logger` configuran el log.
- `SessionCookieName`, `SessionCookieAge`, `SessionCookieDomain`,
  `SessionCookiePath`, `SessionCookieSameSite`, `SessionExpireAtBrowserClose` y
  `SessionSaveEveryRequest` equivalen a los ajustes de Django.
