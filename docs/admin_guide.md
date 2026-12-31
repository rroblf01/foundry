# Admin guide

Foundry's admin is a Django-style administrative interface built from your
registered models. This guide covers registration, the daily workflows and the
extension points. API details live in the Go documentation; the admin check
catalog is in `docs/admin_checks.md`.

## 1. Install and mount

Create the history table once (normally through a migration) and mount the
site in your root URL configuration:

```go
if err := admin.Install(ctx, connection); err != nil {
    log.Fatal(err)
}
root := foundry.Patterns(foundry.Include("admin/", admin.URLs()))
```

`admin.URLs()` uses `DefaultSite`. For independent sites use
`site.URLs()` and mount it at `site.Prefix()`.

Create the first login with:

```sh
go run . createsuperuser --username admin --email admin@example.com --password change-me
```

### Users and groups

```go
if err := admin.RegisterAuth(); err != nil { log.Fatal(err) }
```

This adds `auth.User` and `auth.Group` to the admin, as `django.contrib.auth`
does (`RegisterAuthOn` targets another site). Password hashes are never shown:
the add form asks for the password twice and the change form can set a new one.
Only superusers can edit staff and superuser flags, groups and permissions.
Projects created with `startproject` call it from `urls.go`.

The header links to **View site** (`AdminSite.SiteURL`, `/` by default, `"-"`
to hide it), the history, **Change password** (`/admin/password_change/`) and
**Log out**.

## 2. Register a model

```go
admin.Register[Post](admin.Options{
    VerboseName:       "Post",
    VerboseNamePlural: "Posts", // the default: VerboseName + "s"
    ListDisplay:  []string{"Title", "Slug", "Published", "Created"},
    ListFilter:   []string{"Published"},
    SearchFields: []string{"Title", "Body", "^Slug", "=ID"},
    Ordering:     []string{"-Created"},
    ListPerPage:  50,
})
```

`VerboseName` and `VerboseNamePlural` default to the model's `Meta()` values and
then to the type name, as in Django. Lists and navigation use the plural;
history entries and success messages use the object's `String()` method.

Registering validates field names and relation types. Invalid options fail at
startup; the `check` command also reports configuration problems.

### ModelAdmin methods

`RegisterWith` takes typed hooks, the counterparts of the methods you would
write on a Django `ModelAdmin`:

```go
admin.RegisterWith(admin.DefaultSite, admin.Options{
    ListDisplay: []string{"Title", "Summary"},
}, admin.TypedHooks[Post]{
    // list_display callables receive the object.
    Columns: map[string]func(context.Context, *Post) string{
        "Summary": func(_ context.Context, p *Post) string { return p.Excerpt() },
    },
    // save_model: runs before validation; change is false on add.
    BeforeSave: func(ctx context.Context, p *Post, change bool) error {
        if !change {
            return p.Author.Set(admin.RequestUser(ctx))
        }
        return nil
    },
})
```

`AfterSave` and `BeforeDelete` (`delete_model`/`delete_queryset`) complete the
set. Returning an `*errs.ValidationError` from `BeforeSave` shows it on the form.
The save hooks apply to the standard forms, not to `Options.Form`/`GetForm`.
Changelist filters, search, ordering and page are preserved after editing.

### Deleting

As in Django, the confirmation page (and "Delete selected") lists what a
`CASCADE` will remove, and refuses to delete objects referenced through
`PROTECT` or `RESTRICT`.

### Changelist

- `ListDisplay` selects and orders columns.
- `ListDisplayLinks` marks columns that link to the change form.
- `ListFilter` renders typed filters: booleans, choices, relations, date
  ranges (`today`, `past7`, `month`, `year`) and distinct all-values selects.
  Long-text and structured fields fall back to a text input. Invalid filter
  values return `400`.
