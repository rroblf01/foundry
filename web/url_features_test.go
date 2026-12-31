package web_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3/conf"
	"github.com/rroblf01/foundry/v3/csrf"
	"github.com/rroblf01/foundry/v3/i18n"
	"github.com/rroblf01/foundry/v3/templates"
	"github.com/rroblf01/foundry/v3/web"
)

func echo(w http.ResponseWriter, r *web.Request) {
	_, _ = w.Write([]byte(r.URLName + " " + i18n.LocaleFrom(r.Context()) + " " + r.Param("year") + r.Param("1")))
}

func serve(handler http.Handler, method, target string) *httptest.ResponseRecorder {
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(method, target, nil))
	return recorder
}

func TestRePath(t *testing.T) {
	router := web.Patterns(
		web.Include("blog", web.RePath(`^articles/(?P<year>[0-9]{4})/(?:page-(?P<page>\d+)/)?$`, echo, "year")),
		web.RePath(`^old/(\d+)\.html$`, echo, "old"),
		web.RePath(`prefix/`, echo, "prefix"),
	)
	for path, want := range map[string]string{
		"/blog/articles/2024/": "year en 2024", "/old/7.html": "old en 7", "/prefix/more": "prefix en ",
	} {
		if got := serve(router, "GET", path).Body.String(); got != want {
			t.Errorf("%s = %q, want %q", path, got, want)
		}
	}
	if code := serve(router, "GET", "/blog/articles/24/").Code; code != 404 {
		t.Errorf("unmatched = %d", code)
	}
	for _, check := range []struct {
		name string
		args []any
		want string
	}{
		{"year", []any{2024}, "/blog/articles/2024/"},
		{"year", []any{web.Kwargs{"year": 2024, "page": 3}}, "/blog/articles/2024/page-3/"},
		{"old", []any{7}, "/old/7.html"},
		{"prefix", nil, "/prefix/"},
	} {
		got, err := router.Reverse(check.name, check.args...)
		if err != nil || got != check.want {
			t.Errorf("Reverse(%s, %v) = %q %v, want %q", check.name, check.args, got, err, check.want)
		}
	}
	for _, args := range [][]any{{}, {"abc"}, {2024, 1, 2}} {
		if got, err := router.Reverse("year", args...); err == nil {
			t.Errorf("Reverse(year, %v) = %q, want error", args, got)
		}
	}
}

func configureLanguages(t *testing.T, router *web.Router) {
	t.Helper()
	conf.Reset()
	t.Cleanup(conf.Reset)
	err := conf.Configure(conf.Settings{
		SecretKey: strings.Repeat("s", 40), LanguageCode: "en-us", RootHandler: router,
		Languages: []conf.Language{{Code: "en", Name: "English"}, {Code: "es", Name: "Español"}},
		Databases: map[string]conf.Database{"default": {Engine: conf.EngineSQLite, Path: ":memory:"}},
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestI18nPatternsAndSetLanguage(t *testing.T) {
	router := web.Patterns(
		web.I18nPatterns(web.Path("about/", echo, "about")),
		web.Path("set/", web.SetLanguage, "set_language"),
	)
	configureLanguages(t, router)

	if got := serve(router, "GET", "/es/about/"); got.Body.String() != "about es " || got.Header().Get("Content-Language") != "es" {
		t.Errorf("prefixed = %q", got.Body)
	}
	redirect := serve(router, "GET", "/about/?q=1")
	if redirect.Code != 302 || redirect.Header().Get("Location") != "/en/about/?q=1" {
		t.Errorf("redirect = %d %q", redirect.Code, redirect.Header().Get("Location"))
	}
	if code := serve(router, "GET", "/fr/about/").Code; code != 404 {
		t.Errorf("unknown language = %d", code)
	}
	if got, _ := router.Reverse("about"); got != "/en/about/" {
		t.Errorf("Reverse = %q", got)
	}
	if got, _ := router.ReverseContext(i18n.WithLocale(t.Context(), "es"), "about"); got != "/es/about/" {
		t.Errorf("ReverseContext = %q", got)
	}

	engine := templates.New()
	router.SetURLResolver(engine)
	var out strings.Builder
	source := `{% url "about" %} {% language "es" %}{% url "about" %}{% endlanguage %}{% get_available_languages as all %}{% for l in all %} {{ l.Code }}={{ l.Name }}{% endfor %}`
	if err := engine.RenderString(&out, "x.html", source, nil); err != nil {
		t.Fatal(err)
	}
	if out.String() != "/en/about/ /es/about/ en=English es=Español" {
		t.Errorf("template = %q", out.String())
	}

	request := httptest.NewRequest("POST", "/set/", strings.NewReader("language=es&next=/en/about/"))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	if recorder.Header().Get("Location") != "/es/about/" || !strings.Contains(recorder.Header().Get("Set-Cookie"), "foundry_language=es") {
		t.Errorf("set language: %v", recorder.Header())
	}
	if got := serve(router, "GET", "/set/?next=//evil.example").Header().Get("Location"); got != "/" {
		t.Errorf("unsafe next = %q", got)
	}

	lazy := web.ReverseLazy("about")
	if lazy.String() != "/en/about/" {
		t.Errorf("lazy = %q", lazy)
	}
	router.WithoutDefaultPrefix()
	if got := serve(router, "GET", "/about/").Body.String(); got != "about en " {
		t.Errorf("default without prefix = %q", got)
	}
	if code := serve(router, "GET", "/en/about/").Code; code != 404 {
		t.Errorf("default prefix = %d", code)
	}
	if got, _ := router.Reverse("about"); got != "/about/" {
		t.Errorf("Reverse = %q", got)
	}
}

func TestCSRFExemptRoute(t *testing.T) {
	router := web.Patterns(
		web.Include("hooks", web.Path("in/", echo, "hook").CSRFExempt()),
		web.Path("form/", echo, "form"),
	)
	protected := csrf.Protect(router)
	if code := serve(protected, "POST", "/hooks/in/").Code; code != 200 {
		t.Errorf("exempt = %d", code)
	}
	if code := serve(protected, "POST", "/form/").Code; code != 403 {
		t.Errorf("protected = %d", code)
	}
	// Behind another handler the default router is consulted, and without it
	// the request stays protected.
	wrapped := csrf.Protect(http.HandlerFunc(router.ServeHTTP))
	if code := serve(wrapped, "POST", "/hooks/in/").Code; code != 403 {
		t.Errorf("unknown router = %d", code)
	}
	web.SetDefaultRouter(router)
	t.Cleanup(func() { web.SetDefaultRouter(nil) })
	if code := serve(wrapped, "POST", "/hooks/in/").Code; code != 200 {
		t.Errorf("default router = %d", code)
	}
}
