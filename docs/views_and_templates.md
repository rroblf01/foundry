# Views and templates guide

This guide covers generic CRUD views, pagination, static files, context
processors, custom template tags/filters and fragment caching.

## Model relations

Templates follow foreign keys and many-to-many fields as in Django. `{{ post.Author }}` writes the related object.

```html
{{ post.Author.Name }}
{% for tag in post.Tags.All %}{{ tag.Name }}{% empty %}-{% endfor %}
{{ post.Tags.Count }}
```

Load them with `SelectRelated` and `PrefetchRelated` to avoid one query per row.

Reverse relations work under Django's names: `{% for book in author.book_set.all %}` and `{{ author.book_set.count }}`. A `related_name` replaces `book_set`, and the other side of a one-to-one relation is the bare model name.

## 1. Generic views

`views.CreateView`, `UpdateView` and `DeleteView` wrap a generated
`forms.ModelForm[T]` and the ORM. Each option returns the redirect target:

```go
var PostCreate = views.CreateView(views.CreateViewOptions[Post]{
    Template: "posts/form.html",
    Form:     func() (*forms.ModelForm[Post], error) { return forms.NewModelForm[Post]() },
    SuccessURL: func(r *web.Request, post *Post) string {
        return fmt.Sprintf("/posts/%d/", post.ID)
    },
})

var PostUpdate = views.UpdateView(views.UpdateViewOptions[Post]{
    Template: "posts/form.html",
    Fetch: func(r *web.Request) (*Post, error) {
        return orm.Objects[Post]().Get(r.Context(), "ID", r.ParamIntDefault("id", 0))
    },
    Form:       func() (*forms.ModelForm[Post], error) { return forms.NewModelForm[Post]() },
    SuccessURL: func(r *web.Request, post *Post) string { return "/posts/" },
})

var PostDelete = views.DeleteView(views.DeleteViewOptions[Post]{
    Template:   "posts/confirm_delete.html",
    Fetch:      fetchPost,
    SuccessURL: func(r *web.Request, post *Post) string { return "/posts/" },
})
```

`GET` renders the form (or the delete confirmation); `POST` validates, saves
or deletes, and redirects. Invalid submissions re-render with HTTP 200 and the
form errors. The templates receive `form` and, for update/delete, `object`.

Use `views.FormView` for forms that are not tied to a model:

```go
var Contact = views.FormView(views.FormViewOptions{
    Template: "contact.html",
    Form:     func() *forms.Form { return forms.New(forms.Email("Email", forms.Required())) },
    OnValid: func(ctx context.Context, form *forms.Form) error {
        return email.Send(ctx, &email.Message{
            To:      []string{"team@example.com"},
            Subject: "Contact",
            Text:    form.CleanedData()["Email"].(string),
        })
    },
    SuccessURL: func(*web.Request) string { return "/thanks/" },
})
```

Render generated HTML with `|safe`: `{{ form.AsDiv|safe }}`. `AsP`, `AsUl`,
`AsTable`, single-field helpers, `NonFieldErrors` and `form.BoundFields` support
custom templates.

`views.CRUD[T]` composes list/detail/create/update/delete routes from
`CRUDOptions[T]` (`Namespace`, `Queryset`, `Fetch`, `LookupField`,
`LookupParam`, `LookupConverter`, `PerPage`, `SearchFields`, `Templates`,
`Form`, `SuccessURL`, `Context`) and exposes named routes
`<namespace>:list|detail|create|update|delete`. Use
`views.DefaultCRUDTemplates(namespace)` for accessible starter templates or
generate them with `foundry startapp <app> --crud`.

### Redirect and date-based views

```go
var OldPost = views.RedirectView(views.RedirectViewOptions{
    Target:    func(r *web.Request) string { return "/posts/" + r.Param("slug") + "/" },
    Permanent: true,
})

var Archive = views.ArchiveIndexView(views.ArchiveIndexViewOptions[Post]{
    DateViewOptions: views.DateViewOptions[Post]{
        Template:  "posts/archive.html",
        Queryset:  func(r *web.Request) *orm.QuerySet[Post] { return orm.Objects[Post]() },
        DateField: "Published",
    },
})
```

