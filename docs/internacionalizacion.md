---
description: Internationalization and formatting in Foundry: PO/MO catalogs, locale middleware, CLDR, plurals, dates, numbers, currencies and time zones.
---

# Internationalization, formats and time zones

Foundry includes `i18n`, `formats` and `timezone` with no external dependencies. It covers **657 CLDR locales** plus curated locales (664 identifiers total), integer and decimal plural rules, date/time/number/currency/percent/compact/ordinal formats and time-zone conversion.

## Basic configuration

File: `settings.go`.

```go title="settings.go"
TimeZone:     "Europe/Madrid",
UseTZ:        true,
LanguageCode: "es",
LocalePaths:  []string{"locale"},
```

- `LanguageCode` is the default language (`es`, `en-us`, `fr`, ...).
- `LocalePaths` points to directories containing `<locale>/LC_MESSAGES/messages.po` and `.mo` files. They load during `foundry.Configure` and lazily on demand. If empty, `makemessages`/`compilemessages` use `locale` by default, but the runtime does not load catalogs automatically.
- `UseTZ = true` stores timestamps in UTC and displays them in the active zone. `TimeZone` accepts any IANA zone; tzdata is embedded in the binary.

## Translations in templates and Go

The `{% trans %}` tag and `|trans` filter are built into the template engine; no `{% load i18n %}` is required because there is no template library with that name. The engine uses `Engine.Translate`, which does not receive the request: it is global. Configure it in `main.go`:

```go title="main.go"
engine.Translate = func(msgid string) string {
    return i18n.Gettext(context.Background(), msgid)
}
```

To translate according to each request's locale, use `i18n.Gettext(r.Context(), ...)` when preparing view data, or create an engine per request (as `contrib/auth` does for its reset pages).

```html title="templates/base.html"
<h1>{% trans "Bienvenido" %}</h1>
<p>{{ count }} {% trans "publicaciones" %}</p>
```

```go title="blog/views.go"
import "github.com/rroblf01/foundry/v3/i18n"

func Titulo(ctx context.Context) string {
    return i18n.Gettext(ctx, "Latest posts")
}

func Contador(ctx context.Context, n int) string {
    return i18n.NGettext(ctx, "%d post", "%d posts", n)
}

func ConContexto(ctx context.Context) string {
    return i18n.GettextContext(ctx, "button", "Open")
}
```

### Per-request negotiation

`i18n.LocaleMiddleware` negotiates the locale from `?lang=`, the `foundry_language` cookie (configurable) and `Accept-Language`, then stores it in the request context. Add it to `Settings.Middleware`:

```go title="settings.go"
Middleware: []foundry.Middleware{
    middleware.Security{},
    middleware.Session{Manager: sessionManager},
    middleware.CSRF{},
    middleware.Messages{},
    middleware.Authentication{},
    i18n.LocaleMiddleware{
        DefaultLocale: "es",
        Available:    []string{"es", "en"},
    },
},
```

You can also set it manually with `i18n.WithLocale(ctx, "en")` and inspect it with `i18n.LocaleFrom(ctx)`. In tests, `i18n.LoadCatalogs([]string{"testdata/locale"}, "es")` returns an `*i18n.Bundle`; `i18n.SetDefaultBundle(bundle)` installs it, and `bundle.Translate("es", "Hello")` or `bundle.NTranslate(...)` translate without touching global state.

## `.po` and `.mo` catalogs

```bash title="Terminal"
mkdir -p locale/es/LC_MESSAGES
go run . makemessages --locale=es
# Edit locale/es/LC_MESSAGES/messages.po
go run . compilemessages --locale=es
```

`makemessages` extracts strings from templates and Go calls to `i18n.Gettext`, `i18n.GettextContext` and `i18n.NGettext`, merges existing entries and preserves translations. It accepts `--locale=es,en` or repeated `--locale`, `--path=DIR`, `--ignore=PATTERN` and `--verbosity=N`. `compilemessages` generates `messages.mo` (or the corresponding `.mo`), which `i18n` prefers over `.po` when loading. In production include the `.mo` files in the image or mount the `locale` directory.

Example `.po` for Spanish (two plural forms):

```po title="locale/es/LC_MESSAGES/messages.po"
msgid ""
msgstr ""
"Language: es\n"
"Content-Type: text/plain; charset=UTF-8\n"
"Plural-Forms: nplurals=2; plural=(n != 1);\n"

msgid "Welcome"
msgstr "Bienvenido"

msgid "%d post"
msgid_plural "%d posts"
msgstr[0] "%d publicación"
msgstr[1] "%d publicaciones"
```

Catalogs may declare more than two plural forms (Arabic, Russian, etc.); `i18n` selects the form using the locale's CLDR rules.

## Formatting with `formats`

File: `blog/format.go`.