- `CustomFilters` adds named filters with a `Field` and optional ORM `Lookup`,
  dynamic `Choices`, an explicit `Input` (`select`, `text`, `date`, `number`)
  and a `Title`. Filters without a `Field` are handled by
  `TypedHooks.ApplyFilter` registered through `RegisterWith`:

```go
custom := admin.Filter{
    Name: "min_score", Title: "Minimum score",
    Field: "Score", Lookup: "gte", Input: "number",
}
bucket := admin.Filter{
    Name: "bucket", Title: "Score bucket",
    Choices: func(ctx context.Context) ([]admin.FilterChoice, error) {
        return []admin.FilterChoice{{Value: "low", Label: "Low"}}, nil
    },
}
admin.RegisterWith[Project](admin.DefaultSite, admin.Options{
    ListFilter:    []string{"Published", "Created"},
    CustomFilters: []admin.Filter{custom, bucket},
}, admin.TypedHooks[Project]{
    ApplyFilter: func(ctx context.Context, qs *orm.QuerySet[Project], name, value string) (*orm.QuerySet[Project], error) {
        if name == "bucket" {
            return qs.Filter("Score__lt", 25), nil
        }
        return nil, nil // fall back to Field/Lookup
    },
})
```

- `SearchFields` supports `=` exact, `^` prefix, `@` full-text-style contains
  and `field__lookup` paths.
- Sidebar filters render accessible selects that auto-apply on change (with the
  **Apply** button as the no-JavaScript fallback). An active search/filter set
  adds **Clear filters**, preserving ordering.
- Autocomplete fields (`AutocompleteFields`) render a combobox with
  debounced search, keyboard navigation (arrows, Enter, Escape, Tab),
  `aria-expanded`/`aria-activedescendant`, a live status region and
  remove buttons with accessible labels. The standard hidden inputs keep
  form submission and validation unchanged.
- `SearchHelpText` is shown under the search box.
- `ShowFacets` shows how many objects each filter choice would list, honouring
  the search, date hierarchy and other filters. The default,
  `admin.FacetsAllow`, offers a **Show counts** link; `admin.FacetsAlways` and
  `admin.FacetsNever` force it on or off. Each choice costs one `COUNT` query.
- `Ordering` sets the default order; column headers sort within the current
  query. `DisplayOrderFields` maps a virtual `DisplayFuncs` column to the model
  field used when that column is sorted (for example `{"Upper": "Name"}`).
- `ListPerPage`, `ListMaxShowAll` and `ShowFullResultCount` control
  pagination and counting.
- `EmptyValueDisplay` replaces the default `-` for empty values.
- Foreign key columns show the related object's `String()`, loaded with one query
  per relation. `ListSelectRelated` adds relations to the list query.
- `DateHierarchy` enables year/month/day navigation.

### Change form

- `Fields` or `Fieldsets` select and group fields. Fieldset classes support
  `collapse`, `wide`, `extrapretty` and `tab`; contiguous `tab` fieldsets render
  an accessible tab strip with keyboard navigation and progressive enhancement.
- `ShowSave`, `ShowSaveAndContinue`, `ShowSaveAndAddAnother`, `ShowDelete` and
  `ShowClose` are `*bool` options (default true) that toggle the form and delete
  controls. `_continue` saves and reopens the change form; `_addanother` saves
  and returns to the add form.
- `Exclude` removes fields.
- Add forms are prefilled from the query string (`add/?Title=x&Tags=1,2`, Go
  field names) and from `GetInitial(ctx)`; the query string wins.
- `ReadOnlyFields` renders values as text.
- `PrepopulatedFields` fills slugs from other fields without JavaScript
  dependencies.
- `RawIdFields`, `AutocompleteFields`, `FilterHorizontal`, `FilterVertical` and
  `RadioFields` choose relationship widgets.
- `GET /admin/autocomplete/` returns JSON (`results` + `pagination.more`) and
  enforces `view` permission on the related model, a registered target admin
  and the `AutocompleteFields` allow-list.
