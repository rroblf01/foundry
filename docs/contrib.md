# Contrib apps guide

Foundry ships the Django contrib packages that applications commonly depend
on. Each package is independent and uses the normal ORM, middleware and
template hooks.

## Passkeys

```go
foundry.Include("passkeys/", passkeys.URLs())
```

`contrib/passkeys` signs users in with WebAuthn passkeys (ES256, Ed25519 or
RS256), with user verification required. Run `migrate` to create its tables.
Signed-in users add and delete passkeys at `/passkeys/`, after confirming their
password, and sign in at `/passkeys/login/`. On your own login page:

```html
<button data-passkey="login" data-csrf="{{ csrf_token }}">Sign in with a passkey</button>
<p role="alert" data-passkey-status></p>
<script src="/passkeys/passkeys.js"></script>
```

Browsers offer passkeys only over HTTPS or on `localhost` (not `127.0.0.1`).
By default the passkeys are bound to the request's host, which `AllowedHosts`
restricts; set `passkeys.Config{RPID: "example.com", Origins: ...}` to share them
with subdomains. Attestation is not requested, so any authenticator is accepted.
Changing a password does not remove passkeys: after a compromised account, check
the list too. Changing `SecretKey` keeps registered passkeys working.

## Debug toolbar

```go
Middleware: []foundry.Middleware{middleware.Security{}, debugtoolbar.Middleware{}, ...}
```

With `Debug`, `contrib/debugtoolbar` adds a panel to each HTML page with the
status, duration, ORM queries, templates and warnings for likely N+1 or repeated
queries. Only requests from this machine (or `InternalIPs`) that did not come
through a proxy see it. It needs no JavaScript.

## 1. Sites

```go
import "github.com/rroblf01/foundry/v3/contrib/sites"

handler = sites.Middleware(sites.MiddlewareOptions{Required: true})(handler)
site, ok := sites.FromContext(r.Context())
```

`Site` uses the `django_site` table. The middleware resolves the host
(`example.com:8080` → `example.com`), stores it in the request context and can
reject requests without a matching site. Use `sites.WithSite` for explicit
overrides (tests, background jobs, admin).

Importing `sites`, `redirects` or `flatpages` makes `go run . migrate` create
their tables. To edit them in the admin register the models as usual, for
example `admin.Register[redirects.Redirect](admin.Options{})`.

## 2. Redirects

```go
import "github.com/rroblf01/foundry/v3/contrib/redirects"

handler = redirects.Middleware(nil)(handler)
```

`Redirect` uses `django_redirect` and matches exact paths plus trailing-slash
variants. As in Django, the middleware only acts when the application answers 404
to a `GET` or `HEAD` request, so a redirect never hides an existing page (use
`Router.Redirect` for that). It preserves the query string and returns 301
(`Permanent`) or 302, or 410 when `NewPath` is empty. A redirect to the same path
is ignored to avoid loops.

## 3. Flatpages

```go
import "github.com/rroblf01/foundry/v3/contrib/flatpages"

root := foundry.Patterns(foundry.Path("", flatpages.View(nil)))
```

`FlatPage` uses `django_flatpage` with `URL`, `Title`, `Content`,
`TemplateName` (default `flatpages/default.html`) and `LoginRequired`. The view
tries exact and trailing-slash URLs, redirects anonymous users to
`/accounts/login/?next=...` when required, and renders the page template with
`flatpage` in the context.

To edit these models in the admin, use the ready-made registrations (the
counterparts of the admin classes Django ships); each one takes an admin site,
`nil` meaning the default one:

```go
import (
    "github.com/rroblf01/foundry/v3/contrib/flatpages/flatpagesadmin"
    "github.com/rroblf01/foundry/v3/contrib/redirects/redirectsadmin"
    "github.com/rroblf01/foundry/v3/contrib/sites/sitesadmin"
)

for _, register := range []func(*admin.AdminSite) error{
    sitesadmin.Register, redirectsadmin.Register, flatpagesadmin.Register,
} {
    if err := register(nil); err != nil {
        log.Fatal(err)
    }
}
```

A redirect with an empty new path answers **410 Gone**.

Instead of a catch-all route, `flatpages.FallbackMiddleware(nil)` serves a flat
page only when the application answers 404 to a `GET` or `HEAD`, like Django's
`FlatpageFallbackMiddleware`. Put it after the authentication middleware.

