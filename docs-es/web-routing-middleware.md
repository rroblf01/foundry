---
description: Guía detallada de rutas, Request, handlers, middleware, hooks, manejo de errores, estáticos y vistas genéricas en Foundry.
---

# Web, rutas, middleware y hooks

El paquete `web` se construye sobre `net/http`, sin router de terceros ni dependencias. Gestiona el enrutado, los parámetros tipados, middleware, hooks de Django, streaming, archivos estáticos y respuestas de error.

## Ciclo de vida de una petición

```text
cliente HTTP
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
Route matching + convertidores (<int:id>, <slug:x>, ...)
   │
   ▼
Hooks.View (si hay hooks) → Handler(w, *web.Request)
   │
   ▼
views.Render / JSON / redirect / streaming
   │
   ▼
Middleware en orden inverso (guardar sesión, cabeceras, logs)
   │
   ▼
respuesta HTTP
```

## Rutas y convertidores

```go title="blog/urls.go"
var URLs = foundry.Patterns(
    foundry.Path("", Index, "blog:index"),
    foundry.Path("<int:id>/", Detail, "blog:detail"),
    foundry.Path("<slug:slug>/", BySlug, "blog:slug"),
    foundry.Path("archivo/<path:ruta>/", Archive, "blog:archive"),
    foundry.Include("admin/", admin.URLs()),
)
```

| Convertidor | Expresión | Uso |
| --- | --- | --- |
| `<str:name>` | `[^/]+` | Segmento sin barra. |
| `<int:id>` | `-?\d+` | Entero con signo, validado antes del handler. |
| `<slug:slug>` | `[-a-zA-Z0-9_]+` | Slug URL. |
| `<uuid:id>` | UUID hexadecimal | Identificadores UUID. |
| `<path:rest>` | `.+` | Captura el resto incluyendo `/`. |

Los nombres de ruta permiten construir URLs con `{% url "blog:detail" post.ID %}` en plantillas y con `router.Reverse("blog:detail", post.ID)` en Go. Una ruta sin nombre no puede resolverse al revés.

```go title="blog/views.go"
func Detail(w http.ResponseWriter, r *web.Request) {
    id, err := r.ParamInt("id")
    if err != nil {
        web.BadRequest(w, r, "ID inválido")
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

Un handler tiene la firma `func(http.ResponseWriter, *web.Request)`. `*web.Request` embebe `*http.Request` y añade `Params`, `Param(name)`, `ParamInt(name)`, `ParamIntDefault(name, fallback)`. Para adaptar un `http.Handler` estándar usa `web.Adapt(handler)`; para encadenar middleware sobre un `http.Handler` usa `web.Chain(handler, m1, m2, ...)`.

## Middleware y hooks

Además de seguridad, sesión, CSRF, mensajes y autenticación, `middleware.GZip` comprime respuestas elegibles (negocia `Content-Type` y tamaño mínimo, omite SSE/upgrades/precomprimidos/HEAD y conserva `Flush`/`Unwrap`), `middleware.Conditional` añade ETags y responde `304` ante `If-None-Match`/`If-Modified-Since`, y `middleware.Common` aplica redirecciones 301 `APPEND_SLASH` preservando la query y `PrependWWW` opcional. Los alias `GZipMiddleware`, `ConditionalGetMiddleware` y `CommonMiddleware` están disponibles.

Un middleware Foundry implementa `Process(next http.Handler) http.Handler`, o envuelve una función con `foundry.MiddlewareFunc` / `web.Middleware`:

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

Para lógica estilo Django que necesita inspeccionar o modificar respuestas, usa `web.Hooks`:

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
        response.Header().Set("X-App", "miapp")
    },
    View: func(r *http.Request, info web.ViewInfo) *web.HookResponse {
        // Se ejecuta antes del handler y conoce la ruta y parámetros.
        return nil
    },
    TemplateResponse: func(r *http.Request, resp *web.TemplateResponse) *web.TemplateResponse {
        resp.Context["site"] = "miapp"
        return resp
    },
}
handler := web.Chain(admin.URLs(), hooks.Process)
```

`Hooks` almacena la respuesta en búfer; para SSE/WebSocket usa `Streaming: true` para no romper `Flusher`/`Hijacker`. `Response`, `Exception` y `View` permiten cortocircuitar, sustituir respuestas o capturar pánicos.

## Errores, redirecciones y shortcuts

```go title="blog/views.go"
func CrearPost(w http.ResponseWriter, r *web.Request) {
    if r.Method != http.MethodPost {
        w.Header().Set("Allow", "POST")
        w.WriteHeader(http.StatusMethodNotAllowed)
        return
    }
    if err := r.ParseForm(); err != nil {
        web.BadRequest(w, r, "Formulario ilegible")
        return
    }
    // ... validar y guardar
    views.Redirect(w, r, "/blog/", false) // 302; true para 301
}
```

