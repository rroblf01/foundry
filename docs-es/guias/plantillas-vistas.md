---
description: Domina el motor de plantillas, las vistas genéricas, la paginación, los archivos estáticos y los procesadores de contexto.
---

# Plantillas, vistas y estáticos

> Domina el motor de plantillas, las vistas genéricas, la paginación, los archivos estáticos y los procesadores de contexto.

!!! abstract "Archivos que vas a crear o modificar"
    - `templates/base.html` — plantilla base con `{% block title %}` y `{% block content %}`.
    - `blog/templates/blog/index.html` — ejemplo de herencia, bucle y filtros.
    - `blog/views.go` — vistas y llamadas a `views.Render`.
    - `blog/urls.go` — rutas con convertidores y nombres para `{% url %}`.
    - `settings.go` — directorios de plantillas, procesadores de contexto y estáticos.
    - `blog/static/blog/style.css` — CSS de la app copiado por `collectstatic`.

## 1. Herencia y sintaxis de plantillas

```html
<!-- base.html -->
<!DOCTYPE html>
<html lang="es">
<head><title>{% block title %}Mi sitio{% endblock %}</title></head>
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
      {% if post.Published %}<span>Publicado</span>{% endif %}
    </article>
  {% empty %}
    <p>No hay resultados.</p>
  {% endfor %}
{% endblock %}
```

El autoescape está activo; para HTML confiable usa `|safe` o `templates.SafeString`. Hay tags para fechas (`now`), ciclos, `firstof`, `widthratio`, `regroup`, `filter`, `lorem` y más, y filtros para texto, listas, diccionarios, JSON, URLs, fechas y numbers.

## 2. Librerías y procesadores de contexto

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
{% badge "nuevo" %} {{ titulo|shout }}
```

```go
engine.ContextProcessors = []templates.ContextProcessor{
    func(r *http.Request) templates.D {
        return templates.D{"current_user": auth.UserFromRequest(r)}
    },
}
```

Un `{% load %}` desconocido o un miembro inexistente falla al parsear; las librerías cargadas solo afectan a la plantilla que las importa.

## 3. Vistas genéricas y paginación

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

La plantilla paginada recibe `object_list`, `page_obj`, `paginator` e `is_paginated`; `?page=N` selecciona la página y una página fuera de rango devuelve 404. También existen vistas de archivo por año/mes/día, `TodayArchiveView`, `DateDetailView` y `FormView`.

## 4. Archivos estáticos y HTML generado

```html
<link rel="stylesheet" href="{% static "css/site.css" %}">
```

```bash
go run . collectstatic
# Opcional: copias con hash + staticfiles.json
go run . collectstatic --hashed
go run . collectstatic --manifest=staticfiles.json
```

Configura `StaticURL` y `StaticRoot` en `Settings`. El manifiesto se integra en `templates.Engine` para que `{% static %}` resuelva el nombre con hash. Si un formulario se renderiza desde Go, insértalo con `{{ form.AsDiv|safe }}`.

## 5. Más ejemplos: procesador de contexto y vista con paginación

### Registrar un procesador de contexto

```go title="main.go"
engine := templates.New("templates")
engine.AppDirs = true
engine.ContextProcessors = append(engine.ContextProcessors,
    func(r *http.Request) templates.D {
        return templates.D{"site_name": "Mi sitio", "year": time.Now().Year()}
    },
)
views.Engine = engine
URLs.SetURLResolver(engine)
```

Usa los valores en cualquier plantilla sin pasarlos desde cada vista:

```html title="templates/base.html"
<footer>© {{ year }} {{ site_name }}</footer>
```

### Ruta y plantilla de una lista paginada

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
{% for post in page_obj.ObjectList %}
  <article>
    <h2><a href="{% url "post_detail" post.ID %}">{{ post.Title }}</a></h2>
    <p>{{ post.Created }}</p>
  </article>
{% empty %}
  <p>Todavía no hay posts.</p>
{% endfor %}
{% if page_obj.HasNext %}<a href="?page={{ page_obj.NextPageNumber }}">Siguiente</a>{% endif %}
{% endblock %}
```

