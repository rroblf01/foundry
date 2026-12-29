---
description: Master the template engine, generic views, pagination, static files and context processors.
---

# Templates, views and static files

> Master the template engine, generic views, pagination, static files and context processors.

!!! abstract "Files you are going to create or modify"
    - `templates/base.html` — base template with `{% block title %}` and `{% block content %}`.
    - `blog/templates/blog/index.html` — example of inheritance, a loop and filters.
    - `blog/views.go` — views and calls to `views.Render`.
    - `blog/urls.go` — routes with converters and names for `{% url %}`.
    - `settings.go` — template directories, context processors and static files.
    - `blog/static/blog/style.css` — app CSS copied by `collectstatic`.

## 1. Template inheritance and syntax

```html
<!-- base.html -->
<!DOCTYPE html>
<html lang="en">
<head><title>{% block title %}My site{% endblock %}</title></head>
<body>
  <header>{% include "_cabecera.html" %}</header>
  <main>{% block content %}{% endblock %}</main>
</body>
</html>

<!-- posts/lista.html -->
{% extends "base.html" %}
{% block title %}Posts · {{ block.super }}{% endblock %}
{% block content %}
  {% for post in object_list %}
    <article>
      <h2><a href="{% url 'post_detalle' post.ID %}">{{ post.Title }}</a></h2>
      <p>{{ post.Body|truncatechars_html:160 }}</p>
      {% if post.Published %}<span>Published</span>{% endif %}
    </article>
  {% empty %}
    <p>No results.</p>
  {% endfor %}
{% endblock %}
```

Autoescaping is enabled; for trusted HTML use `|safe` or `templates.SafeString`. There are tags for dates (`now`), cycles, `firstof`, `widthratio`, `regroup`, `filter`, `lorem` and more, and filters for text, lists, dictionaries, JSON, URLs, dates and numbers.

## 2. Libraries and context processors

```go
engine := templates.New()
engine.RegisterLibrary("posts", templates.Library{
    Tags: map[string]templates.TagFunc{"badge": func(args []any, data templates.D) (any, error) {
        return templates.SafeString(`<span class="badge">` + html.EscapeString(fmt.Sprint(args[0])) + `</span>`), nil
    }},
    Filters: map[string]templates.FilterFunc{"shout": func(v any, args []any) (any, error) {
        return strings.ToUpper(fmt.Sprint(v)) + "!", nil
    }},
})
```

```html
{% load badge shout from posts %}
{% badge "new" %} {{ titulo|shout }}
```

```go
engine.ContextProcessors = []templates.ContextProcessor{
    func(r *http.Request) templates.D {
        if user, ok := auth.CurrentUser(&web.Request{Request: r}); ok {
            return templates.D{"current_user": user}
        }
        return templates.D{}
    },
}
```

An unknown `{% load %}` or a missing member fails at parse time; loaded libraries only affect the template that imports them.

### Template fragment cache

If you configure `Engine.FragmentCache`, the `{% cache key timeout [tags...] %}` tag stores the rendered HTML of the block. `key` and `timeout` are expressions (the timeout accepts numeric seconds or a duration such as `"5m"`) and the optional tags allow invalidating groups of fragments. If `FragmentCache` is nil the tag is disabled and the block renders normally.

```go
engine.FragmentCache = cache.NewLocMemCache("")
// Or a tiered cache with a bounded L1 and Redis L2:
engine.FragmentCache = cache.NewTieredCache(
    cache.NewLocMemCache(""), cache.NewRedisCache("127.0.0.1:6379"),
)
engine.FragmentCachePrefix = "shop" // defaults to "foundry:template"
```

```html
{% cache "card:"|add:producto.ID 300 "products" %}
  <article><h2>{{ producto.Titulo }}</h2><p>{{ producto.Precio }}</p></article>
{% endcache %}
```

Cached HTML is inserted without being escaped again; concurrent misses for the same key are coalesced with a local singleflight. Invalidate by tag with `engine.InvalidateFragmentTag(ctx, "products")`. With `TieredCache` and `SubscribeInvalidation`, deleted keys propagate across instances. The TTL must be positive.

## 3. Generic views and pagination

