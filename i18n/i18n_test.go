package i18n

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const spanishPO = `msgid ""
msgstr "Content-Type: text/plain; charset=UTF-8"

msgid "Hello"
msgstr "Hola"

msgid "One item"
msgid_plural "Many items"
msgstr[0] "Un elemento"
msgstr[1] "Muchos elementos"

msgctxt "button"
msgid "Open"
msgstr "Abrir"

#, fuzzy
msgid "Ignored"
msgstr "Ignorado"
`

func TestPOCatalogAndBundle(t *testing.T) {
	catalog, err := LoadPO("es", strings.NewReader(spanishPO))
	if err != nil {
		t.Fatal(err)
	}
	if got := catalog.Gettext("Hello"); got != "Hola" {
		t.Errorf("Hello = %q", got)
	}
	if got := catalog.Gettext("Missing"); got != "Missing" {
		t.Errorf("missing = %q", got)
	}
	if got := catalog.NGettext("One item", "Many items", 1); got != "Un elemento" {
		t.Errorf("plural 1 = %q", got)
	}
	if got := catalog.NGettext("One item", "Many items", 2); got != "Muchos elementos" {
		t.Errorf("plural 2 = %q", got)
	}
	if got := catalog.GettextContext("button", "Open"); got != "Abrir" {
		t.Errorf("context = %q", got)
	}
	if got := catalog.Gettext("Ignored"); got != "Ignored" {
		t.Errorf("fuzzy entry = %q", got)
	}

	bundle := NewBundle("en")
	if err := bundle.LoadPO("es", strings.NewReader(spanishPO)); err != nil {
		t.Fatal(err)
	}
	if got := bundle.Translate("es-ES", "Hello"); got != "Hola" {
		t.Errorf("bundle = %q", got)
	}
	if got := bundle.Translate("fr", "Hello"); got != "Hello" {
		t.Errorf("fallback = %q", got)
	}
	if got := bundle.Translate("es", "One item"); got != "Un elemento" {
		t.Errorf("singular = %q", got)
	}
	if got := bundle.NTranslate("es", "One item", "Many items", 3); got != "Muchos elementos" {
		t.Errorf("plural = %q", got)
	}
}

func TestLocaleMiddleware(t *testing.T) {
	bundle := NewBundle("en")
	if err := bundle.LoadPO("es", strings.NewReader(spanishPO)); err != nil {
		t.Fatal(err)
	}
	middleware := LocaleMiddleware{Bundle: bundle, DefaultLocale: "en"}
	handler := middleware.Process(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(LocaleFrom(r.Context()) + ":" + GettextWith(bundle, r.Context(), "Hello")))
	}))

	query := httptest.NewRequest(http.MethodGet, "http://example.com/?lang=es", nil)
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, query)
	if recorder.Body.String() != "es:Hola" || recorder.Header().Get("Content-Language") != "es" {
		t.Fatalf("query = %q, %q", recorder.Body.String(), recorder.Header().Get("Content-Language"))
	}

	cookie := httptest.NewRequest(http.MethodGet, "http://example.com/", nil)
	cookie.AddCookie(&http.Cookie{Name: "foundry_language", Value: "es"})
	recorder = httptest.NewRecorder()
	handler.ServeHTTP(recorder, cookie)
	if recorder.Body.String() != "es:Hola" {
		t.Fatalf("cookie = %q", recorder.Body.String())
	}

	header := httptest.NewRequest(http.MethodGet, "http://example.com/", nil)
	header.Header.Set("Accept-Language", "fr;q=1, es;q=0.8, en;q=0.5")
	recorder = httptest.NewRecorder()
	handler.ServeHTTP(recorder, header)
	if recorder.Body.String() != "es:Hola" {
		t.Fatalf("accept-language = %q", recorder.Body.String())
	}

	defaultRequest := httptest.NewRequest(http.MethodGet, "http://example.com/", nil)
	recorder = httptest.NewRecorder()
	handler.ServeHTTP(recorder, defaultRequest)
	if recorder.Body.String() != "en:Hello" {
		t.Fatalf("default = %q", recorder.Body.String())
	}
}

func TestLocaleMiddlewareAvailableAndContext(t *testing.T) {
	bundle := NewBundle("en")
	bundle.LoadPO("es", strings.NewReader(spanishPO))
	bundle.LoadPO("fr", strings.NewReader(`msgid "Hello"
msgstr "Bonjour"`))
	middleware := LocaleMiddleware{
		Bundle: bundle, DefaultLocale: "en", Available: []string{"en", "es"},
	}
	request := httptest.NewRequest(http.MethodGet, "http://example.com/?lang=fr", nil)
	recorder := httptest.NewRecorder()
	middleware.Process(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(LocaleFrom(r.Context())))
	})).ServeHTTP(recorder, request)
	if recorder.Body.String() != "en" {
		t.Fatalf("unavailable locale = %q", recorder.Body.String())
	}

	ctx := WithLocale(context.Background(), "es")
	if got := GettextWith(bundle, ctx, "Hello"); got != "Hola" {
		t.Errorf("context translation = %q", got)
	}
	if got := NGettextWith(bundle, WithLocale(context.Background(), "es"), "One item", "Many items", 2); got != "Muchos elementos" {
		t.Errorf("context plural = %q", got)
	}
}

// GettextWith is a small test helper for an explicit bundle.
func GettextWith(bundle *Bundle, ctx context.Context, msgid string) string {
	return bundle.Translate(LocaleFrom(ctx), msgid)
}

func NGettextWith(bundle *Bundle, ctx context.Context, msgid, plural string, n int) string {
	return bundle.NTranslate(LocaleFrom(ctx), msgid, plural, n)
}

func TestPluralRules(t *testing.T) {
	cases := []struct {
		locale string
		n      int
		want   string
	}{
		{"en", 1, "one"},
		{"en", 2, "other"},
		{"fr", 0, "one"},
		{"fr", 2, "other"},
		{"ru", 1, "one"},
		{"ru", 2, "few"},
		{"ru", 5, "many"},
		{"pl", 1, "one"},
		{"pl", 3, "few"},
		{"pl", 5, "many"},
		{"ar", 0, "zero"},
		{"ar", 1, "one"},
		{"ar", 2, "two"},
		{"ar", 5, "few"},
		{"ar", 15, "many"},
	}
	for _, test := range cases {
		catalog := NewCatalog(test.locale)
		forms := []string{"one", "other"}
		switch test.locale {
		case "ru", "pl":
			forms = []string{"one", "few", "many", "other"}
		case "ar":
			forms = []string{"zero", "one", "two", "few", "many", "other"}
		}
		catalog.Messages["item"] = Translation{ID: "item", Plural: "items", Strings: forms}
		if got := catalog.NGettext("item", "items", test.n); got != test.want {
			t.Errorf("%s/%d = %q, want %q", test.locale, test.n, got, test.want)
		}
	}
}