- `ArchiveIndexView` exposes `date_list` (years) and `latest`.
- `YearArchiveView` exposes `year`, `date_list` (months) and `object_list`.
- `MonthArchiveView` exposes `year`, `month`, `date_list` (days) and `object_list`.
- `DayArchiveView` and `TodayArchiveView` expose `year`, `month`, `day`,
  `object_list` (and `today`).
- `DateDetailView` combines the date filters with `LookupField`/`LookupParam`
  (`ID`/`id` by default) and exposes `object`.
- `AllowEmpty` controls 404 on empty archives; `AllowFuture` controls whether
  future dates are included. Invalid dates return 400.

`date_list` entries are `views.DateValue` values with numeric `Year`, `Month`
and `Day` fields plus `Time`, so templates can render `{{ d.Month }}` as a
number.

### Forms: fields and templates

Besides `Char`, `Email`, `Integer`, `Date`, `ChoiceField`, model choices and
files there are `URL`, `Slug`, `UUID`, `Decimal(name, maxDigits, places)`,
`JSON`, `MultipleChoiceField` and `Hidden`. Widgets are chosen with
`HiddenInput()`, `Textarea()`, `PasswordInput()`, `RadioSelect()` and
`CheckboxSelectMultiple()`; `MinValue`/`MaxValue` bound numbers. A `Clean` hook
may return an `*errs.ValidationError` to attach messages to fields.

The `validators` package has Django's validators (`Email`, `URL`, `Slug`,
`UUID`, `Regex`, `MinValue`, `MaxLength`, `Decimal`, `FileExtension`, ...),
usable in `forms.Validators(...)` and in a model's `Meta.Validators`.

In templates forms need no `|safe`:

```django
{{ form }} {{ form.as_p }} {{ form.media }}
{% for field in form %}{{ field.label_tag }}{{ field }}{{ field.help_text }}{% endfor %}
{{ form.email.label_tag }}{{ form.email }}
```

## 2. Pagination

```go
var PostList = views.PaginatedListView("posts/list.html", func(r *web.Request) *orm.QuerySet[Post] {
    return orm.Objects[Post]().OrderBy("-Created")
}, 20)
```

The template receives:

- `object_list`: the current page rows.
- `page_obj`: `Number`, `StartIndex`, `EndIndex`, `HasNext`, `HasPrev`,
  `NextPageNumber`, `PreviousPageNumber` and `Items`.
- `paginator`: `Count`, `PerPage`, `NumPages` and `PageRange`.
- `is_paginated`.

`?page=N` selects the page (1-based). Out-of-range pages return 404. Use
`views.NewPaginator`/`PaginateSlice` directly for custom handlers.

## 3. Static files

```html
<link rel="stylesheet" href="{% static "css/app.css" %}">
```

Set `templates.Engine.StaticURL` (normally from `Settings.StaticURL`). It
defaults to `/static/`.

## 4. Context processors

```go
engine.ContextProcessors = []templates.ContextProcessor{
    func(r *http.Request) templates.D {
        user, _ := auth.CurrentUser(&web.Request{Request: r})
        return templates.D{"current_user": user}
    },
}
```

Processors run for every `views.Render` call. Explicit view data wins when
keys collide.

## 5. Custom tags and filters

Libraries group tags/filters and are imported with a real `{% load %}`:

```go
engine.RegisterLibrary("posts", templates.Library{
    Tags: map[string]templates.TagFunc{"badge": badgeTag},
    Filters: map[string]templates.FilterFunc{"shout": shoutFilter},
})
```

```html
{% load posts %}
{% load badge shout from posts %}
{% badge "new" %} {{ title|shout }}
```

Unknown libraries or members fail at parse time. Loaded tags/filters are scoped
to the template that loaded them.

Register before parsing templates:

```go
engine.RegisterTag("badge", func(args []any, data templates.D) (any, error) {
    label := fmt.Sprint(args[0])
    return templates.SafeString(`<span class="badge">` + html.EscapeString(label) + `</span>`), nil
})

engine.RegisterFilter("shout", func(value any, args []any) (any, error) {
    return strings.ToUpper(fmt.Sprint(value)) + "!", nil
})
```

```html
{% badge "new" %} {{ title|shout }}
```

Tag results are HTML-escaped unless wrapped in `templates.SafeString`.
Unknown tags still fail at parse time.

`name=value` arguments reach the function as a final `templates.Kwargs`, and
`{% badge "new" as html %}` stores the result instead of writing it.

### Fragment cache tag

