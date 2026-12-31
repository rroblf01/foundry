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

## Relaciones de los modelos

Las plantillas siguen las claves foráneas y los campos muchos a muchos como en Django. `{{ post.Author }}` escribe el objeto relacionado.

```html
{{ post.Author.Name }}
{% for tag in post.Tags.All %}{{ tag.Name }}{% empty %}-{% endfor %}
{{ post.Tags.Count }}
```

Cárgalas con `SelectRelated` y `PrefetchRelated` para evitar una consulta por fila.

Las relaciones inversas usan los nombres de Django: `{% for book in author.book_set.all %}` y `{{ author.book_set.count }}`. Un `related_name` sustituye a `book_set`, y el otro lado de una relación uno a uno es el nombre del modelo.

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

El autoescape está activo; para HTML confiable usa `|safe` o `templates.SafeString`. Hay tags para fechas (`now`), ciclos, `firstof`, `widthratio`, `regroup`, `filter`, `lorem` y más, y filtros para texto, listas, diccionarios, JSON, URLs, fechas y números.

- `{% include "./row.html" %}` y `{% extends "../base.html" %}` son relativos a la plantilla actual.
- `{% debug %}` escribe el contexto, solo con `Debug`.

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
        if user, ok := auth.CurrentUser(&web.Request{Request: r}); ok {
            return templates.D{"current_user": user}
        }
        return templates.D{}
    },
}
```

Un `{% load %}` desconocido o un miembro inexistente falla al parsear; las librerías cargadas solo afectan a la plantilla que las importa.

### Caché de fragmentos de plantilla

Si configuras `Engine.FragmentCache`, la etiqueta `{% cache clave timeout [tags...] %}` guarda el HTML renderizado del bloque. `clave` y `timeout` son expresiones (el timeout acepta segundos numéricos o una duración como `"5m"`) y las etiquetas opcionales permiten invalidar grupos de fragmentos. Si `FragmentCache` es nil la etiqueta está desactivada y el bloque se renderiza normal.

```go
engine.FragmentCache = cache.NewLocMemCache("")
// O caché por niveles con L1 acotado y Redis L2:
engine.FragmentCache = cache.NewTieredCache(
    cache.NewLocMemCache(""), cache.NewRedisCache("127.0.0.1:6379"),
)
engine.FragmentCachePrefix = "tienda" // por defecto "foundry:template"
```

```html
{% cache "tarjeta:"|add:producto.ID 300 "productos" %}
  <article><h2>{{ producto.Titulo }}</h2><p>{{ producto.Precio }}</p></article>
{% endcache %}
```

El HTML cacheado se inserta sin volver a escaparse; varios fallos concurrentes de la misma clave se agrupan con singleflight local. Invalida por etiqueta con `engine.InvalidateFragmentTag(ctx, "productos")`. Con `TieredCache` y `SubscribeInvalidation`, las claves eliminadas se propagan entre instancias. El TTL debe ser positivo.

### Etiquetas propias, parciales y compatibilidad

Los argumentos `nombre=valor` de una etiqueta propia llegan como un último
argumento `templates.Kwargs`, y `{% badge "nuevo" as html %}` guarda el
resultado en lugar de escribirlo.

`{% partialdef nombre [inline] %}` declara un fragmento que se pinta con
`{% partial nombre %}`; `Render` e `{% include %}` aceptan también
`"pagina.html#nombre"`. `{% get_media_prefix %}` escribe `Engine.MediaURL`.

Como en Django, `{% cycle ... as nombre %}` escribe su valor salvo con
`silent`, `{% cycle nombre %}` lo avanza, `{% url ... as nombre %}` deja la
variable vacía si la ruta no existe, `urlencode` conserva `/` y escribe `%20`,
y un `time.Time` a cero no muestra nada.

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

### CRUD completo con `views.CRUD`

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

Registra las rutas `posts:list`, `posts:detail`, `posts:create`,
`posts:update` y `posts:delete` (`""`, `<int:id>/`, `add/`, `<int:id>/edit/` y
`<int:id>/delete/`). `LookupField`, `LookupParam` y `LookupConverter` admiten
claves `int`, `slug`, `uuid` o `str`; `SearchFields` activa `?q=` con
`icontains` OR y `PerPage` controla la paginación (negativo la desactiva).
Usa las plantillas `posts/list.html`, `posts/detail.html`, `posts/form.html` y
`posts/confirm_delete.html`, o `views.DefaultCRUDTemplates("posts")` para unas
plantillas accesibles que extienden `base.html`. `Context`, `Fetch` y
`SuccessURL` personalizan las vistas, y `foundry startapp <app> --crud` genera
el CRUD completo y lo conecta en proyectos creados con `startproject`.

Los mensajes se escriben con `{{ message }}` y tienen `message.tags` (etiquetas
extra más el nivel, con `messages.Add(r, nivel, texto, "extra")`) y
`message.level_tag`. Una página admite `{% for x in page_obj %}`,
`page_obj.has_previous` y `has_other_pages`; `Paginator.GetPage(texto)` ajusta
los números no válidos y `ElidedPageRange` devuelve 0 en cada tramo omitido.

## 4. Archivos estáticos y HTML generado

```html
<link rel="stylesheet" href="{% static "css/site.css" %}">
```

```bash
# En producción; con Debug, runserver sirve StaticFilesDirs y app/static directamente.
go run . collectstatic
# Opcional: copias con hash + staticfiles.json
go run . collectstatic --hashed
go run . collectstatic --manifest=staticfiles.json
```

Configura `StaticURL` y `StaticRoot` en `Settings`. Carga el manifiesto con `staticfiles.LoadManifest` en `engine.StaticManifest` para que `{% static %}` resuelva el nombre con hash; el proyecto generado con `startproject` ya lo hace. Si un formulario se renderiza desde Go, insértalo con `{{ form.AsDiv|safe }}`.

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
{% for post in object_list %}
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

