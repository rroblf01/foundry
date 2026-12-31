---
description: Detailed guide to routes, Request, handlers, middleware, hooks, error handling, static files and generic views in Foundry.
---

# Web, routes, middleware and hooks

The `web` package is built on `net/http`, with no third-party router or dependencies. It handles routing, typed parameters, middleware, Django-style hooks, streaming, static files and error responses.

## Request lifecycle

```text
HTTP client
   │
   ▼
http.Server (serve / runserver)
   │
   ▼
limitRequestBody (serve, --max-body-bytes)
   │
   ▼
Middleware[0] → Middleware[1] → ... → Middleware[N]
   │      Security → Session → CSRF → Messages → Authentication
   ▼
http.ServeMux (/static/) → Router.ServeHTTP
   │
   ▼
Route matching + converters (<int:id>, <slug:x>, ...)
   │
   ▼
Hooks.View (when hooks are set) → Handler(w, *web.Request)
   │
   ▼
views.Render / JSON / redirect / streaming
   │
   ▼
Middleware in reverse order (save session, headers, logs)
   │
   ▼
HTTP response
```

## Routes and converters

```go title="blog/urls.go"
var URLs = foundry.Patterns(
    foundry.Path("", Index, "blog:index"),
    foundry.Path("<int:id>/", Detail, "blog:detail"),
    foundry.Path("<slug:slug>/", BySlug, "blog:slug"),
    foundry.Path("archivo/<path:ruta>/", Archive, "blog:archive"),
    foundry.Include("admin/", admin.URLs()),
)
```

| Converter | Pattern | Use |
| --- | --- | --- |
| `<str:name>` | `[^/]+` | Single path segment without slash. |
| `<int:id>` | `-?\d+` | Signed integer, validated before the handler. |
| `<slug:slug>` | `[-a-zA-Z0-9_]+` | URL slug. |
| `<uuid:id>` | lowercase/uppercase hex UUID | UUID identifiers. |
| `<path:rest>` | `.+` | Captures the rest including `/`. |

Named routes let you build URLs with `{% url "blog:detail" post.ID %}` in templates and `router.Reverse("blog:detail", post.ID)` in Go. A route without a name cannot be reversed by name.

```go title="blog/views.go"
func Detail(w http.ResponseWriter, r *web.Request) {
    id, err := r.ParamInt("id")
    if err != nil {
        web.BadRequest(w, r, "Invalid ID")
        return
    }
    post, err := foundry.Objects[Post]().Get(r.Context(), "ID", id)
    if err != nil {
        views.GetObjectOr404(w, r, err)
        return
    }
    views.Render(w, r, "blog/detail.html", foundry.D{"post": post})
}
```

A handler has the signature `func(http.ResponseWriter, *web.Request)`. `*web.Request` embeds `*http.Request` and adds `Params`, `Param(name)`, `ParamInt(name)` and `ParamIntDefault(name, fallback)`. To adapt a standard `http.Handler`, use `web.Adapt(handler)`; to chain middleware over an `http.Handler`, use `web.Chain(handler, m1, m2, ...)`.

## Middleware and hooks

In addition to security, session, CSRF, messages and authentication, `middleware.GZip` compresses eligible responses (negotiates `Content-Type` and minimum size, skips SSE/upgrades/precompressed/HEAD and preserves `Flush`/`Unwrap`), `middleware.Conditional` adds ETags and answers `304` on `If-None-Match`/`If-Modified-Since`, and `middleware.Common` applies 301 `APPEND_SLASH` redirects preserving the query string plus optional `PrependWWW`. The aliases `GZipMiddleware`, `ConditionalGetMiddleware` and `CommonMiddleware` are available.

A Foundry middleware implements `Process(next http.Handler) http.Handler`, or wraps a function with `foundry.MiddlewareFunc` / `web.Middleware`:

```go title="middleware/medir.go"
func Medir(next http.Handler) http.Handler {
    return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
        start := time.Now()
        next.ServeHTTP(w, r)
        log.Printf("%s %s %s", r.Method, r.URL.Path, time.Since(start))
    })
}
```

```go title="settings.go"
Middleware: []foundry.Middleware{
    middleware.Security{},
    middleware.Session{Manager: sessionManager},
    middleware.CSRF{},
    middleware.Messages{},
    middleware.Authentication{},
    middleware.GZip{},
    middleware.Conditional{},
    middleware.Common{},
    foundry.MiddlewareFunc(Medir),
},
```

For Django-style logic that needs to inspect or modify responses, use `web.Hooks`:

```go title="main.go"
hooks := web.Hooks{
    Request: func(r *http.Request) *web.HookResponse {
        if r.URL.Path == "/.env" {
            response := web.NewHookResponse()
            response.Status = http.StatusForbidden
            return response
        }
        return nil
    },
    Response: func(r *http.Request, response *web.HookResponse) {
        response.Header().Set("X-App", "myapp")
    },
    View: func(r *http.Request, info web.ViewInfo) *web.HookResponse {
        // Runs before the handler and knows the route and parameters.
        return nil
    },
    TemplateResponse: func(r *http.Request, resp *web.TemplateResponse) *web.TemplateResponse {
        resp.Context["site"] = "myapp"
        return resp
    },
}
handler := web.Chain(admin.URLs(), hooks.Process)
```

`Hooks` buffers the response; for SSE/WebSocket use `Streaming: true` so `Flusher`/`Hijacker` are preserved. `Response`, `Exception` and `View` can short-circuit, replace responses or capture panics.

## Errors, redirects and shortcuts

