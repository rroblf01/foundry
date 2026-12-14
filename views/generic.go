package views

import (
	"errors"
	"net/http"

	"github.com/rroblf01/foundry/v3/orm"
	"github.com/rroblf01/foundry/v3/templates"
	"github.com/rroblf01/foundry/v3/web"
)

// ListView renders a queryset as object_list.
func ListView[T any](name string, queryset func(*web.Request) *orm.QuerySet[T]) web.Handler {
	return func(w http.ResponseWriter, r *web.Request) {
		if queryset == nil {
			web.ServerError(w, r, errNoQueryset)
			return
		}
		items, err := queryset(r).All(r.Context())
		if err != nil {
			web.ServerError(w, r, err)
			return
		}
		Render(w, r, name, templates.D{"object_list": items})
	}
}

// DetailView fetches one object and renders it as object.
func DetailView[T any](name string, fetch func(*web.Request) (*T, error)) web.Handler {
	return func(w http.ResponseWriter, r *web.Request) {
		if fetch == nil {
			web.ServerError(w, r, errNoQueryset)
			return
		}
		object, err := fetch(r)
		if !GetObjectOr404(w, r, err) {
			return
		}
		Render(w, r, name, templates.D{"object": object})
	}
}

var errNoQueryset = errors.New("views: missing queryset or fetch function")
