// Package sites implements Django's sites framework: a Site model and a
// request-scoped current site.
package sites

import (
	"context"
	"net/http"
	"strings"

	"github.com/rroblf01/foundry/v3/migrations"
	"github.com/rroblf01/foundry/v3/orm"
)

// Site is one public site served by the application.
type Site struct {
	orm.Model
	Domain string `foundry:"CharField,max_length=100,column=domain"`
	Name   string `foundry:"CharField,max_length=50,column=name"`
}

// Meta sets the Django-compatible table name.
func (Site) Meta() orm.Meta { return orm.Meta{TableName: "django_site", Ordering: []string{"ID"}} }

// String returns the domain.
func (s Site) String() string { return s.Domain }

// Importing the package makes "migrate" create the table.
func init() {
	_ = orm.TryRegister[Site]()
	if schema, err := orm.SchemaFor[Site](); err == nil {
		migrations.RegisterModelPrerequisite(schema)
	}
}

type contextKey struct{}

// WithSite stores the current site in a context.
func WithSite(ctx context.Context, site *Site) context.Context {
	return context.WithValue(ctx, contextKey{}, site)
}

// FromContext returns the current site.
func FromContext(ctx context.Context) (*Site, bool) {
	site, ok := ctx.Value(contextKey{}).(*Site)
	return site, ok && site != nil
}

// MiddlewareOptions configures current-site resolution.
type MiddlewareOptions struct {
	// Lookup resolves a host to a site. It defaults to an exact domain query.
	Lookup func(context.Context, string) (*Site, error)
	// Required rejects requests without a matching site with HTTP 400.
	Required bool
}

// Middleware resolves the current site from the request host and stores it in
// the request context. A site already present in the context wins.
func Middleware(options MiddlewareOptions) func(http.Handler) http.Handler {
	lookup := options.Lookup
	if lookup == nil {
		lookup = func(ctx context.Context, domain string) (*Site, error) {
			return orm.Objects[Site]().Filter("Domain", domain).First(ctx)
		}
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if _, ok := FromContext(r.Context()); ok {
				next.ServeHTTP(w, r)
				return
			}
			host := Host(r)
			site, err := lookup(r.Context(), host)
			if err != nil {
				site = nil
			}
			if site == nil && options.Required {
				http.Error(w, "Site not found", http.StatusBadRequest)
				return
			}
			if site != nil {
				r = r.WithContext(WithSite(r.Context(), site))
			}
			next.ServeHTTP(w, r)
		})
	}
}

// Host returns the request host without its port.
func Host(r *http.Request) string {
	host := strings.ToLower(strings.TrimSpace(r.Host))
	if index := strings.LastIndex(host, ":"); index > 0 && !strings.Contains(host[index:], "]") {
		host = host[:index]
	}
	return host
}
