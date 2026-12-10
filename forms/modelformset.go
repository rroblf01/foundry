package forms

import (
	"context"
	"fmt"

	"github.com/rroblf01/foundry/errs"
	"github.com/rroblf01/foundry/files"
)

// ModelFormSet is a formset of ModelForms. It is the basic building block for
// admin inlines.
type ModelFormSet[T any] struct {
	*FormSet

	models  []*ModelForm[T]
	include []string
	lastErr error

	// Storage and UploadTo are applied to every model form when saving.
	Storage  files.Storage
	UploadTo string
}

// NewModelFormSet creates count model forms with the given prefix.
func NewModelFormSet[T any](prefix string, count int, include ...string) (*ModelFormSet[T], error) {
	formset := &ModelFormSet[T]{include: append([]string(nil), include...)}
	formset.FormSet = NewFormSet(prefix, func() *Form {
		form, err := NewModelForm[T](formset.include...)
		if err != nil {
			formset.lastErr = err
			return New()
		}
		formset.models = append(formset.models, form)
		return form.Form
	}, count)
	if formset.lastErr != nil {
		return nil, formset.lastErr
	}
	formset.beforeBind = func() { formset.models = nil }
	return formset, nil
}

// ModelForms returns the model forms in form order.
func (fs *ModelFormSet[T]) ModelForms() []*ModelForm[T] { return fs.models }

// Save validates the formset and creates every non-deleted object.
func (fs *ModelFormSet[T]) Save(ctx context.Context) ([]*T, error) {
	if !fs.IsValid() {
		validation := &errs.ValidationError{}
		for _, message := range fs.ManagementErrors() {
			validation.Add("", "%s", message)
		}
		for _, form := range fs.Forms() {
			for field, messages := range form.Errors() {
				for _, message := range messages {
					validation.Add(field, "%s", message)
				}
			}
		}
		return nil, validation
	}
	if len(fs.models) != len(fs.forms) {
		return nil, fmt.Errorf("forms: model formset is out of sync (%d forms, %d models)",
			len(fs.forms), len(fs.models))
	}
	out := make([]*T, 0, len(fs.models))
	for index, form := range fs.models {
		if fs.Deleted(index) {
			continue
		}
		form.Storage = fs.Storage
		form.UploadTo = fs.UploadTo
		model := new(T)
		if err := form.Save(ctx, model); err != nil {
			return nil, err
		}
		out = append(out, model)
	}
	return out, nil
}
