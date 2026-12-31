// Package redirectsadmin registers the redirects model in the admin, like the
// RedirectAdmin that django.contrib.redirects ships.
package redirectsadmin

import (
	"context"
	"strings"

	"github.com/rroblf01/foundry/v3/contrib/admin"
	"github.com/rroblf01/foundry/v3/contrib/redirects"
	"github.com/rroblf01/foundry/v3/errs"
	"github.com/rroblf01/foundry/v3/orm"
)

// Register adds redirects to the given admin site; nil selects
// admin.DefaultSite. A model registered earlier is left as it is.
func Register(site *admin.AdminSite) error {
	if site == nil {
		site = admin.DefaultSite
	}
	schema, err := orm.SchemaFor[redirects.Redirect]()
	if err != nil {
		return err
	}
	if _, exists := site.Lookup(schema.AppLabel, strings.ToLower(schema.Name)); exists {
		return nil
	}
	return admin.RegisterWith[redirects.Redirect](site, admin.Options{
		VerboseName:    "redirect",
		ListDisplay:    []string{"OldPath", "NewPath", "Permanent"},
		ListFilter:     []string{"Permanent"},
		SearchFields:   []string{"OldPath", "NewPath"},
		Ordering:       []string{"OldPath"},
		SearchHelpText: "Leave the new path empty to answer 410 Gone.",
	}, admin.TypedHooks[redirects.Redirect]{BeforeSave: validate})
}

func validate(_ context.Context, object *redirects.Redirect, _ bool) error {
	if !strings.HasPrefix(object.OldPath, "/") {
		return errs.NewFieldError("OldPath", "The path must start with a slash, like \"/old/\".")
	}
	return nil
}
