package i18n

import (
	"context"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"github.com/rroblf01/foundry/v3/conf"
)

type localeKey struct{}

// WithLocale attaches a locale to ctx.
func WithLocale(ctx context.Context, locale string) context.Context {
	return context.WithValue(ctx, localeKey{}, locale)
}

// LocaleFrom returns the locale attached to ctx, or "en".
func LocaleFrom(ctx context.Context) string {
	if ctx != nil {
		if locale, ok := ctx.Value(localeKey{}).(string); ok && locale != "" {
			return locale
		}
	}
	return "en"
}

// ActiveLocale returns the locale attached to ctx and whether there is one.
func ActiveLocale(ctx context.Context) (string, bool) {
	if ctx == nil {
		return "", false
	}
	locale, ok := ctx.Value(localeKey{}).(string)
	return locale, ok && locale != ""
}

// Languages returns the languages the site offers, like Django's
// get_available_languages.
func Languages() []conf.Language {
	if settings, ok := conf.Lookup(); ok {
		return settings.AvailableLanguages()
	}
	return []conf.Language{{Code: "en-us", Name: "en-us"}}
}

// DefaultBundle is used by the package-level translation helpers. Use
// SetDefaultBundle or LoadConfiguredCatalogs to replace it.
var DefaultBundle = initialBundle

// initialBundle is the empty bundle in place until catalogs are loaded.
// Settings, built before that, may hold it.
var initialBundle = NewBundle("en")

// SetDefaultBundle replaces the process-wide translation bundle and disables
// lazy loading from LocalePaths.
func SetDefaultBundle(bundle *Bundle) {
	bundleMu.Lock()
	DefaultBundle = bundle
	bundleMu.Unlock()
	autoloadMu.Lock()
	autoloadDisabled = true
	autoloadMu.Unlock()
}

// Noop returns msgid unchanged and marks it for makemessages, like
// gettext_noop. Form labels, help texts and choices are translated when the
// form is rendered, so mark them with it:
//
//	forms.Label(i18n.Noop("Title"))
func Noop(msgid string) string { return msgid }

// Gettext translates msgid using the locale in ctx and DefaultBundle.
func Gettext(ctx context.Context, msgid string) string {
	EnsureLoaded()
	bundle := currentBundle()
	if bundle == nil {
		return msgid
	}
	return bundle.Translate(LocaleFrom(ctx), msgid)
}

// GettextContext translates with a message context.
func GettextContext(ctx context.Context, messageContext, msgid string) string {
	EnsureLoaded()
	bundle := currentBundle()
	if bundle == nil {
		return msgid
	}
	return bundle.TranslateContext(LocaleFrom(ctx), messageContext, msgid)
}

// NGettext translates a plural message.
func NGettext(ctx context.Context, msgid, plural string, n int) string {
	EnsureLoaded()
	bundle := currentBundle()
	if bundle == nil {
		if n == 1 {
			return msgid
		}
		return plural
	}
	return bundle.NTranslate(LocaleFrom(ctx), msgid, plural, n)
}

// LocaleMiddleware negotiates the request language from the query string,
// cookie or Accept-Language header and stores it in the request context.
type LocaleMiddleware struct {
	Bundle *Bundle

	DefaultLocale string
	CookieName    string
	QueryParam    string

	// Available limits negotiable locales. When empty the codes of
	// Settings.Languages are used and, without them, every catalog in the
	// bundle is accepted.
	Available []string
}

// Process implements conf.Middleware.
func (m LocaleMiddleware) Process(next http.Handler) http.Handler {
	EnsureLoaded()
	if len(m.Available) == 0 {
		if settings, ok := conf.Lookup(); ok {
			for _, language := range settings.Languages {
				m.Available = append(m.Available, language.Code)
			}
		}
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		locale := m.negotiate(r)
		if locale == "" {
			locale = m.defaultLocale()
		}
		if locale != "" {
			w.Header().Set("Content-Language", locale)
		}
		next.ServeHTTP(w, r.WithContext(WithLocale(r.Context(), locale)))
	})
}

func (m LocaleMiddleware) defaultLocale() string {
	if m.DefaultLocale != "" {
		return m.DefaultLocale
	}
	if m.Bundle != nil && m.Bundle.DefaultLocale != "" {
		return m.Bundle.DefaultLocale
	}
	return "en"
}

func (m LocaleMiddleware) cookieName() string {
	if m.CookieName != "" {
		return m.CookieName
	}
	return "foundry_language"
}

func (m LocaleMiddleware) queryParam() string {
	if m.QueryParam != "" {
		return m.QueryParam
	}
	return "lang"
}

func (m LocaleMiddleware) negotiate(r *http.Request) string {
	if value := strings.TrimSpace(r.URL.Query().Get(m.queryParam())); value != "" {
		if locale := m.available(value); locale != "" {
			return locale
		}
	}
	if cookie, err := r.Cookie(m.cookieName()); err == nil {
		if locale := m.available(cookie.Value); locale != "" {
			return locale
		}
	}
	return m.fromAcceptLanguage(r.Header.Get("Accept-Language"))
}

func (m LocaleMiddleware) available(locale string) string {
	locale = normalizeLocale(locale)
	if locale == "" {
		return ""
	}
	if len(m.Available) > 0 {
		for _, candidate := range m.Available {
			if strings.EqualFold(candidate, locale) {
				return candidate
			}
			if index := strings.IndexAny(candidate, "-_"); index > 0 && strings.EqualFold(candidate[:index], locale) {
				return candidate
			}
		}
		return ""
	}
	if bundle := m.Bundle; bundle != nil {
		// Settings naming i18n.DefaultBundle mean the loaded catalogs.
		if bundle == initialBundle {
			bundleMu.RLock()
			bundle = DefaultBundle
			bundleMu.RUnlock()
		}
		if bundle.HasLocale(locale) {
			return locale
		}
		return ""
	}
	return locale
}

func (m LocaleMiddleware) fromAcceptLanguage(header string) string {
	type preference struct {
		locale string
		q      float64
		order  int
	}
	var preferences []preference
	for index, part := range strings.Split(header, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		fields := strings.Split(part, ";")
		locale := normalizeLocale(fields[0])
		q := 1.0
		for _, parameter := range fields[1:] {
			parameter = strings.TrimSpace(parameter)
			if strings.HasPrefix(parameter, "q=") {
				if parsed, err := strconv.ParseFloat(strings.TrimPrefix(parameter, "q="), 64); err == nil {
					q = parsed
				}
			}
		}
		preferences = append(preferences, preference{locale: locale, q: q, order: index})
	}
	sort.SliceStable(preferences, func(i, j int) bool {
		if preferences[i].q != preferences[j].q {
			return preferences[i].q > preferences[j].q
		}
		return preferences[i].order < preferences[j].order
	})
	for _, preference := range preferences {
		if locale := m.available(preference.locale); locale != "" {
			return locale
		}
	}
	return ""
}

func normalizeLocale(locale string) string {
	locale = strings.TrimSpace(locale)
	locale = strings.ReplaceAll(locale, "_", "-")
	if index := strings.IndexByte(locale, ';'); index >= 0 {
		locale = locale[:index]
	}
	return locale
}

var _ conf.Middleware = LocaleMiddleware{}
