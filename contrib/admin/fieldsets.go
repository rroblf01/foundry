package admin

import (
	"context"
	"fmt"
	"html"
	"strings"
)

// renderFields renders the configured fieldsets or the flat field list.
func (admin *ModelAdmin) renderFields(ctx context.Context, form adminForm, objectID *int64) (string, error) {
	loader := &readonlyLoader{admin: admin, ctx: ctx, objectID: objectID}
	if len(admin.Options.Fieldsets) == 0 {
		return admin.renderFlatFields(form, loader)
	}
	var builder strings.Builder
	for _, fieldset := range admin.Options.Fieldsets {
		builder.WriteString(`<fieldset class="module aligned`)
		if fieldset.Classes != "" {
			builder.WriteString(` `)
			builder.WriteString(html.EscapeString(fieldset.Classes))
		}
		builder.WriteString(`">`)
		if fieldset.Name != "" {
			fmt.Fprintf(&builder, `<h2>%s</h2>`, html.EscapeString(fieldset.Name))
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
		builder.WriteString(`</fieldset>`)
	}
	writeNonFieldErrors(&builder, form)
	return builder.String(), nil
}

func (admin *ModelAdmin) renderFlatFields(form adminForm, loader *readonlyLoader) (string, error) {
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
	for _, name := range admin.Options.ReadOnlyFields {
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

func (admin *ModelAdmin) renderField(form adminForm, loader *readonlyLoader, field Field) (string, error) {
	rendered, ok := form.FieldDivWith(field.Name, field.Classes)
	if !ok {
		value, err := loader.value(field.Name)
		if err != nil {
			return "", err
		}
		rendered = readonlyField(field, value)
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

func writeNonFieldErrors(builder *strings.Builder, form adminForm) {
	for _, message := range form.Errors()[""] {
		fmt.Fprintf(builder, `<ul class="errorlist nonfield"><li>%s</li></ul>`, html.EscapeString(message))
	}
}

func readonlyField(field Field, value any) string {
	text := displayValue(value)
	if text == "" {
		text = "-"
	}
	var builder strings.Builder
	builder.WriteString(`<div class="form-row readonly`)
	if field.Classes != "" {
		builder.WriteString(` `)
		builder.WriteString(html.EscapeString(field.Classes))
	}
	builder.WriteString(`">`)
	fmt.Fprintf(&builder, `<label>%s</label><div class="readonly">%s</div></div>`,
		html.EscapeString(field.Name), html.EscapeString(text))
	return builder.String()
}
