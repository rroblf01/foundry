package saas

import (
	"context"
	"strings"

	"github.com/rroblf01/foundry/v3/orm"
)

type tenantKey struct{}

// WithTenant attaches the current tenant slug to a request context.
func WithTenant(ctx context.Context, slug string) context.Context {
	return context.WithValue(ctx, tenantKey{}, strings.ToLower(strings.TrimSpace(slug)))
}

// TenantFrom returns the tenant slug stored in ctx.
func TenantFrom(ctx context.Context) string {
	value, _ := ctx.Value(tenantKey{}).(string)
	return value
}

// scopedProjects applies the tenant filter used by the admin hook.
func scopedProjects(ctx context.Context, qs *orm.QuerySet[Project]) *orm.QuerySet[Project] {
	if slug := TenantFrom(ctx); slug != "" {
		return qs.Filter("Tenant__Slug", slug)
	}
	return qs
}
