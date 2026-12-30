package forms

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net/url"
	"reflect"
	"strconv"
	"strings"

	"github.com/rroblf01/foundry/v3/errs"
	"github.com/rroblf01/foundry/v3/validators"
)

// Additional field types.
const (
	TypeURL            = "url"
	TypeSlug           = "slug"
	TypeUUID           = "uuid"
	TypeDecimal        = "decimal"
	TypeJSON           = "json"
	TypeMultipleChoice = "multiple_choice"
)

// Widget names accepted by Field.Input.
const (
	InputHidden    = "hidden"
	InputTextarea  = "textarea"
	InputPassword  = "password"
	InputRadio     = "radio"
	InputCheckbox  = "checkboxes"
	selectMultiple = " multiple"
)

// URL is a URL input. A value without a scheme gets "https://".
func URL(name string, opts ...Option) *Field { return newField(TypeURL, name, opts...) }

// Slug accepts letters, numbers, underscores and hyphens.
func Slug(name string, opts ...Option) *Field { return newField(TypeSlug, name, opts...) }

// UUID accepts a UUID.
func UUID(name string, opts ...Option) *Field { return newField(TypeUUID, name, opts...) }

// Decimal is a fixed-point number limited to maxDigits digits, decimalPlaces
// of them after the point. The cleaned value is its text, so no precision is
// lost.
func Decimal(name string, maxDigits, decimalPlaces int, opts ...Option) *Field {
	field := newField(TypeDecimal, name, opts...)
	field.MaxDigits, field.DecimalPlaces = maxDigits, decimalPlaces
	return field
}

// JSON is a textarea holding a JSON document. The cleaned value is a
// json.RawMessage.
func JSON(name string, opts ...Option) *Field { return newField(TypeJSON, name, opts...) }

// MultipleChoiceField selects any number of the choices. The cleaned value is
// a []string.
func MultipleChoiceField(name string, opts ...Option) *Field {
	return newField(TypeMultipleChoice, name, opts...)
}

// Hidden is a text field rendered as a hidden input.
func Hidden(name string, opts ...Option) *Field {
	return Char(name, append([]Option{HiddenInput()}, opts...)...)
}

// HiddenInput renders the field as a hidden input.
func HiddenInput() Option { return func(f *Field) { f.Input = InputHidden } }

// Textarea renders the field as a textarea.
func Textarea() Option { return func(f *Field) { f.Input = InputTextarea } }

// PasswordInput renders the field as a password input.
func PasswordInput() Option { return func(f *Field) { f.Input = InputPassword } }

// RadioSelect renders a choice field as radio buttons.
func RadioSelect() Option { return func(f *Field) { f.Input = InputRadio } }

// CheckboxSelectMultiple renders a multiple choice field as checkboxes.
func CheckboxSelectMultiple() Option { return func(f *Field) { f.Input = InputCheckbox } }

// MinValue rejects smaller numbers and sets the input's min attribute.
func MinValue(limit float64) Option {
	return numberBound("min", limit, validators.MinValue(limit))
}

// MaxValue rejects larger numbers and sets the input's max attribute.
func MaxValue(limit float64) Option {
	return numberBound("max", limit, validators.MaxValue(limit))
}

func numberBound(attribute string, limit float64, validator validators.Validator) Option {
	return func(f *Field) {
		Attrs(map[string]string{attribute: strconv.FormatFloat(limit, 'f', -1, 64)})(f)
		f.Validators = append(f.Validators, Validator(validator))
	}
}

// addCleanError records the error of a Clean hook. An *errs.ValidationError
// attaches its messages to fields, any other error to the form.
func (f *Form) addCleanError(err error) {
	var validation *errs.ValidationError
	if !errors.As(err, &validation) {
		f.AddError(errorMessage(f.ctx, err))
		return
	}
	for field, messages := range validation.FieldMessages() {
		for _, message := range messages {
			f.AddFieldError(field, translate(f.ctx, message))
		}
	}
	for _, message := range validation.Messages() {
		f.AddError(translate(f.ctx, message))
	}
}

// errorMessage translates a validator error, keeping its parameters.
func errorMessage(ctx context.Context, err error) string {
	var failure *validators.Error
	if errors.As(err, &failure) && len(failure.Args) > 0 {
		return fmt.Sprintf(translate(ctx, failure.Message), failure.Args...)
	}
	return translate(ctx, err.Error())
}

