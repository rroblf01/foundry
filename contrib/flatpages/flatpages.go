// Package flatpages implements Django's flatpages framework: simple
// database-backed pages served by URL.
package flatpages

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/rroblf01/foundry/v3/contrib/auth"
	"github.com/rroblf01/foundry/v3/errs"
	"github.com/rroblf01/foundry/v3/migrations"
	"github.com/rroblf01/foundry/v3/orm"
	"github.com/rroblf01/foundry/v3/templates"
	"github.com/rroblf01/foundry/v3/views"
	"github.com/rroblf01/foundry/v3/web"
)

// FlatPage is a static page addressed by URL.
type FlatPage struct {
	orm.Model
	URL           string `foundry:"CharField,max_length=200,unique,column=url"`
	Title         string `foundry:"CharField,max_length=200,column=title"`
	Content       string `foundry:"TextField,blank,column=content"`
	TemplateName  string `foundry:"CharField,max_length=100,blank,default=flatpages/default.html,column=template_name"`
	LoginRequired bool   `foundry:"BooleanField,default=false,column=login_required"`
}

// Meta sets the Django-compatible table name.
func (FlatPage) Meta() orm.Meta {
	return orm.Meta{TableName: "django_flatpage", Ordering: []string{"ID"}}
}

// String returns the page as "url -- title".
func (p FlatPage) String() string { return p.URL + " -- " + p.Title }

// Importing the package makes "migrate" create the table.
func init() {
	_ = orm.TryRegister[FlatPage]()
	if schema, err := orm.SchemaFor[FlatPage](); err == nil {
		migrations.RegisterModelPrerequisite(schema)
	}
}

// Lookup resolves a URL. Returning (nil, nil) means no page exists.
type Lookup func(context.Context, string) (*FlatPage, error)

// View serves a flat page by request path. It renders page.TemplateName with
// the flatpage in the context.
func View(lookup Lookup) web.Handler {
	if lookup == nil {
		lookup = DefaultLookup
	}
	return func(w http.ResponseWriter, r *web.Request) {
		page, err := lookup(r.Context(), r.URL.Path)
		if err != nil {
			web.ServerError(w, r, err)
			return
		}
		if page == nil {
			web.NotFound(w, r)
			return
		}
		if page.LoginRequired {
			if _, ok := auth.CurrentUser(r); !ok {
				http.Redirect(w, r.Request, "/accounts/login/?next="+r.URL.Path, http.StatusFound)
				return
			}
		}
		templateName := page.TemplateName
		if strings.TrimSpace(templateName) == "" {
			templateName = "flatpages/default.html"
		}
		views.Render(w, r, templateName, templates.D{"flatpage": page})
	}
}

// DefaultLookup queries FlatPage by URL, trying trailing-slash variants.
func DefaultLookup(ctx context.Context, path string) (*FlatPage, error) {
	candidates := []string{path}
	if strings.HasSuffix(path, "/") {
		candidates = append(candidates, strings.TrimSuffix(path, "/"))
	} else {
		candidates = append(candidates, path+"/")
	}
	for _, candidate := range candidates {
		page, err := orm.Objects[FlatPage]().Filter("URL", candidate).First(ctx)
		if errors.Is(err, errs.ErrDoesNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		return page, nil
	}
	return nil, nil
}
