---
description: Registers models and extracts the changelist, actions, history with revert, nested inlines, tabbed fieldsets, and standalone sites.
---

# Administration interface

> Registers models and extracts the changelist, actions, history with revert, nested inlines, tabbed fieldsets, and standalone sites.

!!! abstract "Files that you are going to create or modify"
    - `blog/admin.go` — registers `Post` with `admin.Register[Post](admin.Options{...})`.
    - `blog/apps.go` — app registration for checks and permissions.
    - `urls.go` — mounts `foundry.Include("admin/", admin.URLs())`.
    - `main.go` — configures the template engine used by the admin.
    - `migrations/` — includes the history table when running `installadmin` or migrations.

## 1. Install and register

```go
if err := admin.Install(ctx, connection); err != nil { log.Fatal(err) }
root := foundry.Patterns(foundry.Include("admin/", admin.URLs()))

admin.Register[Post](admin.Options{
    VerboseName:  "Publicaciones",
    ListDisplay:  []string{"Title", "Author", "Published", "Created"},
    ListFilter:   []string{"Published", "Created", "Author"},
    SearchFields: []string{"Title", "Body", "^Slug", "=ID"},
    Ordering:     []string{"-Created"},
    ListPerPage:  50,
})
```

The record validates fields and relationships at startup. The `go run . check` command runs more than 80 `admin.E*` checks and detects problematic configurations.

## 2. Changelist: filters, sorting, and calculated columns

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

Filters for Boolean fields, choices, relationships and dates generate typed selects; the rest use appropriate inputs or different values. Custom filters can use a field/lookup or a `TypedHooks.ApplyFilter` typed hook. The search supports the prefixes `=` exact, `^` starts with and `@` contains; the order is controlled with `?o=columna` and the selection displays an accessible counter.

## 3. Actions and history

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

The dry run only executes `Preview`, never `Run` or the history. Each change saves a snapshot; the history page by object allows you to revert additions, changes and deletions with permission checks. The global history filters by app, model, actor, action and text.

## 4. Forms, fieldsets, and nested inlines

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

The child inlines are rendered within each parent row, validated, and saved in the same atomic transaction. `ShowSave*`, `ShowDelete` and `ShowClose` allow buttons to be hidden; `_continue` and `_addanother` control redirects. The tabs are accessible (ARIA roles and keyboard) and work without JavaScript, displaying all the panels.

## 5. Independent sites, theme, and permissions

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

Each path checks the `view`, `add`, `change` and `delete` permissions; the `Has*Permission` hooks allow permissions by object, and `SensitiveFields` masks secrets in lists, read-only values, history and snapshots. The admin includes skip links, landmarks, ARIA labels, visible focus and contrast.

## 6. More examples: Permissions by object and custom action

```go title="blog/admin.go"
admin.Register[Post](admin.Options{
    VerboseName:  "Publicaciones",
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

!!! tip "Admin paths"
    The dashboard is at `/admin/` and the login is at `/admin/login/` (or `/accounts/login/?next=/admin/`). All mutations are protected by CSRF; if you add upload forms, use `enctype="multipart/form-data"` and the CSRF token will also be read in multipart bodies.

### Check the admin

```bash title="Terminal"
go run . installadmin
go run . createsuperuser --username admin --email admin@example.com --password admin
go run . runserver
# Abre http://127.0.0.1:8000/admin/
```

