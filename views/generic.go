package views

import (
	"errors"
	"net/http"
	"reflect"
	"strings"

	"github.com/rroblf01/foundry/v3/orm"
	"github.com/rroblf01/foundry/v3/templates"
	"github.com/rroblf01/foundry/v3/web"
)

// ListView renders a queryset as object_list and, as in Django, as
// <model>_list. extra adds more context, like get_context_data.
func ListView[T any](name string, queryset func(*web.Request) *orm.QuerySet[T], extra ...func(*web.Request) templates.D) web.Handler {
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
		Render(w, r, name, withExtra(r, named[T](templates.D{"object_list": items}), extra))
	}
}

// DetailView fetches one object and renders it as object and as <model>. extra
// adds more context, like get_context_data.
func DetailView[T any](name string, fetch func(*web.Request) (*T, error), extra ...func(*web.Request) templates.D) web.Handler {
	return func(w http.ResponseWriter, r *web.Request) {
		if fetch == nil {
			web.ServerError(w, r, errNoQueryset)
			return
		}
		object, err := fetch(r)
		if !GetObjectOr404(w, r, err) {
			return
		}
		Render(w, r, name, withExtra(r, named[T](templates.D{"object": object}), extra))
	}
}

// named repeats object and object_list under Django's model-based names.
func named[T any](data templates.D) templates.D {
	model := strings.ToLower(reflect.TypeFor[T]().Name())
	if model == "" {
		return data
	}
	if object, ok := data["object"]; ok {
		data[model] = object
	}
	if items, ok := data["object_list"]; ok {
		data[model+"_list"] = items
	}
	return data
}

func withExtra(r *web.Request, data templates.D, extra []func(*web.Request) templates.D) templates.D {
	for _, build := range extra {
		if build == nil {
			continue
		}
		for key, value := range build(r) {
			data[key] = value
		}
	}
	return data
}

var errNoQueryset = errors.New("views: missing queryset or fetch function")