When `Engine.FragmentCache` is configured, `{% cache key timeout [tags...] %}` caches the rendered block output. `key` and `timeout` are expressions: timeout accepts numeric seconds or a duration string such as `"5m"`, and optional tag expressions associate the cached key with tags for invalidation. The tag is disabled when `FragmentCache` is nil.

```go
engine := templates.New("templates")
engine.FragmentCache = cache.NewLocMemCache("")
// Or a tiered cache with bounded L1 and Redis L2 + invalidation:
redisClient, _ := redis.NewClient(redis.Options{Addr: "127.0.0.1:6379"})
tiered := cache.NewTieredCache(
    cache.NewLocMemCache(""), cache.NewRedisCache("127.0.0.1:6379"),
)
tiered.InvalidationClient = redisClient
stopInvalidation, _ := tiered.SubscribeInvalidation(ctx)
defer stopInvalidation()
engine.FragmentCache = tiered
engine.FragmentCachePrefix = "shop" // defaults to "foundry:template"
```

```html
{% cache "product-card:"|add:product.ID 300 "products" "product:"|add:product.ID %}
  <article><h2>{{ product.Title }}</h2><p>{{ product.Price }}</p></article>
{% endcache %}
```

Cached HTML is stored as a string and inserted without double-escaping. Concurrent misses for the same key are coalesced by local singleflight. Invalidate tag groups explicitly:

```go
err := engine.InvalidateFragmentTag(ctx, "products")
```

Tag indexes and keys are namespaced by `FragmentCachePrefix`; using `TieredCache` with `SubscribeInvalidation` propagates key deletions across instances. TTLs must be positive.

## 6. Additional built-in tags and filters

Tags: `{% now "Y" %}`, `{% firstof a b "fallback" %}`, `{% cycle "a" "b" %}`,
`{% cycle ... as name silent %}`, `{% widthratio value max width %}`,
`{% templatetag openblock %}`, `{% ifchanged %}...{% endifchanged %}`,
`{% filter upper %}...{% endfilter %}`, `{% lorem 3 w %}` and
`{% regroup items by Category as groups %}`.

Filters include `addslashes`, `center`, `ljust`/`rjust`, `dictsort`,
`dictsortreversed`, `divisibleby`, `escapejs`, `filesizeformat`, `get_digit`,
`json_script`, `linebreaks`, `linenumbers`, `make_list`, `phone2numeric`,
`pprint`, `safeseq`, `slice`, `slugify`, `stringformat`, `striptags`,
`timesince`, `timeuntil`, `truncatechars_html`, `truncatewords_html`,
`urlize`, `urlizetrunc` and `wordwrap`.

The humanize filters (`intcomma`, `intword`, `ordinal`, `apnumber`,
`naturaltime`, `naturalday`) live in `contrib/humanize`; see
`docs/contrib.md`.

## 7. Admin select-all

Changelists with actions render a header checkbox (`#action-toggle`) and a
dependency-free script that selects or clears every row and shows the
indeterminate state.

## Django-compatible syntax

Attributes may be written as in Django: `{{ post.title }}` and
`{{ page.has_next }}` resolve `Title` and `HasNext`. Filters work inside
`{% if %}` (`{% if posts|length > 2 %}`), maps support `.items`, `.keys` and
`.values` in deterministic key order, `{% for %}` accepts `reversed`, and
`url`, `firstof`, `now`, `widthratio`, `trans` and `static` accept `as name`.
`{% url %}` takes positional arguments only.

## Custom form validation

`CleanField` is Django's `clean_<field>` and `Clean` is `clean()`. Both work on
plain forms and ModelForms; with `CreateView`/`UpdateView`, register them in the
`Form` factory.

```go
form.CleanField("title", func(value any) (any, error) {
    return strings.TrimSpace(value.(string)), nil
})
form.Clean(func(f *forms.Form) error {
    data := f.CleanedData()
    if data["password"] != data["confirm"] {
        return errors.New("The passwords do not match.")
    }
    return nil
})
```

## View decorators and the current user

```go
urls.Path("publish/", auth.StaffMemberRequired(web.RequirePOST(publish)))
```

