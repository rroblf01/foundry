// Package redirects implements Django's redirects framework: a Redirect model
// and middleware that serves permanent or temporary redirects.
package redirects

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/rroblf01/foundry/v3/errs"
	"github.com/rroblf01/foundry/v3/migrations"
	"github.com/rroblf01/foundry/v3/orm"
)

// Redirect maps an old path to a new path. An empty NewPath marks the old path
// as gone for good (410), as in Django.
type Redirect struct {
	orm.Model
	OldPath   string    `foundry:"CharField,max_length=200,unique,column=old_path"`
	NewPath   string    `foundry:"CharField,max_length=200,blank,column=new_path"`
	Permanent bool      `foundry:"BooleanField,default=true,column=permanent"`
	Created   time.Time `foundry:"DateTimeField,auto_now_add,column=created"`
}

// Meta sets the Django-compatible table name.
func (Redirect) Meta() orm.Meta {
	return orm.Meta{TableName: "django_redirect", Ordering: []string{"ID"}}
}

// Importing the package makes "migrate" create the table.
func init() {
	_ = orm.TryRegister[Redirect]()
	if schema, err := orm.SchemaFor[Redirect](); err == nil {
		migrations.RegisterModelPrerequisite(schema)
	}
}

// String returns the redirect as "old ---> new".
func (r Redirect) String() string { return r.OldPath + " ---> " + r.NewPath }

// Lookup resolves an old path. It returns (nil, nil) when no redirect matches.
type Lookup func(context.Context, string) (*Redirect, error)

// Middleware returns a handler that redirects known GET/HEAD paths.
func Middleware(lookup Lookup) func(http.Handler) http.Handler {
	if lookup == nil {
		lookup = func(ctx context.Context, path string) (*Redirect, error) {
			redirect, err := orm.Objects[Redirect]().Filter("OldPath", path).First(ctx)
			if errors.Is(err, errs.ErrDoesNotExist) {
				return nil, nil
			}
			return redirect, err
		}
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet && r.Method != http.MethodHead {
				next.ServeHTTP(w, r)
				return
			}
			path := r.URL.Path
			candidates := []string{path}
			if strings.HasSuffix(path, "/") {
				candidates = append(candidates, strings.TrimSuffix(path, "/"))
			} else {
				candidates = append(candidates, path+"/")
			}
			for _, candidate := range candidates {
				redirect, err := lookup(r.Context(), candidate)
				if err != nil {
					http.Error(w, "Redirect lookup failed", http.StatusInternalServerError)
					return
				}
				if redirect == nil || redirect.NewPath == path {
					continue
				}
				if redirect.NewPath == "" {
					http.Error(w, "Gone", http.StatusGone)
					return
				}
				target := redirect.NewPath
				if r.URL.RawQuery != "" {
					target += "?" + r.URL.RawQuery
				}
				status := http.StatusFound
				if redirect.Permanent {
					status = http.StatusMovedPermanently
				}
				http.Redirect(w, r, target, status)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
