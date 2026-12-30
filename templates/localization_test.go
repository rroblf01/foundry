package templates_test

import (
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v3/i18n"
	"github.com/rroblf01/foundry/v3/templates"
	"github.com/rroblf01/foundry/v3/timezone"
)

const testPO = `msgid ""
msgstr ""
"Plural-Forms: nplurals=2; plural=(n != 1);\n"

msgid "Hello"
msgstr "Hola"

msgctxt "month"
msgid "May"
msgstr "Mayo"

msgid "Hi %(name)s, 100%% sure"
msgstr "Hola %(name)s, 100%% seguro"

msgid "One file"
msgid_plural "%(n)s files"
msgstr[0] "Un fichero"
msgstr[1] "%(n)s ficheros"
`

func TestRequestLocalization(t *testing.T) {
	bundle := i18n.NewBundle("en")
	if err := bundle.LoadPO("es", strings.NewReader(testPO)); err != nil {
		t.Fatal(err)
	}
	previous := i18n.DefaultBundle
	i18n.SetDefaultBundle(bundle)
	defer i18n.SetDefaultBundle(previous)

	madrid, err := time.LoadLocation("Europe/Madrid")
	if err != nil {
		t.Skip("no time zone database")
	}
	engine := templates.New()
	render := func(source string, data templates.D) string {
		t.Helper()
		if _, err := engine.Parse("page", source); err != nil {
			t.Fatalf("%q: %v", source, err)
		}
		request := httptest.NewRequest("GET", "/", nil)
		request = request.WithContext(timezone.WithLocation(i18n.WithLocale(request.Context(), "es"), madrid))
		var out strings.Builder
		if err := engine.RenderRequest(&out, "page", data, request); err != nil {
			t.Fatalf("%q: %v", source, err)
		}
		return out.String()
	}
	data := templates.D{"name": "<b>", "n": 3, "one": 1, "price": 3.5, "when": time.Date(2020, 1, 2, 12, 0, 0, 0, time.UTC)}
	cases := map[string]string{
		`{% trans "Hello" %} {{ _("Hello") }} {{ "Hello"|trans }}`:                                                  "Hola Hola Hola",
		`{% translate "May" context "month" %}|{% trans "Hello" noop %}`:                                            "Mayo|Hello",
		`{% trans "Hello" as h %}[{{ h }}]`:                                                                         "[Hola]",
		`{% blocktranslate %}Hi {{ name }}, 100% sure{% endblocktranslate %}`:                                       "Hola &lt;b&gt;, 100% seguro",
		`{% blocktrans with name="Ada" %}Hi {{ name }}, 100% sure{% endblocktrans %}`:                               "Hola Ada, 100% seguro",
		`{% blocktranslate count n=n %}One file{% plural %}{{ n }} files{% endblocktranslate %}`:                    "3 ficheros",
		`{% blocktranslate count n=one %}One file{% plural %}{{ n }} files{% endblocktranslate %}`:                  "Un fichero",
		"{% blocktranslate trimmed asvar v %}\n  Hello\n{% endblocktranslate %}[{{ v }}]":                           "[Hola]",
		`{{ price|floatformat:2 }}|{{ price|floatformat:"2u" }}|{{ price }}`:                                        "3,50|3.50|3.5",
		`{% localize on %}{{ price }}{% endlocalize %}|{{ price|localize }}|{{ price|unlocalize }}`:                 "3,5|3,5|3.5",
		`{% localize off %}{{ price|floatformat:1 }}{% endlocalize %}`:                                              "3.5",
		`{{ when|date:"H:i" }}|{{ when|utc|date:"H:i" }}|{% localtime off %}{{ when|date:"H" }}{% endlocaltime %}`:  "13:00|12:00|12",
		`{{ when|timezone:"Asia/Tokyo"|date:"H" }}{% timezone "Asia/Tokyo" %} {{ when|date:"H" }}{% endtimezone %}`: "21 21",
		`{{ when|date }}`: "2 de enero de 2020",
		`{% get_current_language as l %}{% get_current_timezone as z %}{{ l }} {{ z }}`:                         "es Europe/Madrid",
		`{% language "en" %}{% trans "Hello" %} {{ price|floatformat:1 }}{% endlanguage %} {% trans "Hello" %}`: "Hello 3.5 Hola",
		`{% load i18n l10n tz static %}ok`: "ok",
	}
	for source, want := range cases {
		if got := render(source, data); got != want {
			t.Errorf("%q = %q, want %q", source, got, want)
		}
	}
}
