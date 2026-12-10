package admin

import (
	"context"
	"fmt"
	"html"
	"strings"
)

// renderFieldsets renders the configured fieldsets, falling back to the
// read-only value for fields that are not editable in the model form.
func (admin *ModelAdmin) renderFieldsets(ctx context.Context, form adminForm, objectID *int64) (string, error) {
	var builder strings.Builder
	var values map[string]any
	loaded := false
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
			rendered, ok := form.FieldDivWith(field.Name, field.Classes)
			if !ok {
				if !loaded && objectID != nil {
					var err error
					values, err = admin.rowValues(ctx, *objectID)
					if err != nil {
						return "", err
					}
					loaded = true
				}
				rendered = readonlyField(field, values[field.Name])
			}
			builder.WriteString(rendered)
			if field.Description != "" {
				fmt.Fprintf(&builder, `<p class="help">%s</p>`, html.EscapeString(field.Description))
			}
		}
		builder.WriteString(`</fieldset>`)
	}
	for _, message := range form.Errors()[""] {
		fmt.Fprintf(&builder, `<ul class="errorlist nonfield"><li>%s</li></ul>`, html.EscapeString(message))
	}
	return builder.String(), nil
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