`web` provides `RequireMethods`, `RequireGET`, `RequirePOST`, `RequireSafe`,
`CacheControl`, `NeverCache`, `VaryOnHeaders` and `VaryOnCookie`; `contrib/auth`
adds `LoginRequired`, `PermissionRequired`, `UserPassesTest` and
`StaffMemberRequired`. Behind the authentication middleware templates receive
`user`: `{% if user.is_authenticated %}{{ user }}{% endif %}`.

`CreateView`, `UpdateView` and `FormView` show an `*errs.ValidationError`
returned while saving as form errors.

Shortcuts: `web.FileResponse(w, r, name, content, asAttachment)` serves a
download with range support, `router.Redirect(w, r, "name", args...)` redirects
by route name, `web.SetSignedCookie` / `r.SignedCookie(name, salt, maxAge)`
sign cookies, and `views.GetListOr404` answers 404 for an empty list.

## Django fields: null booleans, date selects, multi values and formset clean

```go
form := forms.New(
	forms.NullBooleanField("subscribed"), // nil, true or false
	forms.Date("born", forms.SelectDateWidget(1990, 1991), forms.Required()),
	forms.MultiValueField("phone",
		[]*forms.Field{forms.Char("code"), forms.Char("number")},
		func(v []any) (any, error) { return fmt.Sprint(v[0], "-", v[1]), nil },
		forms.Decompress(splitPhone)), // submitted as phone_0, phone_1
	forms.Char("name", forms.Required(), forms.ErrorMessages(map[string]string{"required": "Tell us your name."})),
)

formset.Clean(func(fs *forms.FormSet) error { return errors.New("Titles must be distinct.") })
formset.IsValid()       // false
formset.NonFormErrors() // shown by AsDiv
```

`ModelForm` runs `Meta.Validators` in `IsValid`. The model's `Validate` method needs the object, so its errors are added to the form by `Save`. A `URLField` accepts `example.com` and stores `https://example.com`; a nullable boolean is rendered as a select.

## Django template parity notes

- `{% blocktranslate %}` (alias `blocktrans`) supports `with`, `count` /
  `{% plural %}`, `trimmed` and `asvar`; message ids use `%(name)s`
  placeholders, and `context`. Translations come from the i18n catalogs in the
  request's language (`i18n.LocaleMiddleware`); `Engine.Translate` and
  `Engine.TranslatePlural` override that.
- `{% language %}`, `{% localize %}`, `{% localtime %}`, `{% timezone %}`,
  `{% get_current_language as x %}`, `{% get_current_timezone as x %}` and the
  `localize`, `unlocalize`, `utc` and `timezone` filters work as in Django.
  `date`, `time` and `floatformat` follow the request's language and time zone
  (`floatformat:"2u"` is not localized).
- Time values render with the locale's `DATETIME_FORMAT`; `date` and `time`
  accept format names such as `"SHORT_DATE_FORMAT"`.
- `slice` accepts negative bounds, and `escapeseq`, `iriencode`, `random` and
  `unordered_list` are available.

- `{% include "./row.html" %}` and `{% extends "../base.html" %}` are relative to the current template.
- `{% debug %}` prints the context, only with `Debug`.

## Generic view context and messages

Messages print as `{{ message }}` and expose `message.tags` (extra tags plus
level, set with `messages.Add(r, level, text, "extra")`) and
`message.level_tag`. A page supports `{% for x in page_obj %}`,
`page_obj.has_previous` and `has_other_pages`; `Paginator.GetPage(raw)` clamps
invalid numbers and `ElidedPageRange` yields 0 for each omitted run.

`ListView` and `DetailView` expose `object_list`/`object` also under the model
name (`post_list`, `post`) and accept functions that add context, like
`get_context_data`. Messages are consumed only when a template reads
`messages`. `auth.LoginRedirectURL` and `auth.LogoutRedirectURL` mirror
Django's settings, and login rotates the CSRF token.

`{% querystring page=2 %}`, `{% resetcycle %}`, `{% get_static_prefix %}` and
`{% get_media_prefix %}` (`Engine.MediaURL`) work as in Django.

`{% partialdef name [inline] %}` declares a fragment rendered with
`{% partial name %}`; `Render` and `{% include %}` also accept
`"page.html#name"`. As in Django, `{% cycle ... as name %}` prints its value
unless `silent`, `{% cycle name %}` advances it, `{% url ... as name %}` leaves
the name empty for an unknown route, `urlencode` keeps `/` and writes `%20`, and
a zero `time.Time` renders as nothing.
