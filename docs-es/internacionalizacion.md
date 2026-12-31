---
description: Internacionalización y formatos en Foundry: catálogos PO/MO, locale middleware, CLDR, plurales, fechas, números, monedas y zonas horarias.
---

# Internacionalización, formatos y zonas horarias

Foundry incluye `i18n`, `formats` y `timezone` sin dependencias externas. Cubre las **657 locales CLDR** más locales curadas (664 identificadores en total), plurales para enteros y decimales, formatos de fecha/hora/número/moneda/porcentaje/compacto/ordinal y conversión de zonas horarias.

## Configuración básica

Archivo: `settings.go`.

```go title="settings.go"
TimeZone:     "Europe/Madrid",
UseTZ:        true,
LanguageCode: "es",
LocalePaths:  []string{"locale"},
```

- `LanguageCode` es el idioma por defecto (`es`, `en-us`, `fr`…).
- `LocalePaths` apunta a directorios con `<locale>/LC_MESSAGES/messages.po` y `.mo`. Se carga al configurar (`foundry.Configure`) y también de forma perezosa. Si está vacío, los comandos `makemessages`/`compilemessages` usan `locale`, pero el runtime no carga catálogos automáticamente.
- `UseTZ = true` guarda timestamps en UTC y los presenta en la zona activa. `TimeZone` acepta cualquier zona IANA; los datos tzdata van embebidos en el binario.

## Traducciones en plantillas y Go

Las etiquetas `{% trans %}` y el filtro `|trans` son parte del motor de plantillas; no hace falta `{% load i18n %}` porque no existe una librería de plantilla con ese nombre. El motor usa `Engine.Translate`, que no recibe la petición: es global. Configúralo en `main.go`:

```go title="main.go"
engine.Translate = func(msgid string) string {
    return i18n.Gettext(context.Background(), msgid)
}
```

Para traducir según el locale de cada petición, usa `i18n.Gettext(r.Context(), ...)` al preparar el contexto de la vista, o crea un engine por petición (como hace internamente `contrib/auth` para sus páginas de reset).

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

### Negociación por petición

`i18n.LocaleMiddleware` negocia el locale desde `?lang=`, la cookie `foundry_language` (configurable) y `Accept-Language`, y lo guarda en el contexto de la petición. Añádelo a `Settings.Middleware`:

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

También puedes fijarlo manualmente con `i18n.WithLocale(ctx, "en")` y consultar `i18n.LocaleFrom(ctx)`. En tests, `i18n.LoadCatalogs([]string{"testdata/locale"}, "es")` devuelve un `*i18n.Bundle`; `i18n.SetDefaultBundle(bundle)` lo instala y `bundle.Translate("es", "Hello")` o `bundle.NTranslate(...)` traducen sin tocar el estado global.

## Catálogos `.po` y `.mo`

```bash title="Terminal"
mkdir -p locale/es/LC_MESSAGES
go run . makemessages --locale=es
# Edita locale/es/LC_MESSAGES/messages.po
go run . compilemessages --locale=es
```

`makemessages` extrae cadenas de plantillas y llamadas Go a `i18n.Gettext`, `i18n.GettextContext` e `i18n.NGettext`, fusiona entradas existentes y conserva traducciones. Acepta `--locale=es,en` o repetir `--locale`, `--path=DIR`, `--ignore=PATTERN` y `--verbosity=N`. `compilemessages` genera `messages.mo` (o el `.mo` correspondiente) que `i18n` prefiere sobre `.po` al cargar. En producción incluye los `.mo` en la imagen o monta el directorio `locale`.

Ejemplo de `.po` para español (dos formas plurales):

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

Los catálogos pueden declarar más de dos formas plurales (árabe, ruso, etc.); `i18n` selecciona la forma con las reglas CLDR del locale.

## Formatos con `formats`

Archivo: `blog/format.go`.

```go title="blog/format.go"
import (
    "time"

    "github.com/rroblf01/foundry/v3/formats"
)

func Ejemplo(t time.Time) {
    fecha := formats.DateFormat(t, formats.ForLocale("es").Date, "es") // 15 de diciembre de 2026
    hora := formats.TimeFormat(t, "H:i", "es")                       // 09:30
    numero := formats.NumberFormat(1234567.89, 2, true, "es")         // 1.234.567,89
    moneda := formats.CurrencyFormat(19.99, "es")                     // 19,99 €
    porcentaje := formats.PercentFormat(0.75, 1, "es")                // 75,0 %
    compacto := formats.CompactFormat(1250000, 1, "es")               // 1,2 M
    ordinal := formats.Ordinal(3, "es")                               // 3º
    cientifico := formats.ScientificFormat(1234, 2, "es")             // 1,23E+3
    _ = fecha; _ = hora; _ = numero; _ = moneda
    _ = porcentaje; _ = compacto; _ = ordinal; _ = cientifico
}
```

