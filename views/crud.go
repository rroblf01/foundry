package views

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/rroblf01/foundry/v3/forms"
	"github.com/rroblf01/foundry/v3/orm"
	"github.com/rroblf01/foundry/v3/templates"
	"github.com/rroblf01/foundry/v3/web"
)

// ModelFormFactory builds a fresh ModelForm for every request.
type ModelFormFactory[T any] func() (*forms.ModelForm[T], error)

// CreateViewOptions configures CreateView.
type CreateViewOptions[T any] struct {
	Template string
	Form     ModelFormFactory[T]

	// SuccessURL builds the redirect target after a successful save.
	SuccessURL func(*web.Request, *T) string

	// Context adds extra template values.
	Context func(*web.Request) templates.D
}

// CreateView renders and saves a new model from a ModelForm. On GET it renders
// the empty form; on POST it validates, saves and redirects to SuccessURL.
func CreateView[T any](options CreateViewOptions[T]) web.Handler {
	return func(w http.ResponseWriter, r *web.Request) {
		if options.Template == "" || options.Form == nil || options.SuccessURL == nil {
			web.ServerError(w, r, errsImproperlyConfigured("views: CreateView needs Template, Form and SuccessURL"))
			return
		}
		form, err := options.Form()
		if err != nil {
			web.ServerError(w, r, err)
			return
		}
		defer form.Close()
		form.SetContext(r.Context())
		ctx := templates.D{"form": form}
		if options.Context != nil {
			for key, value := range options.Context(r) {
				ctx[key] = value
			}
		}
		if r.Method == http.MethodPost {
			if err := bindForm(form, r.Request); err != nil {
				web.BindError(w, r, err, err.Error())
				return
			}
			if form.IsValid() {
				var model T
				err := form.Save(r.Context(), &model)
				if err == nil {
					Redirect(w, r, options.SuccessURL(r, &model), false)
					return
				}
				if !showValidation(form.Form, err) {
					web.ServerError(w, r, err)
					return
				}
			}
		}
		Render(w, r, options.Template, ctx)
	}
}

// UpdateViewOptions configures UpdateView.
type UpdateViewOptions[T any] struct {
	Template   string
	Fetch      func(*web.Request) (*T, error)
	Form       ModelFormFactory[T]
	SuccessURL func(*web.Request, *T) string
	Context    func(*web.Request) templates.D
}

// UpdateView loads an existing object, binds a ModelForm with its initial
// values and saves changes on POST.
func UpdateView[T any](options UpdateViewOptions[T]) web.Handler {
	return func(w http.ResponseWriter, r *web.Request) {
		if options.Template == "" || options.Fetch == nil || options.Form == nil || options.SuccessURL == nil {
			web.ServerError(w, r, errsImproperlyConfigured("views: UpdateView needs Template, Fetch, Form and SuccessURL"))
			return
		}
		object, err := options.Fetch(r)
		if !GetObjectOr404(w, r, err) {
			return
		}
		form, err := options.Form()
		if err != nil {
			web.ServerError(w, r, err)
			return
		}
		defer form.Close()
		form.SetContext(r.Context())
		if err := form.SetInitialModel(r.Context(), object); err != nil {
			web.ServerError(w, r, err)
			return
		}
		ctx := named[T](templates.D{"form": form, "object": object})
		if options.Context != nil {
			for key, value := range options.Context(r) {
				ctx[key] = value
			}
		}
		if r.Method == http.MethodPost {
			if err := bindForm(form, r.Request); err != nil {
				web.BindError(w, r, err, err.Error())
				return
			}
			if form.IsValid() {
				err := form.Save(r.Context(), object)
				if err == nil {
					Redirect(w, r, options.SuccessURL(r, object), false)
					return
				}
				if !showValidation(form.Form, err) {
					web.ServerError(w, r, err)
					return
				}
			}
		}
		Render(w, r, options.Template, ctx)
	}
}

// DeleteViewOptions configures DeleteView.
type DeleteViewOptions[T any] struct {
	Template   string
	Fetch      func(*web.Request) (*T, error)
	SuccessURL func(*web.Request, *T) string
	Context    func(*web.Request) templates.D
}

// DeleteView renders a confirmation page on GET and deletes the object on
// POST before redirecting to SuccessURL.
func DeleteView[T any](options DeleteViewOptions[T]) web.Handler {
	return func(w http.ResponseWriter, r *web.Request) {
		if options.Template == "" || options.Fetch == nil || options.SuccessURL == nil {
			web.ServerError(w, r, errsImproperlyConfigured("views: DeleteView needs Template, Fetch and SuccessURL"))
			return
		}
		object, err := options.Fetch(r)
		if !GetObjectOr404(w, r, err) {
			return
		}
		if r.Method == http.MethodPost {
			if err := orm.Delete(r.Context(), object); err != nil {
				web.ServerError(w, r, err)
				return
			}
			Redirect(w, r, options.SuccessURL(r, object), false)
			return
		}
		ctx := named[T](templates.D{"object": object})
		if options.Context != nil {
			for key, value := range options.Context(r) {
				ctx[key] = value
			}
		}
		Render(w, r, options.Template, ctx)
	}
}

// FormViewOptions configures FormView.
type FormViewOptions struct {
	Template   string
	Form       func() *forms.Form
	SuccessURL func(*web.Request) string
	OnValid    func(context.Context, *forms.Form) error
	Context    func(*web.Request) templates.D
}

// FormView renders a plain form and runs OnValid on successful submission.
func FormView(options FormViewOptions) web.Handler {
	return func(w http.ResponseWriter, r *web.Request) {
		if options.Template == "" || options.Form == nil {
			web.ServerError(w, r, errsImproperlyConfigured("views: FormView needs Template and Form"))
			return
		}
		form := options.Form()
		defer form.Close()
		form.SetContext(r.Context())
		ctx := templates.D{"form": form}
		if options.Context != nil {
			for key, value := range options.Context(r) {
				ctx[key] = value
			}
		}
		if r.Method == http.MethodPost {
			if err := bindForm(form, r.Request); err != nil {
				web.BindError(w, r, err, err.Error())
				return
			}
			if form.IsValid() {
				var err error
				if options.OnValid != nil {
					err = options.OnValid(r.Context(), form)
				}
				switch {
				case err != nil:
					if !showValidation(form, err) {
						web.ServerError(w, r, err)
						return
					}
				case options.SuccessURL != nil:
					Redirect(w, r, options.SuccessURL(r), false)
					return
				default:
					ctx["submitted"] = true
				}
			}
		}
		Render(w, r, options.Template, ctx)
	}
}

func errsImproperlyConfigured(message string) error {
	return errors.New(message)
}

func bindForm(form interface {
	BindRequest(*http.Request) error
	BindStreamingRequest(*http.Request) error
}, r *http.Request) error {
	if strings.HasPrefix(strings.ToLower(r.Header.Get("Content-Type")), "multipart/form-data") {
		return form.BindStreamingRequest(r)
	}
	return form.BindRequest(r)
}
