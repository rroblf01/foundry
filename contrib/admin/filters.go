package admin

import (
	"context"
	"html"
	"strconv"
	"strings"
)

type filterChoice struct {
	Value string
	Label string
}

func (admin *ModelAdmin) filterChoices(ctx context.Context, name string) []filterChoice {
	field, ok := admin.Field(name)
	if !ok {
		return nil
	}
	switch field.Type {
	case "BooleanField":
		return []filterChoice{{Value: "", Label: "All"}, {Value: "true", Label: "Yes"}, {Value: "false", Label: "No"}}
	case "":
		return nil
	}
	if len(field.Choices) > 0 {
		choices := make([]filterChoice, 0, len(field.Choices)+1)
		choices = append(choices, filterChoice{Value: "", Label: "All"})
		for _, choice := range field.Choices {
			choices = append(choices, filterChoice{Value: choice.Value, Label: choice.Label})
		}
		return choices
	}
	if field.TargetTable != "" {
		site := admin.Site
		if site == nil {
			site = DefaultSite
		}
		for _, candidate := range site.Registered() {
			if candidate.Schema.Table != field.TargetTable {
				continue
			}
			columns := candidate.ListDisplayFor(ctx)
			rows, _, err := candidate.listRows(ctx, listQuery{
				Limit:   200,
				Columns: columns,
			})
			if err != nil {
				return nil
			}
			choices := make([]filterChoice, 0, len(rows)+1)
			choices = append(choices, filterChoice{Value: "", Label: "All"})
			for _, row := range rows {
				value := strconv.FormatInt(toInt64(row["__id"]), 10)
				label := value
				if len(columns) > 0 {
					label = candidate.displayColumn(columns[0], row[columns[0]])
				}
				choices = append(choices, filterChoice{Value: value, Label: label})
			}
			return choices
		}
	}
	return nil
}

func (admin *ModelAdmin) renderFilter(ctx context.Context, name, current string) string {
	choices := admin.filterChoices(ctx, name)
	if len(choices) == 0 {
		return `<input type="text" class="filter-text" name="` + html.EscapeString(name) + `" aria-label="` +
			html.EscapeString(name) + `" value="` +
			html.EscapeString(current) + `" placeholder="` + html.EscapeString(name) + `">`
	}
	var builder strings.Builder
	builder.WriteString(`<select class="filter-select" data-auto-submit="1" name="`)
	builder.WriteString(html.EscapeString(name))
	builder.WriteString(`" aria-label="`)
	builder.WriteString(html.EscapeString(name))
	builder.WriteString(`">`)
	for _, choice := range choices {
		builder.WriteString(`<option value="`)
		builder.WriteString(html.EscapeString(choice.Value))
		builder.WriteString(`"`)
		if choice.Value == current {
			builder.WriteString(` selected`)
		}
		builder.WriteString(`>`)
		builder.WriteString(html.EscapeString(choice.Label))
		builder.WriteString(`</option>`)
	}
	builder.WriteString(`</select>`)
	return builder.String()
}
