package views

import (
	"fmt"
	"net/http"
	"reflect"
	"strconv"
	"strings"

	"github.com/rroblf01/foundry/v3/errs"
	"github.com/rroblf01/foundry/v3/forms"
	"github.com/rroblf01/foundry/v3/orm"
	"github.com/rroblf01/foundry/v3/templates"
	"github.com/rroblf01/foundry/v3/web"
)

// CRUDTemplates names the four templates used by CRUD. Empty entries default
// to "<namespace>/list.html", "<namespace>/detail.html",
// "<namespace>/form.html" and "<namespace>/confirm_delete.html".
type CRUDTemplates struct {
	List   string
	Detail string
	Form   string
	Delete string
}

// CRUDOptions configures the generic model CRUD router.
type CRUDOptions[T any] struct {
	// Namespace names the generated routes (<namespace>:list, :detail,
	// :create, :update, :delete) and the default template directory.
	Namespace string

	// Queryset returns the base query for the list view.
	Queryset func(*web.Request) *orm.QuerySet[T]
	// Fetch loads one object. When nil, ID/LookupField from LookupParam is
	// queried directly.
	Fetch func(*web.Request) (*T, error)

	LookupField     string
	LookupParam     string
	LookupConverter string // "int" (default), "slug", "uuid" or "str"

	// PerPage controls list pagination. Zero uses 20; a negative value
	// disables pagination.
	PerPage int

	// SearchFields enables a simple case-insensitive OR search over the
	// listed model fields using the ?q= query parameter. The term is exposed
	// to templates as "q".
	SearchFields []string
	// SearchParam overrides the query parameter name (default "q").
	SearchParam string

	Templates CRUDTemplates

	// Form overrides the ModelForm factory. Nil uses NewModelForm[T]().
	Form func() (*forms.ModelForm[T], error)

	// SuccessURL overrides post-save/delete redirects. By default create
	// redirects to the list, update to the detail page and delete to the list.
	SuccessURL func(*web.Request, *T) string

	// Context adds template values to all four views.
	Context func(*web.Request) templates.D
}

