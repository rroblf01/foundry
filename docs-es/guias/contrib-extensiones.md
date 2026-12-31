---
description: Usa las apps contrib de Django (sites, redirects, flatpages, humanize, sitemaps, syndication, contenttypes), manifiestos estáticos y el shell interactivo.
---

# Apps contrib, shell y CLI

> Usa las apps contrib de Django (sites, redirects, flatpages, humanize, sitemaps, syndication, contenttypes), manifiestos estáticos y el shell interactivo.

!!! abstract "Archivos que vas a crear o modificar"
    - `settings.go` — añade apps contrib a `InstalledApps` y su middleware.
    - `urls.go` — monta sitios, redirects, flatpages, sitemaps y syndication.
    - `plugins/` — plugins propios con `plugins.NewRegistry`.
    - `blog/admin.go` — personaliza el admin usando hooks y utilidades.
    - `comandos CLI` — se ejecutan con `go run . <comando>`; el código vive en `internal/cli`/paquetes.

Al importar `sites`, `redirects` o `flatpages`, `go run . migrate` crea sus tablas. Para editarlos en el admin usa los registros ya preparados: `sitesadmin.Register(nil)`, `redirectsadmin.Register(nil)` y `flatpagesadmin.Register(nil)` (paquetes `contrib/sites/sitesadmin`, `contrib/redirects/redirectsadmin` y `contrib/flatpages/flatpagesadmin`; `nil` es el sitio de admin por defecto). Un redirect con la ruta nueva vacía responde **410 Gone**. En lugar de una ruta comodín, `flatpages.FallbackMiddleware(nil)` sirve la página plana solo cuando la aplicación responde 404 a un `GET`/`HEAD`; colócalo después del middleware de autenticación.

## Passkeys

```go
foundry.Include("passkeys/", passkeys.URLs())
```

`contrib/passkeys` permite entrar con passkeys WebAuthn (ES256, Ed25519 o RS256),
con verificación del usuario obligatoria. Ejecuta `migrate` para crear sus tablas.
Los usuarios con sesión añaden y borran passkeys en `/passkeys/`, tras confirmar su
contraseña, y entran en `/passkeys/login/`. En tu propia página de acceso:

```html
<button data-passkey="login" data-csrf="{{ csrf_token }}">Entrar con passkey</button>
<p role="alert" data-passkey-status></p>
<script src="/passkeys/passkeys.js"></script>
```

Los navegadores solo ofrecen passkeys con HTTPS o en `localhost` (no en
`127.0.0.1`). Por defecto quedan ligadas al host de la petición, que
`AllowedHosts` limita; usa `passkeys.Config{RPID: "example.com", Origins: ...}`
para compartirlas con subdominios. No se pide atestación, así que se acepta
cualquier autenticador. Cambiar la contraseña no borra las passkeys: tras un
acceso indebido a una cuenta, revisa también la lista.

## Barra de depuración

```go
Middleware: []foundry.Middleware{middleware.Security{}, debugtoolbar.Middleware{}, ...}
```

Con `Debug`, `contrib/debugtoolbar` añade a cada página HTML un panel con el
estado, la duración, las consultas del ORM, las plantillas y avisos de posibles
N+1 o consultas repetidas. Solo lo ven las peticiones desde esta máquina (o desde
`InternalIPs`) que no lleguen a través de un proxy. No necesita JavaScript.

## 1. Sites, redirects y flatpages

```go
import (
    "github.com/rroblf01/foundry/v3/contrib/sites"
    "github.com/rroblf01/foundry/v3/contrib/redirects"
    "github.com/rroblf01/foundry/v3/contrib/flatpages"
)

handler = sites.Middleware(sites.MiddlewareOptions{Required: true})(handler)
site, ok := sites.FromContext(r.Context())

handler = redirects.Middleware(nil)(handler)

flatpages.View(nil)(w, &web.Request{Request: r, Params: map[string]string{}})
```

Como en Django, `redirects.Middleware` solo actúa cuando la aplicación responde 404 a una
petición `GET` o `HEAD`, así que una redirección nunca oculta una página que
existe (para eso está `Router.Redirect`). Conserva la cadena de consulta y
responde 301 (`Permanent`) o 302, o 410 si `NewPath` está vacío.

`sites` resuelve el host contra `django_site` y lo guarda en el contexto. `redirects` usa `django_redirect`, soporta coincidencia exacta y con barra final, preserva query strings y evita bucles. `flatpages` sirve páginas de `django_flatpage`, con `LoginRequired` opcional y redirección al login conservando `next`.

## 2. Humanize, sitemaps y syndication

```go
humanize.Register(engine)

sitemap := sitemaps.Handler(func(r *web.Request) []sitemaps.URL {
    return []sitemaps.URL{{Loc: "https://example.com/", ChangeFreq: "daily", Priority: 1}}
})

rss := syndication.RSSHandler(func(r *web.Request) syndication.Feed {
    return syndication.Feed{Title: "Noticias", Link: "https://example.com/", Items: items}
})
atom := syndication.AtomHandler(func(r *web.Request) syndication.Feed {
    return syndication.Feed{Title: "Noticias", Link: "https://example.com/", Items: items}
})
```