## 4. Humanize filters

```go
import "github.com/rroblf01/foundry/v3/contrib/humanize"

humanize.Register(engine)
```

Adds `intcomma`, `intword`, `ordinal`, `apnumber`, `naturaltime` and
`naturalday`. Example: `{{ 1234567|intcomma }}` → `1,234,567`.

## 5. Sitemaps

```go
import "github.com/rroblf01/foundry/v3/contrib/sitemaps"

handler := sitemaps.Handler(func(r *web.Request) []sitemaps.URL {
    return []sitemaps.URL{{Loc: "https://example.com/", ChangeFreq: "daily", Priority: 1}}
})
```

Generates a sitemap `urlset` with `loc`, `lastmod`, `changefreq` and
`priority`, escaping values and serving `application/xml`. Locations starting
with `/` are completed with the request's host, and results over 50,000 URLs are
split in pages (`?p=2`).

Large sites publish a sitemap index with one file per section and page:

```go
posts := sitemaps.NewSection("posts", func(r *web.Request) []sitemaps.URL { ... })
products := sitemaps.Section{
    Name:  "products",
    Count: func(r *web.Request) (int, error) { ... },
    Items: func(r *web.Request, offset, limit int) ([]sitemaps.URL, error) { ... },
}

// Serves /sitemap.xml (the index) and /sitemap-<name>.xml.
foundry.Include("", sitemaps.Routes(posts, products))
```

`Count` and `Items` load one page at a time; `Limit` lowers the page size and
`LastMod` dates a section in the index.

## 6. Syndication

```go
import "github.com/rroblf01/foundry/v3/contrib/syndication"

rss := syndication.RSSHandler(func(r *web.Request) syndication.Feed {
    return syndication.Feed{Title: "News", Link: "https://example.com/", Items: items}
})
atom := syndication.AtomHandler(...)
```

`RSS` emits RSS 2.0 and `Atom` emits Atom 1.0, including GUID/ID, author,
publication/update dates and escaped text. Handlers serve the matching
`application/rss+xml` / `application/atom+xml` content type.

## 7. Content types

```go
import "github.com/rroblf01/foundry/v3/contrib/contenttypes"

if err := contenttypes.Install(ctx, connection); err != nil { ... }
ct, err := contenttypes.Get(ctx, "blog", "post")
ct, err = contenttypes.ForModel[Post](ctx)
```

`Install` creates `django_content_type` and synchronises every registered model;
`Sync` is idempotent. Content types are stable `(app_label, model)` identifiers
for generic relations and cross-app links.

Embed `GenericForeignKey` to link a model to any registered model with a
single integer primary key, and use `GenericRelation[T]` for reverse access:

```go
type TaggedItem struct {
    orm.Model
    contenttypes.GenericForeignKey
    Tag string `foundry:"CharField,max_length=80"`
}
item.Set(ctx, &post)                 // stores content type + object id
target, err := item.Get(ctx)         // loads the concrete model
comments, err := post.Comments.All(ctx, post) // GenericRelation[Comment]
```

`GenericForeignKey` exposes `ContentType`/`ObjectID` fields, `Set`, `Get`,
`Clear` and `IsSet`; `GenericRelation[T]` provides `All`, `Count` and `Add`.
The admin can edit related rows with `admin.GenericInlineFor`.

## 8. PostgreSQL fields

`contrib/postgres` adds `ArrayField`, `HStoreField` and `RangeField` values,
migrations and `@>`/`&&` lookups. See `docs/postgres.md`.

## 9. GIS

`contrib/gis` adds `PointField`/`GeometryField`, PostGIS migrations, spatial
lookups (`within`, `contains`, `intersects`, `distance_lte`, `dwithin`, ...)
and ModelForm/admin registration. See `docs/gis.md`.

## 10. Static manifests

`collectstatic --hashed` writes content-addressed copies and
`staticfiles.json`; see `docs/staticfiles.md`.

## 11. Registration and tests

The models register themselves on import (`orm.TryRegister`). Create the tables
with migrations or a small `CREATE TABLE` in tests. The packages avoid global
state except the model registry; middleware and handlers are safe for
concurrent requests. Add negative tests for login-required flatpages, redirect
loops and unknown sites.
