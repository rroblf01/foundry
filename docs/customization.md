# Customization guide

This guide covers the supported extension points: admin chrome, forms and
widgets, per-field hooks, checks and templates. The public API follows Go's
usual compatibility rules; see `docs/migration_1.x_to_2.0.md` for the 2.0
freeze policy.

## 1. Sites and chrome

`admin.NewSite(title)` creates an isolated registry. Each site has its own
`BasePath`, `Namespace`, ordering, labels, CSS/JS, theme and login URLs.

```go
site := admin.NewSite("Acme")
site.BasePath = "/acme-admin/"
site.Namespace = "acme"
site.Header = "Acme operations"
site.IndexTitle = "Acme dashboard"
site.Language = "es"
site.Direction = "ltr"
site.Theme = admin.Theme{Accent: "#0b6bcb", Danger: "#b42318"}
site.Logo = "/static/acme.svg"
site.Favicon = "/static/acme.ico"
site.CSS = `:root{--admin-accent:#0b6bcb}`
site.JS = `console.log("acme admin")`
site.Labels = map[string]string{"History": "Historial"}
```

Register into a site with `admin.RegisterOn[T](site, options)`. Mount
`site.URLs()` at `site.Prefix()`.

### Page templates, routes and generic inlines

Replace the built-in chrome with a Go template source:

```go
site.PageTemplate = `<html><body><nav>{{ Header }}</nav><main>{{ Content }}</main></body></html>`
// Or load admin/page.html from a template engine; a missing file falls back to
// the built-in layout.
site.Templates = templates.New("templates")
```

The template context includes `Title`, `SiteTitle`, `Content`, `Sidebar`,
`Breadcrumbs`, `Messages`, `CSS`, `JS`, `User`, `Prefix`, `Site` and `Request`;
HTML fragments are safe values. Add custom admin pages relative to the site
root with `site.AddRoute("reports/", handler, "reports")`; handlers run with the
site bound in the request context and can be wrapped with
`site.RequireStaff(handler)`. Editable generic inlines are available with
`admin.GenericInlineFor[Comment]("ContentType", "ObjectID", "Body")` (plus
`GenericTabularInlineFor`/`GenericStackedInlineFor`) for models embedding
`contenttypes.GenericForeignKey`.

## 2. Field overrides

`FieldOverrides` keys can be a schema field type (`"TextField"`) or a Go field
name. They customise attributes or replace the widget:

```go
admin.Register[Article](admin.Options{
    FieldOverrides: map[string]admin.FieldOverride{
        "Body": {
            Attrs: map[string]string{
                "rows":        "14",
                "placeholder": "Write the article body",
                "class":       "prose",
            },
        },
        "Status": {
            Widget: func(ctx context.Context, values []string, name, id string) string {
                return renderStatusPicker(values, name, id)
            },
        },
    },
})
```

Attributes are validated by the admin checks (`on*` handlers, `javascript:`,
`srcdoc`, invalid ARIA, unsafe `tabindex`, and so on). The mask for
`SensitiveFields` is applied before any `DisplayFuncs` output.

## 3. Forms and formfields

Use `Form` or `GetForm` to replace the generated `ModelForm`. Use the admin-wide
or per-inline `FormfieldFor*` hooks for smaller changes:

```go
admin.Register[Article](admin.Options{
    FormfieldForDbField: func(ctx context.Context, object any, field orm.SchemaField, formField *forms.Field) {
        if field.Name == "Title" {
            formField.Attrs = map[string]string{"autofocus": "autofocus"}
        }
    },
    FormfieldForForeignKey: func(ctx context.Context, object any, field orm.SchemaField, formField *forms.Field) {
        formField.Attrs = map[string]string{"class": "relation"}
    },
})
```

`Fieldsets` supports classes such as `collapse` (rendered with `<details>`),
`wide`/`extrapretty` layout styles and `tab` (accessible tab groups with
keyboard navigation). `ReadOnlyFields`, `Fields`, `Exclude`, `SaveAs`,
`SaveOnTop`, `ShowSave*`, `ShowDelete`, `ShowClose`, `SplitDateTimeFields` and
`PrepopulatedFields` cover the common layout cases. Editable inlines can nest
child inlines through `Inline.Nested`.

For dynamic forms, `GetFields`, `GetFieldsets`, `GetForm`,
`GetInlineInstances` and `GetFormsets` receive the current object (nil on add
pages).

## 4. Widgets

Built-in widgets cover text, textarea, checkbox, select, radio, date, time,
datetime, duration, IP, file/image, model choice, filtered multi-select,
raw-id and autocomplete. `forms.Time` and `forms.SplitDateTime` are standalone
fields usable outside the admin.

For custom HTML, set `Field.Widget`. It receives the rendering context, the
submitted/initial values, and the HTML name/id. Return escaped HTML; the admin
does not sanitize custom widget output.

## 5. Checks

The check registry is extensible:

```go
checks.Register([]string{"acme"}, func(ctx context.Context, settings *conf.Settings) []checks.Check {
    return []checks.Check{{
        ID:      "acme.W001",
        Level:   checks.Warning,
        Message: "ACME_API_KEY is not set",
    }}
})
```

Keep IDs stable, give every check an actionable message and add a test that
triggers it. Admin checks are catalogued in `docs/admin_checks.md`.

## 6. Templates and static files

Foundry's template engine supports inheritance, blocks, tags and filters, with
app directories via `Templates: []foundry.TemplateDir{{Dir: "templates", AppDirs: true}}`.
Static files are served by the development server and collected with:

```sh
go run . collectstatic
```

Production should serve `StaticRoot` from the reverse proxy or a CDN.

## 7. Messages, logging and hooks

- `MessageUser` overrides success notifications.
- `ResponseAdd/Change/Delete` override redirects.
- `ChangeMessage` builds the history message (and receives masked values).
- `LogAddition/LogChange/LogDeletion` replace history recording.
- `ViewOnSite` adds a public link to the change page.
- `GetQueryset`/`GetSearchResults` live in `TypedHooks[T]`.

Hooks must be safe for concurrent requests and should not mutate shared
options.

## 8. Theming recipes

- **Corporate palette:** set `Theme` only; leave `CSS` for structural tweaks.
- **RTL language:** set `Direction="rtl"` and `Language`; the built-in RTL
  rules cover header margins, table alignment, labels and the skip link.
- **High contrast:** override `Background`, `Foreground`, `Card`, `Border` and
  `Accent`; test with the axe suite in `tools/a11y`.
- **Brand assets:** point `Logo` and `Favicon` at static URLs; the logo is
  decorative (`alt=""`) because the site header text remains accessible.

## 9. Testing customizations

- Structural accessibility: `contrib/admin/accessibility_test.go` patterns.
- Browser accessibility: extend `tools/a11y/tests/admin.spec.js`.
- Golden HTML: `UPDATE_GOLDEN=1 go test ./contrib/admin -run TestAdminHTMLGolden`.
- Checks: table-driven tests that assert the ID and message.
- Permissions: negative tests for every custom action, inline and hook.