```go title="blog/format.go"
import (
    "time"

    "github.com/rroblf01/foundry/v3/formats"
)

func Example(t time.Time) {
    dateValue := formats.DateFormat(t, formats.ForLocale("es").Date, "es") // 15 de diciembre de 2026
    timeValue := formats.TimeFormat(t, "H:i", "es")                       // 09:30
    numberValue := formats.NumberFormat(1234567.89, 2, true, "es")         // 1.234.567,89
    currency := formats.CurrencyFormat(19.99, "es")                       // 19,99 €
    percent := formats.PercentFormat(0.75, 1, "es")                       // 75,0 %
    compact := formats.CompactFormat(1250000, 1, "es")                    // 1,2 M
    ordinalValue := formats.Ordinal(3, "es")                              // 3º
    scientific := formats.ScientificFormat(1234, 2, "es")                 // 1,23E+3
    _ = dateValue; _ = timeValue; _ = numberValue; _ = currency
    _ = percent; _ = compact; _ = ordinalValue; _ = scientific
}
```

`formats.ForLocale("es")` returns the full `formats.Format` structure (patterns, months, days, separators, symbols, native digits, ...). `formats.RegisterLocale(locale, format)` registers a custom locale at runtime and `formats.UnregisterLocale` removes it. `formats.DefaultLocale()` returns the configured locale. The `|date`, `|time` and `|localtime` filters and the `{% now %}` tag use this package and the active time zone.

Additional formats available: `formats.ShortDateFormat`, `formats.DateTimeFormat`, `formats.ShortDateTimeFormat`, `formats.ScientificFormat`.

## CLDR plurals and decimals

`i18n.PluralCategory(locale, n)` implements CLDR integer rules, while `i18n.PluralCategoryDecimal(locale, "1.5")`/`i18n.PluralCategoryFloat(locale, 1.5)` handle decimals. `i18n.PluralCategories(locale)` and `i18n.PluralCategoriesFloat` list the categories (`zero`, `one`, `two`, `few`, `many`, `other`). Repository tests validate the rules against the CLDR fixtures' `@integer` and `@decimal` samples (5,715 integer samples and their decimal equivalents).

## Time zones

File: `main.go` or `blog/views.go`.

```go title="blog/views.go"
import (
    "time"

    "github.com/rroblf01/foundry/v3/timezone"
)

func HoraLocal(horaUTC time.Time, ctx context.Context) time.Time {
    loc, err := time.LoadLocation("Europe/Madrid")
    if err != nil {
        return horaUTC
    }
    // With UseTZ=true and TimeZone configured, dates are stored in UTC.
    horaMadrid := timezone.LocaltimeIn(horaUTC, loc)
    // To propagate the zone in a context (without global state):
    ctx = timezone.WithLocation(ctx, loc)
    _ = ctx
    return horaMadrid
}
```

Utilities in `timezone`: `timezone.Now()` (UTC with `UseTZ`, local time otherwise), `timezone.Current(ctx...)`, `timezone.Default()`, `timezone.Localtime(value)`, `timezone.LocaltimeIn(value, loc)`, `timezone.Activate(loc)` (returns a restore function; prefer `WithLocation` for concurrent code), `timezone.TemplateLocaltime(value)` and `timezone.IsUTC(loc)`.

Always store `time.Time`/UTC in the database and convert at the presentation layer. Commands and tests should run with `TZ=UTC` for deterministic results (CI does this).

### Dates and times in `{{ value }}`

As in Django, a `time.Time` is shown with the `DATETIME_FORMAT` of the request language, in the current time zone. Model fields tagged `DateField` or `TimeField` use `DATE_FORMAT` or `TIME_FORMAT` and are never moved to another time zone. Outside a model, mark a value with `timezone.DateOnly(t)` or `timezone.TimeOnly(t)`; an unmarked midnight is a date and time. Maps returned by `Values()` carry no field type.

`{% localize off %}`, the `unlocalize` filter or `Settings.DisableL10N` print `2006-01-02 15:04:05-07:00` instead. Use `|date:"c"` for machine readable attributes such as `<time datetime>`.

## Translating forms and errors

`forms` validation messages use `forms.Translate`, which by default calls `i18n.Gettext(ctx, msgid)` with the form context (`form.SetContext(ctx)`). `contrib/auth` also translates its views and emails with the request locale. `web` errors are diagnostic messages; for public sites customize your own error views.

To verify translations:

```bash title="Terminal"
# 1. Extract and edit catalogs
go run . makemessages --locale=es,en
# 2. Edit locale/es/LC_MESSAGES/messages.po and locale/en/LC_MESSAGES/messages.po
# 3. Compile
go run . compilemessages
# 4. Test i18n, formats and templates
TZ=UTC go test ./i18n ./formats ./templates -count=1
```

!!! tip "Check plural forms"
    Do not copy the `Plural-Forms` header from another language: Spanish needs `nplurals=2`, while Arabic or Russian need more forms. `compilemessages` and `i18n` honor the locale's CLDR categories.