`formats.ForLocale("es")` devuelve la estructura `formats.Format` completa (patrones, meses, días, separadores, símbolos, dígitos nativos…). `formats.RegisterLocale(locale, format)` registra un locale propio en tiempo de ejecución y `formats.UnregisterLocale` lo elimina. `formats.DefaultLocale()` devuelve el locale configurado. Los filtros `|date`, `|time` y `|localtime` y la etiqueta `{% now %}` usan este paquete y la zona horaria activa.

Formatos adicionales disponibles: `formats.ShortDateFormat`, `formats.DateTimeFormat`, `formats.ShortDateTimeFormat`, `formats.ScientificFormat`.

## Plurales CLDR y decimales

`i18n.PluralCategory(locale, n)` implementa las reglas CLDR para enteros y `i18n.PluralCategoryDecimal(locale, "1.5")`/`i18n.PluralCategoryFloat(locale, 1.5)` para decimales. `i18n.PluralCategories(locale)` y `i18n.PluralCategoriesFloat` enumeran las categorías (`zero`, `one`, `two`, `few`, `many`, `other`). Las pruebas del repositorio validan las reglas contra los fixtures CLDR `@integer` y `@decimal` (5.715 muestras enteras y sus equivalentes decimales).

## Zonas horarias

Archivo: `main.go` o `blog/views.go`.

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
    // Con UseTZ=true y TimeZone configurada, las fechas se almacenan en UTC.
    horaMadrid := timezone.LocaltimeIn(horaUTC, loc)
    // Para propagar la zona en un contexto (sin estado global):
    ctx = timezone.WithLocation(ctx, loc)
    _ = ctx
    return horaMadrid
}
```

Utilidades del paquete `timezone`: `timezone.Now()` (UTC con `UseTZ`, hora local si no), `timezone.Current(ctx...)`, `timezone.Default()`, `timezone.Localtime(valor)`, `timezone.LocaltimeIn(valor, loc)`, `timezone.Activate(loc)` (devuelve función de restauración; para código concurrente prefiere `WithLocation`), `timezone.TemplateLocaltime(valor)` y `timezone.IsUTC(loc)`.

Usa siempre `time.Time`/UTC en la base de datos y convierte en la capa de presentación. Los comandos y tests deben ejecutarse con `TZ=UTC` para resultados deterministas (la CI lo hace).

### Fechas y horas en `{{ valor }}`

Como en Django, un `time.Time` se muestra con el `DATETIME_FORMAT` del idioma de la petición y en la zona horaria activa. Los campos de modelo `DateField` o `TimeField` usan `DATE_FORMAT` o `TIME_FORMAT` y nunca cambian de zona. Fuera de un modelo, marca el valor con `timezone.DateOnly(t)` o `timezone.TimeOnly(t)`; una medianoche sin marcar es una fecha con hora. Los mapas de `Values()` no conservan el tipo del campo.

`{% localize off %}`, el filtro `unlocalize` o `Settings.DisableL10N` escriben `2006-01-02 15:04:05-07:00`. Usa `|date:"c"` en atributos como `<time datetime>`.

## Internacionalizar formularios y errores

Los mensajes de validación de `forms` usan `forms.Translate`, que por defecto llama a `i18n.Gettext(ctx, msgid)` con el contexto del formulario (`form.SetContext(ctx)`). `contrib/auth` traduce igualmente sus vistas y correos con el locale de la petición. Los errores de `web` son mensajes de diagnóstico; para sitios públicos personaliza tus propias vistas de error.

Para verificar traducciones:

```bash title="Terminal"
# 1. Extraer y editar catálogos
go run . makemessages --locale=es,en
# 2. Editar locale/es/LC_MESSAGES/messages.po y locale/en/LC_MESSAGES/messages.po
# 3. Compilar
go run . compilemessages
# 4. Probar i18n, formatos y plantillas
TZ=UTC go test ./i18n ./formats ./templates -count=1
```

!!! tip "Revisa los plurales"
    No copies la cabecera `Plural-Forms` de otro idioma: español necesita `nplurals=2`, mientras que árabe o ruso necesitan más formas. `compilemessages` y `i18n` respetan las categorías CLDR del locale.

## Traducción y localización en plantillas

`{% trans %}`, `{% blocktranslate %}` y `_("...")` usan los catálogos en el
idioma de la petición (`i18n.LocaleMiddleware`) sin configuración adicional;
`Engine.Translate` y `Engine.TranslatePlural` tienen preferencia si se definen.
Admiten `context` y `{% trans "x" noop %}`.

También están `{% language %}`, `{% localize %}`, `{% localtime %}`,
`{% timezone %}`, `{% get_current_language as x %}`,
`{% get_current_timezone as x %}` y los filtros `localize`, `unlocalize`, `utc`
y `timezone`. `date`, `time` y `floatformat` siguen el idioma y la zona horaria
de la petición (`floatformat:"2u"` no localiza).
