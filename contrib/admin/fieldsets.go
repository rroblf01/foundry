package admin

import (
	"context"
	"fmt"
	"html"
	"strings"
)

// renderFields renders the configured fieldsets or the flat field list.
func (admin *ModelAdmin) renderFields(ctx context.Context, form Form, objectID *int64) (string, error) {
	return admin.renderFieldsWith(ctx, form, objectID, admin.Options.Fieldsets)
}

// renderFieldsWith renders an explicit fieldset list, used by GetFieldsets.
func (admin *ModelAdmin) renderFieldsWith(ctx context.Context, form Form, objectID *int64, fieldsets []Fieldset) (string, error) {
	loader := &readonlyLoader{admin: admin, ctx: ctx, objectID: objectID}
	if len(fieldsets) == 0 {
		return admin.renderFlatFields(form, loader)
	}
	var builder strings.Builder
	for _, fieldset := range fieldsets {
		collapsible := strings.Contains(strings.ToLower(fieldset.Classes), "collapse")
		if collapsible {
			builder.WriteString(`<details class="module aligned`)
		} else {
			builder.WriteString(`<fieldset class="module aligned`)
		}
		if fieldset.Classes != "" {
			builder.WriteString(` `)
			builder.WriteString(html.EscapeString(fieldset.Classes))
		}
		builder.WriteString(`">`)
		if fieldset.Name != "" {
			if collapsible {
				fmt.Fprintf(&builder, `<summary>%s</summary>`, html.EscapeString(fieldset.Name))
			} else {
				fmt.Fprintf(&builder, `<h2>%s</h2>`, html.EscapeString(fieldset.Name))
			}
		}
		if fieldset.Description != "" {
			fmt.Fprintf(&builder, `<div class="description">%s</div>`, html.EscapeString(fieldset.Description))
		}
		for _, field := range fieldset.Fields {
			if admin.exclude[field.Name] {
				continue
			}
			rendered, err := admin.renderField(form, loader, field)
			if err != nil {
				return "", err
			}
			builder.WriteString(rendered)
		}
		if collapsible {
			builder.WriteString(`</details>`)
		} else {
			builder.WriteString(`</fieldset>`)
		}
	}
	writeNonFieldErrors(&builder, form)
	return builder.String(), nil
}

func (admin *ModelAdmin) renderFlatFields(form Form, loader *readonlyLoader) (string, error) {
	var builder strings.Builder
	if len(admin.Options.Fields) > 0 {
		for _, name := range admin.fieldOrder {
			rendered, err := admin.renderField(form, loader, Field{Name: name})
			if err != nil {
				return "", err
			}
			builder.WriteString(rendered)
		}
		writeNonFieldErrors(&builder, form)
		return builder.String(), nil
	}
	builder.WriteString(form.AsDiv())
	for _, name := range admin.ReadonlyFieldsFor(loader.ctx) {
		if admin.exclude[name] {
			continue
		}
		rendered, err := admin.renderField(form, loader, Field{Name: name})
		if err != nil {
			return "", err
		}
		builder.WriteString(rendered)
	}
	return builder.String(), nil
}

func (admin *ModelAdmin) renderField(form Form, loader *readonlyLoader, field Field) (string, error) {
	rendered, ok := form.FieldDivWith(field.Name, field.Classes)
	if !ok {
		value, err := loader.value(field.Name)
		if err != nil {
			return "", err
		}
		rendered = admin.readonlyField(field, value)
	}
	if field.Description != "" {
		rendered += `<p class="help">` + html.EscapeString(field.Description) + `</p>`
	}
	return rendered, nil
}

type readonlyLoader struct {
	admin    *ModelAdmin
	ctx      context.Context
	objectID *int64
	values   map[string]any
	loaded   bool
}

func (l *readonlyLoader) value(name string) (any, error) {
	if l.objectID == nil {
		return nil, nil
	}
	if !l.loaded {
		values, err := l.admin.rowValues(l.ctx, *l.objectID)
		if err != nil {
			return nil, err
		}
		l.values = values
		l.loaded = true
	}
	return l.values[name], nil
}

func writeNonFieldErrors(builder *strings.Builder, form Form) {
	for _, message := range form.Errors()[""] {
		fmt.Fprintf(builder, `<ul class="errorlist nonfield"><li>%s</li></ul>`, html.EscapeString(message))
	}
}

func (admin *ModelAdmin) readonlyField(field Field, value any) string {
	text := admin.displayFieldValue(field.Name, value)
	label := field.Name
	if schemaField, ok := admin.Field(field.Name); ok && schemaField.VerboseName != "" {
		label = schemaField.VerboseName
	}
	var builder strings.Builder
	builder.WriteString(`<div class="form-row readonly`)
	if field.Classes != "" {
		builder.WriteString(` `)
		builder.WriteString(html.EscapeString(field.Classes))
	}
	builder.WriteString(`">`)
	fmt.Fprintf(&builder, `<label>%s</label><div class="readonly">%s</div></div>`,
		html.EscapeString(label), html.EscapeString(text))
	return builder.String()
}
