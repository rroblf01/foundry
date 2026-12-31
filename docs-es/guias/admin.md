---
description: Registra modelos y exprime el changelist, las acciones, el historial con revert, las inlines anidadas, los fieldsets con pestañas y los sitios independientes.
---

# Interfaz de administración

> Registra modelos y exprime el changelist, las acciones, el historial con revert, las inlines anidadas, los fieldsets con pestañas y los sitios independientes.

!!! abstract "Archivos que vas a crear o modificar"
    - `blog/admin.go` — registra `Post` con `admin.Register[Post](admin.Options{...})`.
    - `blog/apps.go` — registro de la app para checks y permisos.
    - `urls.go` — monta `foundry.Include("admin/", admin.URLs())`.
    - `main.go` — configura el engine de plantillas que usa el admin.
    - `migrations/` — la tabla de historial del admin la crea `migrate`.

## 1. Instalar y registrar

```go
if err := admin.Install(ctx, connection); err != nil { log.Fatal(err) }
root := foundry.Patterns(foundry.Include("admin/", admin.URLs()))

admin.Register[Post](admin.Options{
    VerboseName:       "Publicación",
    VerboseNamePlural: "Publicaciones",
    ListDisplay:  []string{"Title", "Author", "Published", "Created"},
    ListFilter:   []string{"Published", "Created", "Author"},
    SearchFields: []string{"Title", "Body", "^Slug", "=ID"},
    Ordering:     []string{"-Created"},
    ListPerPage:  50,
})
```

`VerboseName` y `VerboseNamePlural` toman por defecto los valores de `Meta()` del modelo y, si no los hay, el nombre del tipo (plural con `s`). Las listas y la navegación usan el plural; el historial y los mensajes usan el `String()` del objeto.

Para gestionar usuarios y grupos como en Django llama a `admin.RegisterAuth()` (o `RegisterAuthOn(site)`); los proyectos de `startproject` ya lo hacen en `urls.go`. El hash de la contraseña nunca se muestra: el alta pide la contraseña dos veces, la edición permite fijar una nueva, y solo un superusuario puede cambiar `IsStaff`, `IsSuperuser`, grupos y permisos.

El registro valida campos y relaciones al arrancar. El comando `go run . check` ejecuta más de 80 checks `admin.E*` y detecta configuraciones problemáticas.

Al borrar (desde el formulario o con "Delete selected"), la confirmación lista lo que arrastrará un `CASCADE`, y las referencias `PROTECT`/`RESTRICT` impiden el borrado mostrando qué objetos lo bloquean.

La cabecera enlaza a **View site** (`AdminSite.SiteURL`, `/` por defecto; `"-"` lo oculta), al historial, a **Change password** (`/admin/password_change/`) y a **Log out**.

## Métodos de ModelAdmin

`RegisterWith` recibe hooks tipados, el equivalente a los métodos que escribirías
en un `ModelAdmin` de Django:

```go
admin.RegisterWith(admin.DefaultSite, admin.Options{
    ListDisplay: []string{"Title", "Summary"},
}, admin.TypedHooks[Post]{
    // los callables de list_display reciben el objeto.
    Columns: map[string]func(context.Context, *Post) string{
        "Summary": func(_ context.Context, p *Post) string { return p.Excerpt() },
    },
    // save_model: se ejecuta antes de validar; change es false al crear.
    BeforeSave: func(ctx context.Context, p *Post, change bool) error {
        if !change {
            return p.Author.Set(admin.RequestUser(ctx))
        }
        return nil
    },
})
```

`AfterSave` y `BeforeDelete` (`delete_model`/`delete_queryset`) completan el
conjunto. Si `BeforeSave` devuelve un `*errs.ValidationError`, se muestra en el
formulario. Los hooks de guardado se aplican a los formularios estándar, no a
`Options.Form`/`GetForm`. Los filtros, la búsqueda, el orden y la página del
listado se conservan tras editar.

## 2. Changelist: filtros, orden y columnas calculadas

```go
admin.Register[Project](admin.Options{
    ListDisplay: []string{"Name", "EstadoCalculado"},
    DisplayFuncs: map[string]func(context.Context, any) string{
        "EstadoCalculado": func(ctx context.Context, _ any) string { return "Activo" },
    },
    DisplayOrderFields: map[string]string{"EstadoCalculado": "Name"},
    SortableBy:         []string{"EstadoCalculado"},
    CustomFilters: []admin.Filter{
        {Name: "min_score", Title: "Puntuación mínima", Field: "Score", Lookup: "gte", Input: "number"},
        {Name: "bucket", Title: "Tramo", Choices: func(context.Context) ([]admin.FilterChoice, error) {
            return []admin.FilterChoice{{Value: "low", Label: "Bajo"}, {Value: "high", Label: "Alto"}}, nil
        }},
    },
})
```

Los filtros de campos booleanos, choices, relaciones y fechas generan selects tipados; el resto usa inputs adecuados o valores distintos. Los filtros personalizados pueden usar un campo/lookup o un hook tipado `TypedHooks.ApplyFilter`. La búsqueda admite rutas a través de relaciones (`Author__Name`) y prefijos `=` exacto, `^` empieza por y `@` contiene; el orden se controla con `?o=columna` y la selección muestra un contador accesible.

`SearchHelpText` se muestra bajo el buscador. `ShowFacets` enseña cuántos objetos tiene cada opción de filtro, respetando la búsqueda y los demás filtros: por defecto (`admin.FacetsAllow`) aparece el enlace **Show counts**; `admin.FacetsAlways` y `admin.FacetsNever` lo fuerzan. Cada opción cuesta una consulta `COUNT`.

Los formularios de alta se rellenan desde la query string (`add/?Title=x&Tags=1,2`, con nombres de campo Go) y desde `Options.GetInitial(ctx)`; la query string tiene prioridad.

