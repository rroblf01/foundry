// Package flatpagesadmin registers the flat pages model in the admin, like the
// FlatPageAdmin that django.contrib.flatpages ships.
package flatpagesadmin

import (
	"context"
	"regexp"
	"strings"

	"github.com/rroblf01/foundry/v3/contrib/admin"
	"github.com/rroblf01/foundry/v3/contrib/flatpages"
	"github.com/rroblf01/foundry/v3/errs"
	"github.com/rroblf01/foundry/v3/orm"
)

var urlPattern = regexp.MustCompile(`^/[-\w/.~]*$`)

// Register adds flat pages to the given admin site; nil selects
// admin.DefaultSite. A model registered earlier is left as it is.
func Register(site *admin.AdminSite) error {
	if site == nil {
		site = admin.DefaultSite
	}
	schema, err := orm.SchemaFor[flatpages.FlatPage]()
	if err != nil {
		return err
	}
	if _, exists := site.Lookup(schema.AppLabel, strings.ToLower(schema.Name)); exists {
		return nil
	}
	return admin.RegisterWith[flatpages.FlatPage](site, admin.Options{
		VerboseName:  "flat page",
		ListDisplay:  []string{"URL", "Title"},
		ListFilter:   []string{"LoginRequired"},
		SearchFields: []string{"URL", "Title"},
		Ordering:     []string{"URL"},
		Fieldsets: []admin.Fieldset{
			{Fields: []admin.Field{{Name: "URL"}, {Name: "Title"}, {Name: "Content"}}},
			{Name: "Advanced options", Classes: "collapse", Fields: []admin.Field{{Name: "LoginRequired"}, {Name: "TemplateName"}}},
		},
		ViewOnSite: func(object any) string {
			if page, ok := object.(*flatpages.FlatPage); ok {
				return page.URL
			}
			return ""
		},
	}, admin.TypedHooks[flatpages.FlatPage]{BeforeSave: validate})
}

func validate(_ context.Context, object *flatpages.FlatPage, _ bool) error {
	if !urlPattern.MatchString(object.URL) {
		return errs.NewFieldError("URL", "Enter a path starting with a slash, using only letters, numbers, dots, underscores, dashes, slashes and tildes.")
	}
	return nil
}
