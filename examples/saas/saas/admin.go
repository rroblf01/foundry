package saas

import (
	"context"
	"fmt"

	"github.com/rroblf01/foundry/v3/contrib/admin"
	"github.com/rroblf01/foundry/v3/orm"
)

func init() {
	_ = admin.Register[Tenant](admin.Options{
		VerboseName:  "Tenants",
		ListDisplay:  []string{"Name", "Slug"},
		SearchFields: []string{"Name", "=Slug"},
		Ordering:     []string{"Name"},
	})
	_ = admin.RegisterWith[Project](admin.DefaultSite, admin.Options{
		VerboseName:  "Projects",
		ListDisplay:  []string{"Name", "Active", "Tenant"},
		ListFilter:   []string{"Active", "Tenant"},
		SearchFields: []string{"Name"},
		Ordering:     []string{"Name"},
		GetListDisplay: func(ctx context.Context) []string {
			if TenantFrom(ctx) != "" {
				return []string{"Name", "Active"}
			}
			return nil
		},
	}, admin.TypedHooks[Project]{
		GetQueryset: scopedProjects,
		GetSearchResults: func(ctx context.Context, qs *orm.QuerySet[Project], term string) *orm.QuerySet[Project] {
			return scopedProjects(ctx, qs).Filter("Name__icontains", term)
		},
	})
}

// TenantURLs returns a small dashboard that explains the active tenant.
func TenantURLs() string {
	return fmt.Sprintf("tenant=%s", TenantFrom(context.Background()))
}