## 3. Acciones e historial

```go
action := admin.ActionFunc("archive", "Archivar seleccionados",
    func(ctx context.Context, ids []int64) error {
        return archiveProjects(ctx, ids)
    },
    admin.ActionPermission("change_project"),
    admin.ActionRequiresConfirmation(),
    admin.ActionBatchSize(100),
    admin.ActionLog("change", "Proyectos archivados"),
)
action.Preview = func(ctx context.Context, ids []int64) (string, error) {
    return fmt.Sprintf("%d proyectos se archivarían", len(ids)), nil
}

admin.Register[Project](admin.Options{Actions: []admin.Action{action}})
```

El dry-run ejecuta solo `Preview`, nunca `Run` ni el historial. Cada cambio guarda un snapshot; la página de historial por objeto permite revertir altas, cambios y borrados con comprobación de permisos. El historial global filtra por app, modelo, actor, acción y texto.

## 4. Formularios, fieldsets e inlines anidadas

```go
comentarios := admin.TabularInlineFor[Comentario]("Nota", "Texto")
notas := admin.TabularInlineFor[Nota]("Item", "Titulo", "Cuerpo")
notas.Nested = []admin.Inline{comentarios}

admin.Register[Item](admin.Options{
    Fieldsets: []admin.Fieldset{
        {Name: "General", Classes: "wide extrapretty", Fields: []admin.Field{{Name: "Nombre"}}},
        {Name: "Detalles", Classes: "tab", Fields: []admin.Field{{Name: "Activo"}}},
        {Name: "Auditoría", Classes: "tab collapse", Fields: []admin.Field{{Name: "Creado"}}},
    },
    Inlines: []admin.Inline{notas},
    ShowSave: boolPtr(true), ShowSaveAndContinue: boolPtr(true),
    ShowSaveAndAddAnother: boolPtr(true), ShowDelete: boolPtr(true), ShowClose: boolPtr(true),
})
```

Las inlines hijas se renderizan dentro de cada fila padre, se validan y se guardan en la misma transacción atómica. `ShowSave*`, `ShowDelete` y `ShowClose` permiten ocultar botones; `_continue` y `_addanother` controlan las redirecciones. Las pestañas son accesibles (roles ARIA y teclado) y funcionan sin JavaScript mostrando todos los paneles.

## 5. Sitios independientes, tema y permisos

```go
site := admin.NewSite("Acme")
site.BasePath = "/acme-admin/"
site.Language = "es"
site.Direction = "ltr"
site.Theme = admin.Theme{Accent: "#0b6bcb", Header: "#101828", HeaderText: "#ffffff"}
site.Logo = "/static/logo.svg"
site.Favicon = "/static/favicon.ico"
admin.RegisterOn[Project](site, admin.Options{ListDisplay: []string{"Name"}})
root := foundry.Patterns(foundry.Include("acme-admin/", site.URLs()))
```

Cada ruta comprueba los permisos `view`, `add`, `change` y `delete`; los hooks `Has*Permission` permiten permisos por objeto y `SensitiveFields` enmascara secretos en listas, valores de solo lectura, historial y snapshots. El admin incluye skip link, landmarks, etiquetas ARIA, foco visible y contraste.

Puedes sustituir el layout con `site.PageTemplate` (fuente Go/Django) o `site.Templates` cargando `admin/page.html`; el contexto incluye `Title`, `SiteTitle`, `Content`, `Sidebar`, `Breadcrumbs`, `Messages`, `CSS`, `JS`, `User`, `Prefix`, `Site` y `Request`. Añade rutas propias con `site.AddRoute("reports/", handler, "reports")` y protégelas con `site.RequireStaff(handler)`. Para modelos con `contenttypes.GenericForeignKey` hay inlines editables `admin.GenericInlineFor[T]`, `GenericTabularInlineFor` y `GenericStackedInlineFor`.

El panel y la barra lateral solo muestran los modelos sobre los que el usuario tiene algún permiso; el botón **Add** y las acciones masivas aparecen solo si están permitidos. `HasModulePermission` devolviendo `false` oculta además el modelo de ambos. `user.AllPermissions(ctx)` devuelve los codenames del usuario.

## 6. Más ejemplos: permisos por objeto y acción personalizada

```go title="blog/admin.go"
admin.Register[Post](admin.Options{
    VerboseName:       "Publicación",
    VerboseNamePlural: "Publicaciones",
    ListDisplay:  []string{"Title", "Slug", "Published", "Created"},
    ListFilter:   []string{"Published", "Created"},
    SearchFields: []string{"Title", "Body", "^Slug"},
    Ordering:     []string{"-Created"},
    Actions: []admin.Action{{
        Name:  "publicar",
        Label: "Publicar seleccionados",
        Run: func(ctx context.Context, ids []int64) error {
            _, err := foundry.Objects[Post]().Filter("ID__in", ids).Update(ctx, "Published", true)
            return err
        },
    }},
    HasChangePermission: func(ctx context.Context, user *auth.User, object any) bool {
        post, ok := object.(*Post)
        return ok && (user.IsSuperuser || post.CreatedAtOwner(user))
    },
})
```

!!! tip "Rutas de admin"
    El panel queda en `/admin/` y el login en `/admin/login/` (o `/accounts/login/?next=/admin/`). Todas las mutaciones están protegidas por CSRF; si añades formularios de subida, usa `enctype="multipart/form-data"` y el token CSRF se leerá también en cuerpos multipart.

### Comprobar el admin

```bash title="Terminal"
go run . migrate
go run . createsuperuser --username admin --email admin@example.com --password admin
go run . runserver
# Abre http://127.0.0.1:8000/admin/
```

