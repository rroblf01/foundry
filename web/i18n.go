package web

import (
	"net/http"
	"net/url"
	"strings"

	"github.com/rroblf01/foundry/v3/conf"
)

type i18nOptions struct{ prefixDefault bool }

// I18nPatterns serves patterns under a language prefix ("/es/about/"), like
// Django's i18n_patterns. The languages are Settings.Languages; the prefix
// activates that language for the request. An unprefixed request for one of
// these routes is redirected to the negotiated language.
func I18nPatterns(patterns ...Pattern) *Router {
	router := &Router{}
	options := &i18nOptions{prefixDefault: true}
	for _, pattern := range patterns {
		for _, route := range pattern.patterns() {
			clone := *route
			clone.i18n = options
			if err := router.addRoute(&clone); err != nil {
				panic(err)
			}
		}
	}
	return router
}

// WithoutDefaultPrefix serves the default language of an I18nPatterns router
// without a prefix, Django's prefix_default_language=False.
func (r *Router) WithoutDefaultPrefix() *Router {
	for _, route := range r.routes {
		if route.i18n != nil {
			route.i18n.prefixDefault = false
		}
	}
	return r
}

// languagePaths splits the language prefix off request paths.
type languagePaths struct {
	loaded            bool
	codes             []conf.Language
	defaultLanguage   string
	prefix, remainder string
}

func (p *languagePaths) load(path string) {
	if p.loaded {
		return
	}
	p.loaded = true
	settings, ok := conf.Lookup()
	if !ok {
		return
	}
	p.codes, p.defaultLanguage = settings.AvailableLanguages(), settings.DefaultLanguage()
	first, rest, found := strings.Cut(strings.TrimPrefix(path, "/"), "/")
	if !found {
		return
	}
	for _, language := range p.codes {
		if strings.EqualFold(language.Code, first) {
			p.prefix, p.remainder = language.Code, "/"+rest
			return
		}
	}
}

func (p *languagePaths) strip(path string, options *i18nOptions) (string, string, bool) {
	p.load(path)
	switch {
	case p.prefix != "" && (options.prefixDefault || p.prefix != p.defaultLanguage):
		return p.remainder, p.prefix, true
	case p.prefix == "" && !options.prefixDefault:
		return path, p.defaultLanguage, true
	}
	return "", "", false
}

// localizedPath adds the language prefix of an I18nPatterns route.
func (route *Route) localizedPath(language, path string) string {
	if route.i18n == nil {
		return path
	}
	settings, ok := conf.Lookup()
	if !ok {
		return path
	}
	code := settings.DefaultLanguage()
	for _, candidate := range settings.AvailableLanguages() {
		if strings.EqualFold(candidate.Code, language) {
			code = candidate.Code
		}
	}
	if code == "" || (!route.i18n.prefixDefault && code == settings.DefaultLanguage()) {
		return path
	}
	return "/" + code + path
}

// languageRedirect finds the prefixed address of an unprefixed request.
func (r *Router) languageRedirect(request *http.Request) (string, bool) {
	if request.Method != http.MethodGet && request.Method != http.MethodHead {
		return "", false
	}
	settings, ok := conf.Lookup()
	if !ok {
		return "", false
	}
	language := settings.DefaultLanguage()
	if active, ok := activeLanguage(request.Context()); ok {
		language = active
	}
	for _, route := range r.routes {
		if route.i18n == nil || !route.i18n.prefixDefault || !route.regex.MatchString(request.URL.Path) {
			continue
		}
		target := route.localizedPath(language, request.URL.EscapedPath())
		if request.URL.RawQuery != "" {
			target += "?" + request.URL.RawQuery
		}
		return target, true
	}
	return "", false
}

// TranslateURL returns path, an address served by r, in another language. Other
// paths are returned unchanged.
func (r *Router) TranslateURL(path, language string) string {
	parsed, err := url.Parse(path)
	if err != nil || parsed.Host != "" || parsed.Scheme != "" {
		return path
	}
	route, _, current, ok := r.match(parsed.Path)
	if !ok || route.i18n == nil {
		return path
	}
	escaped := parsed.EscapedPath()
	if rest, found := strings.CutPrefix(escaped, "/"+current); found && strings.HasPrefix(rest, "/") {
		escaped = rest
	}
	parsed.RawPath = ""
	translated := route.localizedPath(language, escaped)
	if parsed.RawQuery != "" {
		translated += "?" + parsed.RawQuery
	}
	return translated
}
