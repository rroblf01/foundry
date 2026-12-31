package flatpages

import (
	"net/http"

	"github.com/rroblf01/foundry/v3/internal/notfound"
	"github.com/rroblf01/foundry/v3/web"
)

// FallbackMiddleware serves a flat page when the application answers 404 to a
// GET or HEAD request, like Django's FlatpageFallbackMiddleware, so no
// catch-all route is needed. Place it after the authentication middleware so
// that LoginRequired pages see the user. A nil lookup selects DefaultLookup.
func FallbackMiddleware(lookup Lookup) func(http.Handler) http.Handler {
	if lookup == nil {
		lookup = DefaultLookup
	}
	view := View(lookup)
	return func(next http.Handler) http.Handler {
		return notfound.Fallback(next, func(w http.ResponseWriter, r *http.Request) bool {
			// A failed lookup keeps the application's own 404 page.
			if page, err := lookup(r.Context(), r.URL.Path); err != nil || page == nil {
				return false
			}
			notfound.DropErrorHeaders(w.Header())
			view(w, &web.Request{Request: r, Params: map[string]string{}})
			return true
		})
	}
}
