package views

import (
	"errors"
	"slices"

	"github.com/rroblf01/foundry/v3/errs"
	"github.com/rroblf01/foundry/v3/forms"
)

// showValidation attaches a validation failure from saving to the form, so the
// view can render it instead of failing. It reports false for other errors.
func showValidation(form *forms.Form, err error) bool {
	var validation *errs.ValidationError
	if !errors.As(err, &validation) {
		return false
	}
	current := form.Errors()
	known := make(map[string]bool)
	for _, field := range form.Fields() {
		known[field.Name] = true
	}
	for _, message := range validation.Messages() {
		if !slices.Contains(current[""], message) {
			form.AddError(message)
		}
	}
	for field, messages := range validation.FieldMessages() {
		for _, message := range messages {
			target := field
			if !known[target] {
				target = ""
			}
			if slices.Contains(form.Errors()[target], message) {
				continue
			}
			if target == "" {
				form.AddError(message)
			} else {
				form.AddFieldError(target, message)
			}
		}
	}
	return true
}
