package admin

import (
	"context"
	"fmt"
	"html"
	"strconv"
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
	for index := 0; index < len(fieldsets); {
		fieldset := fieldsets[index]
		if fieldsetHasClass(fieldset.Classes, "tab") {
			end := index + 1
			for end < len(fieldsets) && fieldsetHasClass(fieldsets[end].Classes, "tab") {
				end++
			}
			baseID := "admin-tabs-" + sanitizeID(admin.Key) + "-" + strconv.Itoa(index)
			rendered, err := admin.renderTabGroup(fieldsets[index:end], form, loader, baseID)
			if err != nil {
				return "", err
			}
			builder.WriteString(rendered)
			index = end
			continue
		}
		rendered, err := admin.renderFieldsetMarkup(fieldset, form, loader, true)
		if err != nil {
			return "", err
		}
		builder.WriteString(rendered)
		index++
	}
	writeNonFieldErrors(&builder, form)
	return builder.String(), nil
}

func fieldsetHasClass(classes, name string) bool {
	for _, token := range strings.Fields(strings.ToLower(classes)) {
		if token == name {
			return true
		}
	}
	return false
}

func sanitizeID(value string) string {
	var builder strings.Builder
	for _, r := range strings.ToLower(value) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			builder.WriteRune(r)
		} else if builder.Len() > 0 {
			builder.WriteByte('-')
		}
	}
	out := strings.Trim(builder.String(), "-")
	if out == "" {
		return "admin"
	}
	return out
}

func (admin *ModelAdmin) renderTabGroup(fieldsets []Fieldset, form Form, loader *readonlyLoader, baseID string) (string, error) {
	var builder strings.Builder
	builder.WriteString(`<div class="admin-tabs" data-admin-tabs="1">`)
	builder.WriteString(`<div class="tab-nav" role="tablist" aria-label="Form sections">`)
	for index, fieldset := range fieldsets {
		label := fieldset.Name
		if label == "" {
			label = fmt.Sprintf("Tab %d", index+1)
		}
		selected := "false"
		tabindex := "-1"
		if index == 0 {
			selected = "true"
			tabindex = "0"
		}
		fmt.Fprintf(&builder, `<button type="button" role="tab" id="%s-tab-%d" aria-controls="%s-panel-%d" aria-selected="%s" tabindex="%s">%s</button>`,
			html.EscapeString(baseID), index, html.EscapeString(baseID), index, selected, tabindex, html.EscapeString(label))
	}
	builder.WriteString(`</div><div class="tab-panels">`)
	for index, fieldset := range fieldsets {
		fmt.Fprintf(&builder, `<section class="tab-panel" role="tabpanel" id="%s-panel-%d" aria-labelledby="%s-tab-%d" tabindex="0">`,
			html.EscapeString(baseID), index, html.EscapeString(baseID), index)
		markup, err := admin.renderFieldsetMarkup(fieldset, form, loader, false)
		if err != nil {
			return "", err
		}
		builder.WriteString(markup)
		builder.WriteString(`</section>`)
	}
	builder.WriteString(`</div></div>`)
	return builder.String(), nil
}

func (admin *ModelAdmin) renderFieldsetMarkup(fieldset Fieldset, form Form, loader *readonlyLoader, includeTitle bool) (string, error) {
	var builder strings.Builder
	collapsible := fieldsetHasClass(fieldset.Classes, "collapse")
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
	if fieldset.Name != "" && includeTitle {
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
	return builder.String(), nil
}

func (admin *ModelAdmin) renderFlatFields(form Form, loader *readonlyLoader) (string, error) {
	var builder strings.Builder
	builder.WriteString(`<fieldset class="module aligned">`)
	if len(admin.Options.Fields) > 0 {
		for _, name := range admin.fieldOrder {
			rendered, err := admin.renderField(form, loader, Field{Name: name})
			if err != nil {
				return "", err
			}
			builder.WriteString(rendered)
		}
		writeNonFieldErrors(&builder, form)
		builder.WriteString(`</fieldset>`)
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
	builder.WriteString(`</fieldset>`)
	return builder.String(), nil
}

func (admin *ModelAdmin) renderField(form Form, loader *readonlyLoader, field Field) (string, error) {
	rendered, ok := form.FieldDivWith(field.Name, field.Classes)
	if !ok {
		value, err := loader.value(field.Name)
		if err != nil {
			return "", err
		}
		if value, err = admin.readonlyValue(loader.ctx, field.Name, value); err != nil {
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
	text := admin.displayColumn(field.Name, value)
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

const fieldsetCSS = `.module.wide{max-width:none}.module.extrapretty{border-color:var(--admin-border);background:var(--admin-card)}
.module>summary{list-style:none}.module>summary::-webkit-details-marker{display:none}.module>summary::before{content:"▸";display:inline-block;margin-right:.45rem;transition:transform .15s}
.module[open]>summary::before{transform:rotate(90deg)}
.tab-panel>.module{border:0;box-shadow:none;padding:0;margin:0}`

const tabsCSS = `.admin-tabs{margin:0 0 1.15rem}
.admin-tabs .tab-nav{display:flex;gap:.2rem;flex-wrap:wrap;border-bottom:1px solid var(--admin-border);margin:0 0 .85rem}
.admin-tabs [role=tab]{appearance:none;background:transparent;color:var(--admin-muted);border:0;border-bottom:2px solid transparent;padding:.55rem .85rem;margin-bottom:-1px;font:inherit;font-size:.88rem;font-weight:650;cursor:pointer;border-radius:6px 6px 0 0}
.admin-tabs [role=tab]:hover{color:var(--admin-fg);background:var(--admin-hover)}
.admin-tabs [role=tab][aria-selected=true]{color:var(--admin-accent);border-bottom-color:var(--admin-accent);font-weight:800}
.admin-tabs .tab-panel{padding-top:.1rem;outline:none}
.admin-tabs[data-enhanced="1"] .tab-panel[hidden]{display:none}`

const adminTabsJS = `<script>(function(){document.querySelectorAll('[data-admin-tabs]').forEach(function(root){var tabs=[].slice.call(root.querySelectorAll('[role=tab]'));var panels=[].slice.call(root.querySelectorAll('[role=tabpanel]'));if(!tabs.length)return;root.setAttribute('data-enhanced','1');function activate(index,focus){tabs.forEach(function(tab,i){var selected=i===index;tab.setAttribute('aria-selected',selected?'true':'false');tab.tabIndex=selected?0:-1;if(panels[i])panels[i].hidden=!selected;});if(focus)tabs[index].focus();}tabs.forEach(function(tab,i){tab.addEventListener('click',function(){activate(i,false);});tab.addEventListener('keydown',function(event){var next=null;if(event.key==='ArrowRight')next=(i+1)%tabs.length;else if(event.key==='ArrowLeft')next=(i-1+tabs.length)%tabs.length;else if(event.key==='Home')next=0;else if(event.key==='End')next=tabs.length-1;if(next!==null){event.preventDefault();activate(next,true);}});});activate(0,false);})})();</script>`