- `SaveAs`, `SaveOnTop`, `SplitDateTimeFields` and `SensitiveFields` customise
  saving, layout and masking.

## 3. Permissions

Every route checks the `view`, `add`, `change` and `delete` codenames. The
`HasViewPermission`, `HasAddPermission`, `HasChangePermission` and
`HasDeletePermission` hooks can replace the default check per object;
superusers bypass hooks.

```go
admin.Register[Project](admin.Options{
    HasChangePermission: func(ctx context.Context, user *auth.User, object any) bool {
        return canEditProject(ctx, user, object)
    },
})
```

Actions can declare their own `Permission`. Inline permissions are checked
both when rendering and when saving.

The dashboard and sidebar list only the models the user has some permission
on; the **Add** button and bulk actions appear only when allowed.
`HasModulePermission` returning `false` additionally hides a model from both.
`user.AllPermissions(ctx)` returns the codenames a user holds.

## 4. Dynamic hooks

The following hooks run on every request and fall back to the static options
when nil:

```go
GetListDisplay    func(ctx context.Context) []string
GetListFilter     func(ctx context.Context) []string
GetCustomFilters  func(ctx context.Context) []admin.Filter
GetSearchFields   func(ctx context.Context) []string
GetOrdering       func(ctx context.Context) []string
GetReadonlyFields func(ctx context.Context) []string
GetActions        func(ctx context.Context) []admin.Action
GetAction         func(ctx context.Context, name string) (admin.Action, bool)
```

`GetCustomFilters` returning nil falls back to `CustomFilters`. `GetActions`
returning nil falls back to `Actions`; a non-nil empty slice hides actions.
`GetAction` is consulted first when looking up an action and can add or
override actions for confirmation, dry runs, logging and execution.

Use them to vary columns by tenant, role or feature flag. Dynamic read-only
fields are removed from the generated form and rendered as text.

Typed queryset hooks are registered with `RegisterWith`:

```go
admin.RegisterWith[Project](admin.DefaultSite, options, admin.TypedHooks[Project]{
    GetQueryset: func(ctx context.Context, qs *orm.QuerySet[Project]) *orm.QuerySet[Project] {
        return qs.Filter("Tenant__Slug", tenantFrom(ctx))
    },
    GetSearchResults: func(ctx context.Context, qs *orm.QuerySet[Project], term string) *orm.QuerySet[Project] {
        return qs.Filter("Name__icontains", term)
    },
})
```

## 5. Inlines

```go
inline := admin.TabularInlineFor[Task]("Project", "Title", "Done")
inline.Extra = 1
inline.MinNum = 0
inline.MaxNum = 20
inline.CanDelete = true
inline.CanDeleteExtra = false
inline.GetExtra = func(ctx context.Context) int { return 2 }
inline.GetMinNum = func(ctx context.Context) int { return 1 }
inline.GetMaxNum = func(ctx context.Context) int { return 10 }
admin.InlineQueryset(&inline, "Project", func(ctx context.Context, qs *orm.QuerySet[Task]) *orm.QuerySet[Task] {
    return qs.Filter("Archived", false)
})
inline.FormfieldForDbField = func(ctx context.Context, object any, field orm.SchemaField, formField *forms.Field) {
    formField.Attrs = map[string]string{"placeholder": field.VerboseName}
}
inline.Bind() // required only when the inline is mutated after construction
```

`CanDeleteExtra = false` hides the delete checkbox on new rows and ignores
submitted deletes for them. `CustomInline` remains available for fully custom
rendering and saving.

Nested inlines are a Foundry extension: assign editable child inlines to
`Inline.Nested`. Each child formset is rendered inside its parent row, prefixed
with the parent row index, and saved recursively after the parent row is
saved; nested validation errors roll back the whole transaction.

```go
comments := admin.TabularInlineFor[Comment]("Note", "Body")
notes := admin.TabularInlineFor[Note]("Item", "Body")
notes.Nested = []admin.Inline{comments}
```