// CRUD builds a complete list/detail/create/update/delete router for T. Mount
// it with foundry.Include or web.Include, for example at "/posts/".
func CRUD[T any](options CRUDOptions[T]) *web.Router {
	namespace := strings.TrimSpace(options.Namespace)
	if namespace == "" {
		name := reflect.TypeOf((*T)(nil)).Elem().Name()
		namespace = strings.ToLower(name)
		if namespace == "" {
			namespace = "crud"
		}
	}
	options.Namespace = namespace
	lookupField := strings.TrimSpace(options.LookupField)
	if lookupField == "" {
		lookupField = "ID"
	}
	lookupParam := strings.TrimSpace(options.LookupParam)
	if lookupParam == "" {
		lookupParam = "id"
	}
	converter := strings.TrimSpace(options.LookupConverter)
	if converter == "" {
		converter = "int"
	}
	listTemplate := options.Templates.List
	if listTemplate == "" {
		listTemplate = namespace + "/list.html"
	}
	detailTemplate := options.Templates.Detail
	if detailTemplate == "" {
		detailTemplate = namespace + "/detail.html"
	}
	formTemplate := options.Templates.Form
	if formTemplate == "" {
		formTemplate = namespace + "/form.html"
	}
	deleteTemplate := options.Templates.Delete
	if deleteTemplate == "" {
		deleteTemplate = namespace + "/confirm_delete.html"
	}
	formFactory := options.Form
	if formFactory == nil {
		formFactory = func() (*forms.ModelForm[T], error) { return forms.NewModelForm[T]() }
	}
	fetch := options.Fetch
	if fetch == nil {
		fetch = defaultCRUDFetch[T](lookupField, lookupParam)
	}
	success := options.SuccessURL
	createSuccess := func(r *web.Request, object *T) string {
		if success != nil {
			return success(r, object)
		}
		return strings.TrimSuffix(r.URL.Path, "add/")
	}
	updateSuccess := func(r *web.Request, object *T) string {
		if success != nil {
			return success(r, object)
		}
		return strings.TrimSuffix(r.URL.Path, "edit/")
	}
	deleteSuccess := func(r *web.Request, object *T) string {
		if success != nil {
			return success(r, object)
		}
		path := r.URL.Path
		suffix := r.Param(lookupParam) + "/delete/"
		if strings.HasSuffix(path, suffix) {
			return strings.TrimSuffix(path, suffix)
		}
		return strings.TrimSuffix(path, "delete/")
	}
	merge := func(r *web.Request, data templates.D) templates.D {
		if options.Context == nil {
			return data
		}
		for key, value := range options.Context(r) {
			if _, exists := data[key]; !exists {
				data[key] = value
			}
		}
		return data
	}

	searchParam := strings.TrimSpace(options.SearchParam)
	if searchParam == "" {
		searchParam = "q"
	}
	listHandler := func(w http.ResponseWriter, r *web.Request) {
		if options.Queryset == nil {
			web.ServerError(w, r, errNoQueryset)
			return
		}
		qs := options.Queryset(r)
		term := strings.TrimSpace(r.URL.Query().Get(searchParam))
		if term != "" && len(options.SearchFields) > 0 {
			var condition *orm.QExpr
			for _, field := range options.SearchFields {
				next := orm.Q(field+"__icontains", term)
				if condition == nil {
					condition = next
				} else {
					condition = condition.Or(next)
				}
			}
			qs = qs.FilterQ(condition)
		}
		ctx := r.Context()
		if options.PerPage < 0 {
			items, err := qs.All(ctx)
			if err != nil {
				web.ServerError(w, r, err)
				return
			}
			Render(w, r, listTemplate, merge(r, named[T](templates.D{
				"object_list":  items,
				"is_paginated": false,
				"page_obj":     nil,
				"paginator":    nil,
				"q":            term,
			})))
			return
		}
		count, err := qs.Count(ctx)
		if err != nil {
			web.ServerError(w, r, err)
			return
		}
		paginator := NewPaginator(int(count), options.PerPage)
		page, err := PageFromRequest(r, paginator)
		if err != nil {
			web.NotFound(w, r)
			return
		}
		offset := int64((page.Number - 1) * paginator.PerPage)
		items, err := qs.Limit(int64(paginator.PerPage)).Offset(offset).All(ctx)
		if err != nil {
			web.ServerError(w, r, err)
			return
		}
		page.Items = items
		Render(w, r, listTemplate, merge(r, named[T](templates.D{
			"object_list":  items,
			"page_obj":     page,
			"paginator":    paginator,
			"is_paginated": paginator.NumPages > 1,
			"q":            term,
		})))
	}
	contextFunc := func(r *web.Request) templates.D {
		return merge(r, templates.D{})
	}
	patterns := []web.Pattern{
		web.Path("", listHandler, namespace+":list"),
		web.Path("add/", CreateView(CreateViewOptions[T]{
			Template: formTemplate, Form: formFactory, SuccessURL: createSuccess, Context: contextFunc,
		}), namespace+":create"),
		web.Path("<"+converter+":"+lookupParam+">/", DetailView(detailTemplate, fetch), namespace+":detail"),
		web.Path("<"+converter+":"+lookupParam+">/edit/", UpdateView(UpdateViewOptions[T]{
			Template: formTemplate, Fetch: fetch, Form: formFactory, SuccessURL: updateSuccess, Context: contextFunc,
		}), namespace+":update"),
		web.Path("<"+converter+":"+lookupParam+">/delete/", DeleteView(DeleteViewOptions[T]{
			Template: deleteTemplate, Fetch: fetch, SuccessURL: deleteSuccess, Context: contextFunc,
		}), namespace+":delete"),
	}
	router, err := web.NewRouter(patterns...)
	if err != nil {
		panic(fmt.Sprintf("views.CRUD: %v", err))
	}
	return router
}

func defaultCRUDFetch[T any](field, param string) func(*web.Request) (*T, error) {
	return func(r *web.Request) (*T, error) {
		raw := r.Param(param)
		if raw == "" {
			return nil, fmt.Errorf("%w: missing %s", errs.ErrDoesNotExist, param)
		}
		canonical := field
		value := any(raw)
		if schema, err := orm.SchemaFor[T](); err == nil {
			for _, candidate := range schema.Fields {
				if candidate.Name == field || strings.EqualFold(candidate.Name, field) {
					canonical = candidate.Name
					if isCRUDIntegerField(candidate.Type) {
						parsed, err := strconv.ParseInt(raw, 10, 64)
						if err != nil {
							return nil, fmt.Errorf("%w: invalid %s", errs.ErrDoesNotExist, param)
						}
						value = parsed
					}
					break
				}
			}
		}
		return orm.Objects[T]().Get(r.Context(), canonical, value)
	}
}

func isCRUDIntegerField(kind string) bool {
	switch kind {
	case "AutoField", "BigAutoField", "IntegerField", "BigIntegerField", "SmallIntegerField",
		"PositiveIntegerField", "PositiveBigIntegerField", "PositiveSmallIntegerField":
		return true
	}
	return false
}