- `web.NotFound`, `web.BadRequest`, `web.PermissionDenied`, `web.ServerError` escriben páginas de error consistentes. Con `Debug=true` los pánicos muestran stack trace; con `Debug=false` nunca filtran detalles.
- `views.Redirect` redirige con 302/301.
- `views.GetObjectOr404` convierte `errs.ErrDoesNotExist` en 404 y cualquier otro error en 500.
- `views.JsonResponse` serializa JSON con `Content-Type` correcto.

## Vistas genéricas, paginación y streaming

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

Para respuestas incrementales o SSE usa un `http.Flusher`/`ResponseController`; el middleware `Session` detecta peticiones de streaming por `Accept: text/event-stream`, `Upgrade` o `web.WithStreaming(ctx)` y no almacena en búfer la respuesta. Los detalles de vistas genéricas y plantillas están en la [guía de plantillas y vistas](guias/plantillas-vistas.md).

## Archivos estáticos

En desarrollo `runserver` sirve los directorios `static/` de las apps. En producción, `serve` monta `StaticRoot` en `StaticURL` si está configurado, y recomienda servir estáticos desde un proxy/CDN.

```bash title="Terminal"
go run . collectstatic --clear
go run . serve --addr :8080 --static-max-age 24h
```

Usa `{% static "css/app.css" %}` en plantillas y, si necesitas cache-busting, ejecuta `collectstatic --hashed` y carga el manifiesto en `engine.StaticManifest`.

## Namespaces, argumentos por nombre y conversores

```go
web.RegisterConverter("year", `(19|20)[0-9]{2}`)
router := web.Patterns(web.Include("blog/", blogURLs).Namespace("blog"))
router.Reverse("blog:post", web.Kwargs{"year": 2024, "pk": 7})
```

En plantillas: `{% url "blog:post" year=2024 pk=post.ID %}`.

`router.Resolve(ruta)` devuelve la ruta que coincide y sus parámetros, y un
handler lee el nombre en `request.URLName`.

## Rutas con expresiones regulares, reverse perezoso y exenciones CSRF

```go
var home = foundry.ReverseLazy("home") // se resuelve al usarlo; puede nombrar rutas posteriores

var URLs = foundry.Patterns(
	foundry.Path("", index, "home"),
	foundry.RePath(`^archive/(?P<year>[0-9]{4})/$`, archive, "archive"), // Reverse("archive", 2024)
	foundry.Path("hooks/payments/", payments, "payments").CSRFExempt(),
)
```

Un `RePath` sin `$` acepta un prefijo. `CSRFExempt` funciona si el router es `Settings.RootHandler` (o se pasó a `foundry.SetDefaultRouter`); en otro caso la ruta sigue protegida. Una vista exenta no debe autenticar con cookies.

## Prefijos de idioma

```go
foundry.Settings{LanguageCode: "en", Languages: []foundry.Language{{Code: "en", Name: "English"}, {Code: "es", Name: "Español"}}}

var URLs = foundry.Patterns(
	foundry.I18nPatterns(foundry.Path("about/", about, "about")), // /en/about/ y /es/about/
	foundry.Path("i18n/setlang/", foundry.SetLanguage, "set_language"),
)
```

El prefijo activa el idioma y `{% url %}` lo conserva. `/about/` redirige al prefijo negociado; `.WithoutDefaultPrefix()` sirve el idioma por defecto sin prefijo. En Go usa `router.ReverseContext(r.Context(), "about")`. `Settings.Languages` también limita `i18n.LocaleMiddleware`; `i18n.Languages()` y `{% get_available_languages as languages %}` lo listan. `SetLanguage` recibe un POST con `language` y `next` (incluye `{% csrf_token %}`).

## Niveles de los mensajes

`messages.Add` guarda mensajes de nivel `info` en adelante. Cámbialo con `Settings.MessageLevel` o, para una petición, `messages.SetLevel(r, messages.Debug)`.

## Archivos subidos, cabeceras por vista y etiquetas traducidas

```go
foundry.Settings{MediaRoot: "uploads", MediaURL: "/media/"} // donde ModelForm guarda los archivos
```

Con `Debug`, `runserver` sirve esos archivos; en producción usa tu servidor web o un almacenamiento de objetos.

- `foundry.XFrameOptionsDeny`, `XFrameOptionsSameOrigin` y `XFrameOptionsExempt` sustituyen al middleware de seguridad en una vista.
- `foundry.EnsureCSRFCookie` envía la cookie CSRF a las páginas cuyo JavaScript la lee.
- Las etiquetas, ayudas y opciones fijas de los formularios se traducen con el contexto del formulario (`form.SetContext(r.Context())`); márcalas con `i18n.Noop("...")` para `makemessages`.
- `form.Customize("Born", forms.SelectDateWidget())` aplica opciones a un campo generado.
