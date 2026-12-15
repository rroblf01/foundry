package admin

import (
	"fmt"
	"html"
	"strconv"
	"strings"

	"github.com/rroblf01/foundry/v3/contrib/auth"
	"github.com/rroblf01/foundry/v3/forms"
	"github.com/rroblf01/foundry/v3/orm"
	"github.com/rroblf01/foundry/v3/web"
)

func radioWidget(field orm.SchemaField, values []string, name, id string) string {
	selected := ""
	if len(values) > 0 {
		selected = values[0]
	}
	var builder strings.Builder
	builder.WriteString(`<div class="radio" id="`)
	builder.WriteString(html.EscapeString(id))
	builder.WriteString(`">`)
	for i, choice := range field.Choices {
		optionID := id + "_" + strings.ReplaceAll(choice.Value, " ", "_") + "_" + strconv.Itoa(i)
		builder.WriteString(`<label for="`)
		builder.WriteString(html.EscapeString(optionID))
		builder.WriteString(`"><input type="radio" id="`)
		builder.WriteString(html.EscapeString(optionID))
		builder.WriteString(`" name="`)
		builder.WriteString(html.EscapeString(name))
		builder.WriteString(`" value="`)
		builder.WriteString(html.EscapeString(choice.Value))
		builder.WriteString(`"`)
		if choice.Value == selected {
			builder.WriteString(` checked`)
		}
		builder.WriteString(`> `)
		builder.WriteString(html.EscapeString(choice.Label))
		builder.WriteString(`</label>`)
	}
	builder.WriteString(`</div>`)
	return builder.String()
}

func filterSelectWidget(choices []forms.Choice, values []string, name, id string, vertical bool) string {
	selected := make(map[string]bool, len(values))
	for _, value := range values {
		selected[value] = true
	}
	size := 10
	if len(choices) > 0 && len(choices) < size {
		size = len(choices)
	}
	if size < 4 {
		size = 4
	}
	class := "filter-horizontal"
	if vertical {
		class = "filter-vertical"
	}
	var builder strings.Builder
	fmt.Fprintf(&builder, `<select id="%s" name="%s" multiple class="%s" size="%d">`,
		html.EscapeString(id), html.EscapeString(name), class, size)
	for _, choice := range choices {
		builder.WriteString(`<option value="`)
		builder.WriteString(html.EscapeString(choice.Value))
		builder.WriteString(`"`)
		if selected[choice.Value] {
			builder.WriteString(` selected`)
		}
		builder.WriteString(`>`)
		builder.WriteString(html.EscapeString(choice.Label))
		builder.WriteString(`</option>`)
	}
	builder.WriteString(`</select>`)
	return builder.String()
}

func optionBool(value *bool, fallback bool) bool {
	if value == nil {
		return fallback
	}
	return *value
}

func (admin *ModelAdmin) saveButtons(r *web.Request, user *auth.User, objectID *int64) string {
	var builder strings.Builder
	builder.WriteString(`<div class="form-buttons">`)
	if optionBool(admin.Options.ShowSave, true) {
		builder.WriteString(`<button class="button" type="submit">` + html.EscapeString(siteText(r.Context(), "Save")) + `</button>`)
	}
	if objectID != nil && admin.Options.SaveAs {
		builder.WriteString(`<button class="button secondary" type="submit" name="_saveasnew" value="1">` +
			html.EscapeString(siteText(r.Context(), "Save as new")) + `</button>`)
	}
	if optionBool(admin.Options.ShowSaveAndContinue, true) {
		builder.WriteString(`<button class="button secondary" type="submit" name="_continue" value="1">` +
			html.EscapeString(siteText(r.Context(), "Save and continue")) + `</button>`)
	}
	if optionBool(admin.Options.ShowSaveAndAddAnother, true) {
		builder.WriteString(`<button class="button secondary" type="submit" name="_addanother" value="1">` +
			html.EscapeString(siteText(r.Context(), "Save and add another")) + `</button>`)
	}
	if optionBool(admin.Options.ShowClose, true) {
		builder.WriteString(`<a class="button secondary" href="` + html.EscapeString(listPath(admin)) + `">` +
			html.EscapeString(siteText(r.Context(), "Cancel")) + `</a>`)
	}
	builder.WriteString(`</div>`)
	return builder.String()
}

func prepopulatedScript(fields map[string][]string) string {
	if len(fields) == 0 {
		return ""
	}
	var builder strings.Builder
	builder.WriteString(`<script>(function(){var form=document.currentScript.closest("form");if(!form)return;`)
	for target, sources := range fields {
		builder.WriteString(`(function(){var target=form.elements[`)
		builder.WriteString(strconv.Quote(target))
		builder.WriteString(`];if(!target)return;var sources=[`)
		for i, source := range sources {
			if i > 0 {
				builder.WriteString(",")
			}
			builder.WriteString(strconv.Quote(source))
		}
		builder.WriteString(`];function slug(v){return v.toLowerCase().replace(/[^a-z0-9]+/g,"-").replace(/^-+|-+$/g,"");}function update(){if(target.value)return;var parts=[];sources.forEach(function(n){var el=form.elements[n];if(el)parts.push(el.value||"");});target.value=slug(parts.join(" "));}sources.forEach(function(n){var el=form.elements[n];if(el)el.addEventListener("input",update);});})();`)
	}
	builder.WriteString(`})();</script>`)
	return builder.String()
}
