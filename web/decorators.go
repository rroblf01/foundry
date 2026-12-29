package web

import (
	"net/http"
	"slices"
	"strings"
)

// RequireMethods answers 405 Method Not Allowed to other methods, like Django's
// require_http_methods.
func RequireMethods(next Handler, methods ...string) Handler {
	allow := strings.Join(methods, ", ")
	return func(w http.ResponseWriter, r *Request) {
		if !slices.Contains(methods, r.Method) {
			w.Header().Set("Allow", allow)
			http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
			return
		}
		next(w, r)
	}
}

// RequireGET only admits GET requests.
func RequireGET(next Handler) Handler { return RequireMethods(next, http.MethodGet) }

// RequirePOST only admits POST requests.
func RequirePOST(next Handler) Handler { return RequireMethods(next, http.MethodPost) }

// RequireSafe only admits GET and HEAD requests.
func RequireSafe(next Handler) Handler {
	return RequireMethods(next, http.MethodGet, http.MethodHead)
}

// CacheControl sets the Cache-Control header before the view runs, so the view
// may still override it.
func CacheControl(next Handler, directives ...string) Handler {
	value := strings.Join(directives, ", ")
	return func(w http.ResponseWriter, r *Request) {
		w.Header().Set("Cache-Control", value)
		next(w, r)
	}
}

// NeverCache forbids caching of the response.
func NeverCache(next Handler) Handler {
	return CacheControl(next, "max-age=0", "no-cache", "no-store", "must-revalidate", "private")
}

// VaryOnHeaders adds the request headers the response depends on to Vary.
func VaryOnHeaders(next Handler, headers ...string) Handler {
	return func(w http.ResponseWriter, r *Request) {
		for _, header := range headers {
			w.Header().Add("Vary", http.CanonicalHeaderKey(header))
		}
		next(w, r)
	}
}

// VaryOnCookie marks the response as depending on the Cookie header.
func VaryOnCookie(next Handler) Handler { return VaryOnHeaders(next, "Cookie") }
