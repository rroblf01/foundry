package web

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync/atomic"

	"github.com/rroblf01/foundry/v3/conf"
	"github.com/rroblf01/foundry/v3/i18n"
)

var defaultRouter atomic.Pointer[Router]

// SetDefaultRouter names the router that Reverse, ReverseLazy, SetLanguage and
// per-route CSRF exemptions use. It is only needed when Settings.RootHandler is
// not that router.
func SetDefaultRouter(router *Router) { defaultRouter.Store(router) }

// DefaultRouter returns the router of SetDefaultRouter, else
// Settings.RootHandler when it is a *Router, else nil.
func DefaultRouter() *Router {
	if router := defaultRouter.Load(); router != nil {
		return router
	}
	if settings, ok := conf.Lookup(); ok {
		router, _ := settings.RootHandler.(*Router)
		return router
	}
	return nil
}

// Reverse builds a URL with the default router.
func Reverse(name string, args ...any) (string, error) {
	router := DefaultRouter()
	if router == nil {
		return "", errors.New("web: no default router; set Settings.RootHandler or call SetDefaultRouter")
	}
	return router.Reverse(name, args...)
}

// LazyURL is an address resolved when it is used, like Django's reverse_lazy.
type LazyURL func() string

// String resolves the URL. It is empty when the route cannot be reversed.
func (u LazyURL) String() string {
	if u == nil {
		return ""
	}
	return u()
}

// ReverseLazy defers Reverse until the URL is used, so that views can name
// routes that are declared after them:
//
//	var home = web.ReverseLazy("home")
//	SuccessURL: func(*web.Request, *Post) string { return home.String() },
func ReverseLazy(name string, args ...any) LazyURL {
	return func() string {
		target, err := Reverse(name, args...)
		if err != nil {
			ReportServerError(nil, err)
			return ""
		}
		return target
	}
}

func activeLanguage(ctx context.Context) (string, bool) { return i18n.ActiveLocale(ctx) }

// CSRFExempted reports whether the route serving r was marked CSRFExempt. next
// is the handler behind the CSRF middleware; the default router is consulted
// when it is not a router itself.
func CSRFExempted(next http.Handler, r *http.Request) bool {
	router, ok := next.(*Router)
	if !ok {
		router = DefaultRouter()
	}
	if router == nil {
		return false
	}
	route, _, found := router.Resolve(r.URL.Path)
	return found && route.csrfExempt
}

// SetLanguage is Django's set_language view. A POST with "language" stores the
// choice in the LocaleMiddleware cookie and redirects to "next", translated
// when it is an I18nPatterns address.
func SetLanguage(w http.ResponseWriter, r *Request) {
	next := r.FormValue("next")
	if next == "" {
		next = r.Referer()
		if index := strings.Index(next, "://"); index >= 0 {
			host, path, _ := strings.Cut(next[index+3:], "/")
			next = ""
			if host == r.Host {
				next = "/" + path
			}
		}
	}
	if !strings.HasPrefix(next, "/") || strings.HasPrefix(next, "//") || strings.ContainsAny(next, "\\\r\n\t") {
		next = "/"
	}
	if r.Method == http.MethodPost {
		for _, language := range i18n.Languages() {
			if language.Code != r.PostFormValue("language") {
				continue
			}
			http.SetCookie(w, &http.Cookie{
				Name: "foundry_language", Value: language.Code, Path: "/",
				MaxAge: 365 * 24 * 60 * 60, SameSite: http.SameSiteLaxMode,
			})
			if router := DefaultRouter(); router != nil {
				next = router.TranslateURL(next, language.Code)
			}
			break
		}
	}
	http.Redirect(w, r.Request, next, http.StatusFound)
}