`humanize` añade `intcomma`, `intword`, `ordinal`, `apnumber`, `naturaltime` y `naturalday`. `sitemaps` genera XML con `loc`, `lastmod`, `changefreq` y `priority` escapados; las rutas que empiezan por `/` se completan con el host de la petición y los resultados de más de 50.000 URL se paginan (`?p=2`). Para publicar un índice de sitemaps usa secciones: `foundry.Include("", sitemaps.Routes(sitemaps.NewSection("posts", build), ...))` sirve `/sitemap.xml` (índice) y `/sitemap-posts.xml`; define `Count` e `Items` en `sitemaps.Section` para cargar una página cada vez. `syndication` produce RSS 2.0 y Atom 1.0 con GUID/ID, autor, fechas y contenido escapado.

## 3. Content types, estáticos con hash y plugins

```go
if err := contenttypes.Install(ctx, connection); err != nil { log.Fatal(err) }
ct, err := contenttypes.Get(ctx, "blog", "post")
ct, err = contenttypes.ForModel[Post](ctx)
_ = ct
```

```bash
go run . collectstatic --hashed
# genera copias con hash y staticfiles.json; {% static %} resuelve el manifiesto
# o usa un nombre de manifiesto personalizado:
go run . collectstatic --manifest=staticfiles.json
```

Los `contenttypes` son identificadores estables `(app_label, model)` para relaciones genéricas. Embebe `contenttypes.GenericForeignKey` (`ContentType` + `ObjectID`, con `Set`/`Get`/`Clear`/`IsSet`) y usa `contenttypes.GenericRelation[T]` (`All(ctx, owner)`, `Count(ctx, owner)`, `Add(ctx, owner, obj)`) para el acceso inverso desde cualquier modelo registrado con PK entero; el admin ofrece `admin.GenericInlineFor[T]`. `collectstatic --hashed --manifest` crea copias direccionadas por contenido y `staticfiles.json`, que `templates.Engine.StaticManifest` integra con `{% static %}`.

## 4. Shell interactivo y CLI

```bash
go run . shell
# >>> Post.Objects.Count()
# >>> a, b := 1, 2
# >>> Post.Objects.Filter("Published", true).All()

go run . shell -c 'Post.Objects.Count()'

# Otros comandos útiles
foundry startapp tareas
go run . inspectdb
go run . dumpdata blog.Post > posts.json
go run . loaddata posts.json
go run . testserver --fixture=posts.json
go run . sqlsequencereset
go run . remove_stale_contenttypes
```

El shell tiene evaluador con `go/parser`, asignaciones múltiples, modelos precargados, historial persistente, edición de línea TTY, autocompletado y límites de evaluación. `startproject`/`startapp` generan proyectos/apps con la estructura Django-like; `testserver` levanta un servidor con fixtures para pruebas manuales.

## 5. Plugins y extensiones

```go
registry := plugins.NewRegistry()
if err := registry.Register(plugins.Func{
    PluginName: "mi-plugin",
    InitFunc: func(ctx *plugins.Context) error {
        ctx.Registry.AddHook("despues-de-guardar", func(context.Context, any) error {
            return nil
        })
        return nil
    },
}); err != nil {
    log.Fatal(err)
}
if err := registry.Load(ctx, nil); err != nil { log.Fatal(err) }
if err := registry.Start(ctx); err != nil { log.Fatal(err) }
defer registry.Stop(ctx)
```

El registro de plugins respeta el orden de inicialización, ejecuta hooks de ciclo de vida y permite añadir middleware y rutas. Para funcionalidades específicas de negocio, combina plugins con paquetes como `audit`, `tenancy`, `oauth`, `jobs` y `observability`.

## 6. Más ejemplos: montar contrib en `urls.go`

```go title="urls.go"
import (
    "github.com/rroblf01/foundry/v3/contrib/flatpages"
    "github.com/rroblf01/foundry/v3/contrib/redirects"
    "github.com/rroblf01/foundry/v3/contrib/sites"
    "github.com/rroblf01/foundry/v3/contrib/sitemaps"
    "github.com/rroblf01/foundry/v3/contrib/syndication"
)

root := foundry.Patterns(
    foundry.Include("admin/", admin.URLs()),
    foundry.Path("sitemap.xml", sitemaps.Handler(func(r *web.Request) []sitemaps.URL {
        return []sitemaps.URL{{Loc: "https://example.com/blog/", ChangeFreq: "daily", Priority: 1}}
    })),
    foundry.Path("feed/", syndication.RSSHandler(func(r *web.Request) syndication.Feed {
        return syndication.Feed{Title: "Mi blog", Link: "https://example.com/", Items: items}
    })),
    foundry.Path("<path:url>", flatpages.View(nil)), // catch-all: mount last
)
```

### Redirect y sitio en middleware

```go title="settings.go"
Middleware: []foundry.Middleware{
    middleware.Security{},
    middleware.Session{Manager: sessionManager},
    middleware.CSRF{},
    middleware.Messages{},
    middleware.Authentication{},
    foundry.MiddlewareFunc(sites.Middleware(sites.MiddlewareOptions{})),
    foundry.MiddlewareFunc(redirects.Middleware(nil)),
},
```

### Shell y comandos útiles

```bash title="Terminal"
go run . shell
go run . shell -c 'Post.Objects.Count()'
go run . dumpdata blog.Post --indent=2 --output=posts.json
go run . loaddata posts.json
go run . inspectdb
foundry startapp tareas
```

