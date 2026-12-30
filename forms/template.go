package forms

import (
	"html"
	"strings"
)

// The methods below make forms render directly in templates, as in Django:
// {{ form }}, {{ form.as_p }}, {% for field in form %} and {{ form.email }}.

// TemplateHTML renders {{ form }}.
func (f *Form) TemplateHTML() string { return f.AsDiv() }

// TemplateSafe lists the methods whose result is markup.
func (f *Form) TemplateSafe(name string) bool {
	switch name {
	case "AsDiv", "AsP", "AsUl", "AsTable", "NonFieldErrors", "String":
		return true
	}
	return false
}

// TemplateItems yields the bound fields for {% for field in form %}.
func (f *Form) TemplateItems() []any {
	f.Errors()
	fields := f.BoundFields()
	items := make([]any, len(fields))
	for i, field := range fields {
		items[i] = field
	}
	return items
}

// TemplateAttr resolves {{ form.fieldname }} to its bound field.
func (f *Form) TemplateAttr(name string) (any, bool) {
	for _, field := range f.fields {
		if field.Name == name {
			f.Errors()
			return f.boundField(field), true
		}
	}
	for _, field := range f.fields {
		if strings.EqualFold(strings.ReplaceAll(field.Name, "_", ""), strings.ReplaceAll(name, "_", "")) {
			f.Errors()
			return f.boundField(field), true
		}
	}
	return nil, false
}

// IsBound reports whether data was bound to the form.
func (f *Form) IsBound() bool { return f.bound }

// IsMultipart reports whether the form needs multipart/form-data.
func (f *Form) IsMultipart() bool { return f.Enctype() == "multipart/form-data" }

// HiddenFields returns the bound fields rendered as hidden inputs.
func (f *Form) HiddenFields() []BoundField { return f.fieldsByVisibility(true) }

// VisibleFields returns the bound fields that are not hidden.
func (f *Form) VisibleFields() []BoundField { return f.fieldsByVisibility(false) }

func (f *Form) fieldsByVisibility(hidden bool) []BoundField {
	var out []BoundField
	for _, field := range f.BoundFields() {
		if field.IsHidden == hidden {
			out = append(out, field)
		}
	}
	return out
}

// TemplateHTML renders {{ field }} as its widget.
func (b BoundField) TemplateHTML() string { return b.Widget }

// TemplateSafe lists the attributes that are markup.
func (b BoundField) TemplateSafe(name string) bool { return name == "Widget" || name == "LabelTag" }

// HelpText is Django's name for Help.
func (b BoundField) HelpText() string { return b.Help }

// TemplateHTML renders {{ form.media }}.
func (m Media) TemplateHTML() string { return m.Render() }

// hiddenInput renders a hidden input, one per value.
func hiddenInput(values []string, name, id string) string {
	if len(values) == 0 {
		values = []string{""}
	}
	var builder strings.Builder
	for _, value := range values {
		builder.WriteString(`<input type="hidden" id="` + html.EscapeString(id) + `" name="` +
			html.EscapeString(name) + `" value="` + html.EscapeString(value) + `">`)
	}
	return builder.String()
}
