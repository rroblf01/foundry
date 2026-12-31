// Package sitesadmin registers the sites model in the admin, like the
// SiteAdmin that django.contrib.sites ships.
package sitesadmin

import (
	"context"
	"strings"

	"github.com/rroblf01/foundry/v3/contrib/admin"
	"github.com/rroblf01/foundry/v3/contrib/sites"
	"github.com/rroblf01/foundry/v3/errs"
	"github.com/rroblf01/foundry/v3/orm"
)

// Register adds sites to the given admin site; nil selects admin.DefaultSite.
// A model registered earlier is left as it is.
func Register(site *admin.AdminSite) error {
	if site == nil {
		site = admin.DefaultSite
	}
	schema, err := orm.SchemaFor[sites.Site]()
	if err != nil {
		return err
	}
	if _, exists := site.Lookup(schema.AppLabel, strings.ToLower(schema.Name)); exists {
		return nil
	}
	return admin.RegisterWith[sites.Site](site, admin.Options{
		VerboseName:  "site",
		ListDisplay:  []string{"Domain", "Name"},
		SearchFields: []string{"Domain", "Name"},
		Ordering:     []string{"Domain"},
	}, admin.TypedHooks[sites.Site]{BeforeSave: validate})
}

func validate(ctx context.Context, object *sites.Site, _ bool) error {
	if strings.ContainsAny(object.Domain, " \t\r\n/") {
		return errs.NewFieldError("Domain", "Enter a host name without spaces or slashes.")
	}
	object.Domain = strings.ToLower(object.Domain)
	duplicate, err := orm.Objects[sites.Site]().Filter("Domain", object.Domain).Exclude("ID", object.ID).Exists(ctx)
	if err != nil {
		return err
	}
	if duplicate {
		return errs.NewFieldError("Domain", "A site with this domain already exists.")
	}
	return nil
}