The nested child must be built with `EditableInlineFor`/`TabularInlineFor`/
`StackedInlineFor`, and its parent foreign key must point to the parent inline
model.

## 6. Actions

```go
action := admin.ActionFunc("archive", "Archive selected",
    func(ctx context.Context, ids []int64) error { return archiveProjects(ctx, ids) },
    admin.ActionPermission("change_project"),
    admin.ActionRequiresConfirmation(),
    admin.ActionBatchSize(100),
    admin.ActionLog("change", "Archived projects"),
)
action.Preview = func(ctx context.Context, ids []int64) (string, error) {
    return fmt.Sprintf("%d projects would be archived", len(ids)), nil
}
```

A preview enables the **Dry run** button. Dry runs call `Preview` only: they
never execute `Run` and never write history. Use `Action.Preview` for counts,
sample rows and warnings.

The changelist renders a live `.action-counter` (`0 of N selected`) next to
the action controls. The dependency-free script updates it as rows are checked
or the select-all toggle changes, and keeps the select-all checkbox
indeterminate until every visible row is selected.

## 7. History and revert

Every add/change/delete records a `LogEntry`. Entries created with snapshots
show a **Revert** button on the per-object history page:

- `add` → deletes the object.
- `change` → restores the previous values.
- `delete` → recreates the row with its original primary key.

Sensitive fields are omitted from snapshots and masked in messages, so revert
leaves their current values untouched. Reverting is a POST with CSRF and the
matching permission (`delete` for add, `add` for delete, `change` for change).

## 8. Sensitive fields

```go
admin.Register[UserProfile](admin.Options{
    SensitiveFields: []string{"APIKey", "SSN"},
})
```

The mask is applied to changelist cells, related labels, autocomplete results,
read-only values, history messages and snapshots. `DisplayFuncs` cannot bypass
the mask.

## 9. Theming and RTL

```go
site := admin.NewSite("Acme")
site.BasePath = "/acme-admin/"
site.Language = "ar"
site.Direction = "rtl"
site.Logo = "/static/logo.svg"
site.Favicon = "/static/favicon.ico"
site.Theme = admin.Theme{
    Accent: "#0b6bcb",
    Header: "#101828",
    HeaderText: "#ffffff",
}
site.CSS = ".dashboard-extra{outline:1px solid var(--admin-border)}"
```

Theme values override the default CSS variables; `site.CSS` and `site.JS` are
injected last so project styles win. Invalid `Direction` values are rendered
as given but only `rtl` changes the layout rules.

## 10. Checks

Run all checks, including admin validation:

```sh
go run . check
```

`docs/admin_checks.md` lists every `admin.E*` check. `docs/admin_parity.md`
maps the family against Django 5.2. Checks run at registration for structural
errors and through the `check` command for project-level configuration.

## 11. CSV import and export

`contrib/admin` includes generic CSV helpers for bulk data exchange. Export
uses snake_case headers, writes foreign keys as IDs and M2M relations as
`|`-separated keys:

```go
handler := admin.ExportCSVHandler[Post]("posts.csv", nil)
```

`ExportCSV(ctx, w, models)` is available when the models are already loaded.
Import validates each row through `forms.ModelForm`, so choices, relations,
validators and unique checks follow the model definition:

```go
result, err := admin.ImportCSV[Post](ctx, reader, admin.ImportOptions{
    Update:      true,  // load rows by id when the CSV has an id column
    DryRun:      true,  // validate without writing
    StopOnError: false, // otherwise collect per-row errors
})
```

`ImportCSVHandler[T](options)` accepts a multipart `file` field or a
`text/csv` request body and returns the `ImportResult` as JSON (`created`,
`updated`, `skipped`, `errors`). Wrap either handler with your own permission
checks before mounting it; they do not bypass admin permissions. Imports are
row-by-row: each valid row is saved even if another row fails unless
`StopOnError` is set or the caller wraps the call in an ORM transaction.
