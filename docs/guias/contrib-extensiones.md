---
description: Use Django's contrib apps (sites, redirects, flatpages, humanize, sitemaps, syndication, contenttypes), static manifests, and the interactive shell.
---

# Contrib apps, shell, and CLI

> Use Django's contrib apps (sites, redirects, flatpages, humanize, sitemaps, syndication, contenttypes), static manifests, and the interactive shell.

!!! abstract "Files you are going to create or modify"
    - `settings.go` — adds contrib apps to `InstalledApps` and its middleware.
    - `urls.go` — mounts sites, redirects, flatpages, sitemaps and syndication.
    - `plugins/` — in-house plugins with `plugins.NewRegistry`.
    - `blog/admin.go` — customizes the admin using hooks and utilities.
    - CLI commands — run with `go run . <command>`; the code lives in `internal/cli` and packages.

## 1. Sites, redirects, and flatpages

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

`sites` resolves the host against `django_site` and saves it in the context. `redirects` uses `django_redirect`, supports exact and trailing slash matching, preserves query strings, and prevents loops. `flatpages` serves pages from `django_flatpage`, with optional `LoginRequired` and redirection to the login page while retaining `next`.

## 2. Humanize, sitemaps, and syndication

```go
humanize.Register(engine)

sitemap := sitemaps.Handler(func(r *web.Request) []sitemaps.URL {
    return []sitemaps.URL{{Loc: "https://example.com/", ChangeFreq: "daily", Priority: 1}}
})

rss := syndication.RSSHandler(func(r *web.Request) syndication.Feed {
    return syndication.Feed{Title: "News", Link: "https://example.com/", Items: items}
})
atom := syndication.AtomHandler(func(r *web.Request) syndication.Feed {
    return syndication.Feed{Title: "News", Link: "https://example.com/", Items: items}
})
```

`humanize` adds `intcomma`, `intword`, `ordinal`, `apnumber`, `naturaltime`, and `naturalday`. `sitemaps` generates XML with escaped `loc`, `lastmod`, `changefreq`, and `priority`. `syndication` produces RSS 2.0 and Atom 1.0 with GUID/ID, author, dates, and escaped content.

## 3. Content types, static with hash and plugins

```go
if err := contenttypes.Install(ctx, connection); err != nil { log.Fatal(err) }
ct, err := contenttypes.Get(ctx, "blog", "post")
ct, err = contenttypes.ForModel[Post](ctx)
_ = ct
```

```bash
go run . collectstatic --hashed
# creates content-hashed copies and staticfiles.json; {% static %} resolves the manifest
# or use a custom manifest name:
go run . collectstatic --manifest=staticfiles.json
```

`contenttypes` are stable identifiers `(app_label, model)` for generic relationships. Embed `contenttypes.GenericForeignKey` (`ContentType` + `ObjectID`, with `Set`/`Get`/`Clear`/`IsSet`) and use `contenttypes.GenericRelation[T]` (`All(ctx, owner)`, `Count(ctx, owner)`, `Add(ctx, owner, obj)`) for reverse access from any registered model with an integer primary key; the admin offers `admin.GenericInlineFor[T]`. `collectstatic --hashed --manifest` creates content-addressed copies and `staticfiles.json`, which `templates.Engine.StaticManifest` integrates with `{% static %}`.

## 4. Interactive shell and CLI

```bash
go run . shell
# >>> Post.Objects.Count()
# >>> a, b := 1, 2
# >>> Post.Objects.Filter("Published", true).All()

go run . shell -c 'Post.Objects.Count()'

# Other useful commands
foundry startapp tareas
go run . inspectdb
go run . dumpdata blog.Post > posts.json
go run . loaddata posts.json
go run . testserver --fixture=posts.json
go run . sqlsequencereset
go run . remove_stale_contenttypes
```

The shell has an evaluator with `go/parser`, multiple assignments, preloaded models, persistent history, TTY line editing, autocomplete, and evaluation limits. `startproject`/`startapp` generate projects/apps with a Django-like structure; `testserver` sets up a server with fixtures for manual testing.

## 5. Plugins and extensions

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

The plugin registry respects the initialization order, runs lifecycle hooks, and allows middleware and routes to be added. For business-specific functionalities, combine plugins with packages such as `audit`, `tenancy`, `oauth`, `jobs` and `observability`.

## 6. More examples: mounting contrib apps in `urls.go`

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
        return syndication.Feed{Title: "My blog", Link: "https://example.com/", Items: items}
    })),
    foundry.Path("<path:url>", flatpages.View(nil)), // catch-all: mount last
)
```

### Redirect and site middleware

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

### Shell and useful commands

```bash title="Terminal"
go run . shell
go run . shell -c 'Post.Objects.Count()'
go run . dumpdata blog.Post --indent=2 --output=posts.json
go run . loaddata posts.json
go run . inspectdb
foundry startapp tareas
```