```go title="blog/views.go"
func CrearPost(w http.ResponseWriter, r *web.Request) {
    if r.Method != http.MethodPost {
        w.Header().Set("Allow", "POST")
        w.WriteHeader(http.StatusMethodNotAllowed)
        return
    }
    if err := r.ParseForm(); err != nil {
        web.BadRequest(w, r, "Unreadable form")
        return
    }
    // ... validate and save
    views.Redirect(w, r, "/blog/", false) // 302; true for 301
}
```

- `web.NotFound`, `web.BadRequest`, `web.PermissionDenied` and `web.ServerError` write consistent error pages. With `Debug=true`, panics show a stack trace; with `Debug=false` they never leak details.
- `views.Redirect` redirects with 302/301.
- `views.GetObjectOr404` turns `errs.ErrDoesNotExist` into 404 and any other error into 500.
- `views.JsonResponse` serializes JSON with the correct `Content-Type`.

## Generic views, pagination and streaming

```go title="blog/views.go"
var Lista = views.PaginatedListView("blog/lista.html",
    func(r *web.Request) *orm.QuerySet[Post] {
        return foundry.Objects[Post]().Filter("Published", true).OrderBy("-Created")
    }, 15)

var Crear = views.CreateView(views.CreateViewOptions[Post]{
    Template: "blog/form.html",
    Form:     func() (*forms.ModelForm[Post], error) { return forms.NewModelForm[Post]() },
    SuccessURL: func(r *web.Request, p *Post) string { return "/blog/" },
})

var VerPost = views.DateDetailView(views.DateDetailViewOptions[Post]{
    Template:    "blog/detalle.html",
    Queryset:    func(r *web.Request) *orm.QuerySet[Post] { return foundry.Objects[Post]() },
    DateField:   "Created",
    LookupField: "Slug",
})
```

For incremental responses or SSE use an `http.Flusher`/`ResponseController`; the `Session` middleware detects streaming requests from `Accept: text/event-stream`, `Upgrade` or `web.WithStreaming(ctx)` and avoids buffering the response. Generic view and template details are in the [templates and views guide](guias/plantillas-vistas.md).

## Static files

In development `runserver` serves each app's `static/` directory. In production, `serve` mounts `StaticRoot` at `StaticURL` when configured, and serving static files from a proxy/CDN is recommended.

```bash title="Terminal"
go run . collectstatic --clear
go run . serve --addr :8080 --static-max-age 24h
```

Use `{% static "css/app.css" %}` in templates and, for cache-busting, run `collectstatic --hashed` and load the manifest into `engine.StaticManifest`.

## Namespaces, keyword arguments and custom converters

```go
web.RegisterConverter("year", `(19|20)[0-9]{2}`)
router := web.Patterns(web.Include("blog/", blogURLs).Namespace("blog"))
router.Reverse("blog:post", web.Kwargs{"year": 2024, "pk": 7})
```

In templates: `{% url "blog:post" year=2024 pk=post.ID %}`.

`router.Resolve(path)` returns the matching route and its parameters, and a
handler reads the matched name from `request.URLName`.

## Regular expression routes, lazy reversing and CSRF exemptions

```go
var home = foundry.ReverseLazy("home") // resolved when used, so it can name later routes

var URLs = foundry.Patterns(
	foundry.Path("", index, "home"),
	foundry.RePath(`^archive/(?P<year>[0-9]{4})/$`, archive, "archive"), // Reverse("archive", 2024)
	foundry.Path("hooks/payments/", payments, "payments").CSRFExempt(),
)
```

A `RePath` without `$` matches a prefix. `CSRFExempt` works when the router is `Settings.RootHandler` (or was passed to `foundry.SetDefaultRouter`); otherwise the route stays protected. An exempt view must not rely on cookie authentication.

## Language prefixes

```go
foundry.Settings{LanguageCode: "en", Languages: []foundry.Language{{Code: "en", Name: "English"}, {Code: "es", Name: "Español"}}}

var URLs = foundry.Patterns(
	foundry.I18nPatterns(foundry.Path("about/", about, "about")), // /en/about/ and /es/about/
	foundry.Path("i18n/setlang/", foundry.SetLanguage, "set_language"),
)
```

The prefix activates the language and `{% url %}` keeps it. `/about/` redirects to the negotiated prefix; `.WithoutDefaultPrefix()` serves the default language unprefixed. In Go use `router.ReverseContext(r.Context(), "about")`. `Settings.Languages` also limits `i18n.LocaleMiddleware`; `i18n.Languages()` and `{% get_available_languages as languages %}` list it. `SetLanguage` takes a POST with `language` and `next` (include `{% csrf_token %}`).

## Message levels

`messages.Add` records messages from `info` up. Lower or raise it with `Settings.MessageLevel` or, for one request, `messages.SetLevel(r, messages.Debug)`.

## Media files, view headers and translated labels

```go
foundry.Settings{MediaRoot: "uploads", MediaURL: "/media/"} // where ModelForm stores files
```

With `Debug`, `runserver` serves those files; in production use your web server or object storage.

- `foundry.XFrameOptionsDeny`, `XFrameOptionsSameOrigin` and `XFrameOptionsExempt` override the security middleware for one view.
- `foundry.EnsureCSRFCookie` sends the CSRF cookie to pages whose JavaScript reads it.
- Form labels, help texts and static choices are translated with the form's context (`form.SetContext(r.Context())`); mark them with `i18n.Noop("...")` for `makemessages`.
- `form.Customize("Born", forms.SelectDateWidget())` applies options to a generated field.
