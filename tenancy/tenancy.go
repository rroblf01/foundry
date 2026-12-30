// Package tenancy provides request-scoped tenant helpers for multi-tenant
// Foundry applications.
package tenancy

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/rroblf01/foundry/v3/orm"
)

// Tenant identifies one tenant.
type Tenant struct {
	ID   int64
	Slug string
	Name string
}

// ErrTenantRequired is returned when a required tenant is missing.
var ErrTenantRequired = errors.New("tenancy: tenant is required")

type tenantKey struct{}

// WithTenant stores a tenant in a context.
func WithTenant(ctx context.Context, tenant *Tenant) context.Context {
	return context.WithValue(ctx, tenantKey{}, tenant)
}

// FromContext returns the current tenant.
func FromContext(ctx context.Context) (*Tenant, bool) {
	tenant, ok := ctx.Value(tenantKey{}).(*Tenant)
	return tenant, ok && tenant != nil
}

// ID returns the current tenant id, or zero.
func ID(ctx context.Context) int64 {
	if tenant, ok := FromContext(ctx); ok {
		return tenant.ID
	}
	return 0
}

// Slug returns the current tenant slug, or an empty string.
func Slug(ctx context.Context) string {
	if tenant, ok := FromContext(ctx); ok {
		return tenant.Slug
	}
	return ""
}

// Require returns the current tenant or ErrTenantRequired.
func Require(ctx context.Context) (*Tenant, error) {
	if tenant, ok := FromContext(ctx); ok {
		return tenant, nil
	}
	return nil, ErrTenantRequired
}

// Resolver derives a tenant from a request.
type Resolver func(*http.Request) (*Tenant, error)

// ResolverFunc adapts a function to Resolver.
type ResolverFunc func(*http.Request) (*Tenant, error)

// Resolve implements Resolver.
func (f ResolverFunc) Resolve(r *http.Request) (*Tenant, error) { return f(r) }

// HeaderResolver reads a tenant slug from a header and resolves it with
// lookup. The lookup may return nil, nil when the tenant does not exist.
func HeaderResolver(header string, lookup func(context.Context, string) (*Tenant, error)) Resolver {
	return func(r *http.Request) (*Tenant, error) {
		slug := strings.TrimSpace(r.Header.Get(header))
		if slug == "" {
			return nil, nil
		}
		return lookup(r.Context(), slug)
	}
}

// SubdomainResolver reads the first subdomain below baseDomain.
func SubdomainResolver(baseDomain string, lookup func(context.Context, string) (*Tenant, error)) Resolver {
	baseDomain = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(baseDomain)), ".")
	return func(r *http.Request) (*Tenant, error) {
		host := strings.ToLower(r.Host)
		if index := strings.LastIndex(host, ":"); index > 0 {
			host = host[:index]
		}
		if !strings.HasSuffix(host, "."+baseDomain) {
			return nil, nil
		}
		slug := strings.TrimSuffix(host, "."+baseDomain)
		if slug == "" || strings.Contains(slug, ".") {
			return nil, nil
		}
		return lookup(r.Context(), slug)
	}
}

// MiddlewareOptions configures tenant middleware.
type MiddlewareOptions struct {
	Resolver Resolver
	Required bool
	// ErrorHandler writes the response when a required tenant is missing or
	// the Resolver fails. It defaults to HTTP 400 for a missing tenant and to
	// HTTP 500, without the error text, for a failure.
	ErrorHandler func(http.ResponseWriter, *http.Request, error)
}

// Middleware resolves the tenant and stores it in the request context.
func Middleware(options MiddlewareOptions) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var tenant *Tenant
			var err error
			if options.Resolver != nil {
				tenant, err = options.Resolver(r)
			}
			if err != nil || (options.Required && tenant == nil) {
				status := http.StatusInternalServerError
				if err == nil {
					err = ErrTenantRequired
				}
				if errors.Is(err, ErrTenantRequired) {
					status = http.StatusBadRequest
				}
				if options.ErrorHandler != nil {
					options.ErrorHandler(w, r, err)
				} else {
					message := err.Error()
					if status == http.StatusInternalServerError {
						// Lookup errors can reveal database details.
						message = http.StatusText(status)
					}
					http.Error(w, message, status)
				}
				return
			}
			if tenant != nil {
				r = r.WithContext(WithTenant(r.Context(), tenant))
			}
			next.ServeHTTP(w, r)
		})
	}
}

// Scope filters qs by the current tenant id on field. Without a tenant it
// returns qs unchanged, so callers can decide whether to require one. Use
// ScopeStrict where that would expose the rows of every tenant.
func Scope[T any](ctx context.Context, qs *orm.QuerySet[T], field string) *orm.QuerySet[T] {
	if qs == nil {
		return nil
	}
	if tenant, ok := FromContext(ctx); ok {
		return qs.Filter(field, tenant.ID)
	}
	return qs
}

// ScopeStrict is like Scope but matches no rows without a tenant.
func ScopeStrict[T any](ctx context.Context, qs *orm.QuerySet[T], field string) *orm.QuerySet[T] {
	if qs == nil {
		return nil
	}
	if _, ok := FromContext(ctx); !ok {
		return qs.None()
	}
	return Scope(ctx, qs, field)
}