```go
var PostCreate = views.CreateView(views.CreateViewOptions[Post]{
    Template: "posts/form.html",
    Form: func() (*forms.ModelForm[Post], error) { return forms.NewModelForm[Post]() },
    SuccessURL: func(r *web.Request, post *Post) string {
        return fmt.Sprintf("/posts/%d/", post.ID)
    },
})

var PostList = views.PaginatedListView("posts/lista.html", func(r *web.Request) *orm.QuerySet[Post] {
    return orm.Objects[Post]().Filter("Published", true).OrderBy("-Created")
}, 12)

var OldURL = views.RedirectView(views.RedirectViewOptions{
    Target: func(r *web.Request) string { return "/blog/" + r.Param("slug") },
    Permanent: true,
})
```

The paginated template receives `object_list`, `page_obj`, `paginator` and `is_paginated`; `?page=N` selects the page and an out-of-range page returns 404. There are also year/month/day archive views, `TodayArchiveView`, `DateDetailView` and `FormView`.

### Full CRUD with `views.CRUD`

```go
var PostCRUD = views.CRUD[Post](views.CRUDOptions[Post]{
    Namespace:    "posts",
    Queryset:     func(r *web.Request) *orm.QuerySet[Post] { return orm.Objects[Post]().OrderBy("-Created") },
    PerPage:      20,
    SearchFields: []string{"Title", "Body"},
})

root := foundry.Patterns(
    foundry.Include("posts/", PostCRUD),
    // ...
)
```

It registers the routes `posts:list`, `posts:detail`, `posts:create`,
`posts:update` and `posts:delete` (`""`, `<int:id>/`, `add/`, `<int:id>/edit/` and
`<int:id>/delete/`). `LookupField`, `LookupParam` and `LookupConverter` support
`int`, `slug`, `uuid` or `str` keys; `SearchFields` enables `?q=` with
`icontains` OR and `PerPage` controls pagination (a negative value disables it).
Use the templates `posts/list.html`, `posts/detail.html`, `posts/form.html` and
`posts/confirm_delete.html`, or `views.DefaultCRUDTemplates("posts")` for
accessible starter templates that extend `base.html`. `Context`, `Fetch` and
`SuccessURL` customize the views, and `foundry startapp <app> --crud` generates
the full CRUD and wires it into projects created with `startproject`.

## 4. Static files and generated HTML

```html
<link rel="stylesheet" href="{% static "css/site.css" %}">
```

```bash
go run . collectstatic
# Optional: hashed copies + staticfiles.json
go run . collectstatic --hashed
go run . collectstatic --manifest=staticfiles.json
```

Configure `StaticURL` and `StaticRoot` in `Settings`. Load the manifest with `staticfiles.LoadManifest` into `engine.StaticManifest` so `{% static %}` resolves the hashed name; projects generated by `startproject` already do this. If a form is rendered from Go, insert it with `{{ form.AsDiv|safe }}`.

## 5. More examples: context processor and a paginated view

### Registering a context processor

```go title="main.go"
engine := templates.New("templates")
engine.AppDirs = true
engine.ContextProcessors = append(engine.ContextProcessors,
    func(r *http.Request) templates.D {
        return templates.D{"site_name": "My site", "year": time.Now().Year()}
    },
)
views.Engine = engine
URLs.SetURLResolver(engine)
```

Use the values in any template without passing them from every view:

```html title="templates/base.html"
<footer>© {{ year }} {{ site_name }}</footer>
```

### Route and template for a paginated list

```go title="blog/urls.go"
root := foundry.Patterns(
    foundry.Path("posts/", blog.PostList, "post_list"),
    foundry.Path("posts/<int:id>/", blog.PostDetail, "post_detail"),
)
```

```html title="blog/templates/blog/lista.html"
{% extends "base.html" %}
{% block title %}Posts · {{ site_name }}{% endblock %}
{% block content %}
<h1>Posts</h1>
{% for post in object_list %}
  <article>
    <h2><a href="{% url "post_detail" post.ID %}">{{ post.Title }}</a></h2>
    <p>{{ post.Created }}</p>
  </article>
{% empty %}
  <p>No posts yet.</p>
{% endfor %}
{% if page_obj.HasNext %}<a href="?page={{ page_obj.NextPageNumber }}">Next</a>{% endif %}
{% endblock %}
```