// cleanExtra validates the field types declared in this file.
func (f *Field) cleanExtra(ctx context.Context, raw []string, trimmed string) (any, string) {
	if f.Type == TypeMultipleChoice {
		selected := []string{}
		for _, value := range raw {
			if value == "" {
				continue
			}
			if !f.hasChoice(value) {
				return nil, translate(ctx, "Select a valid choice.")
			}
			selected = append(selected, value)
		}
		if f.Required && len(selected) == 0 {
			return nil, translate(ctx, "This field is required.")
		}
		return selected, ""
	}
	if trimmed == "" {
		if f.Required {
			return nil, translate(ctx, "This field is required.")
		}
		if f.Type == TypeDecimal || f.Type == TypeJSON {
			return nil, ""
		}
		return "", ""
	}
	if f.MaxLength > 0 && len([]rune(trimmed)) > f.MaxLength {
		return nil, fmt.Sprintf(translate(ctx, "Ensure this value has at most %d characters."), f.MaxLength)
	}
	var err error
	switch f.Type {
	case TypeURL:
		if !strings.Contains(trimmed, "://") {
			trimmed = "https://" + trimmed
		}
		err = validators.URL(trimmed)
	case TypeSlug:
		err = validators.Slug(trimmed)
	case TypeUUID:
		err = validators.UUID(trimmed)
		if err == nil {
			trimmed = canonicalUUID(trimmed)
		}
	case TypeDecimal:
		if _, parseErr := strconv.ParseFloat(trimmed, 64); parseErr != nil || strings.ContainsAny(trimmed, "eEnNiI") {
			return nil, translate(ctx, "Enter a number.")
		}
		if f.MaxDigits > 0 {
			err = validators.Decimal(f.MaxDigits, f.DecimalPlaces)(trimmed)
		}
	case TypeJSON:
		if !json.Valid([]byte(trimmed)) {
			return nil, translate(ctx, "Enter a valid JSON.")
		}
		return json.RawMessage(trimmed), ""
	}
	if err != nil {
		return nil, errorMessage(ctx, err)
	}
	return trimmed, ""
}

func canonicalUUID(value string) string {
	value = strings.ToLower(strings.ReplaceAll(value, "-", ""))
	return value[:8] + "-" + value[8:12] + "-" + value[12:16] + "-" + value[16:20] + "-" + value[20:]
}

func (f *Field) hasChoice(value string) bool {
	for _, choice := range f.Choices {
		if choice.Value == value {
			return true
		}
	}
	return false
}

// jsonText renders the initial value of a JSON field.
func jsonText(value any) (string, bool) {
	switch typed := value.(type) {
	case string:
		return typed, true
	case json.RawMessage:
		return string(typed), true
	case []byte:
		return string(typed), true
	}
	rv := reflect.ValueOf(value)
	if !rv.IsValid() || (rv.Kind() == reflect.Pointer && rv.IsNil()) {
		return "", true
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return "", false
	}
	return string(encoded), true
}

// renderChoiceInputs renders radio buttons or checkboxes.
func renderChoiceInputs(field *Field, choices []Choice, values []string, name, id, kind string) string {
	var builder strings.Builder
	fmt.Fprintf(&builder, `<div id="%s">`, html.EscapeString(id))
	for index, choice := range choices {
		checked := ""
		for _, value := range values {
			if value == choice.Value {
				checked = " checked"
				break
			}
		}
		itemID := html.EscapeString(id + "_" + strconv.Itoa(index))
		fmt.Fprintf(&builder, `<div><label for="%s"><input type="%s" id="%s" name="%s" value="%s"%s%s> %s</label></div>`,
			itemID, kind, itemID, html.EscapeString(name), html.EscapeString(choice.Value), checked,
			renderAttrs(field), html.EscapeString(choice.Label))
	}
	builder.WriteString(`</div>`)
	return builder.String()
}

// lookup returns the submitted values of a field, preferring the prefixed
// name that SetPrefix renders.
func (f *Form) lookup(values url.Values, name string) []string {
	if f.prefix != "" {
		if found, ok := values[f.prefix+"-"+name]; ok {
			return found
		}
	}
	return values[name]
}
