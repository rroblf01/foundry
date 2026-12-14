package admin

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"strconv"
	"strings"

	"github.com/rroblf01/foundry/v3/web"
)

// autocompleteWidget renders a searchable relationship widget. The hidden
// inputs keep the normal form field names and values, so server-side
// validation and saving are unchanged.
func (admin *ModelAdmin) autocompleteWidget(ctx context.Context, fieldName string, multiple bool, values []string, name, id string) string {
	target := admin.targetAdmin(fieldName)
	prefix := "/admin/"
	if admin.Site != nil {
		prefix = admin.Site.Prefix()
	}
	url := fmt.Sprintf("%sautocomplete/?app=%s&model=%s&field=%s",
		prefix, html.EscapeString(admin.AppLabel), html.EscapeString(strings.ToLower(admin.Name)),
		html.EscapeString(fieldName))
	rootID := id + "_autocomplete"
	listID := id + "_options"

	var builder strings.Builder
	fmt.Fprintf(&builder, `<div class="autocomplete" id="%s" data-url="%s" data-field="%s" data-multiple="%s">`,
		html.EscapeString(rootID), html.EscapeString(url), html.EscapeString(name), boolString(multiple))
	builder.WriteString(`<div class="autocomplete-selected">`)
	seen := make(map[string]bool, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		label := value
		if target != nil {
			label = target.autocompleteLabel(ctx, value)
		}
		fmt.Fprintf(&builder, `<span class="autocomplete-item"><span>%s</span><input type="hidden" name="%s" value="%s"><button type="button" class="autocomplete-remove">×</button></span>`,
			html.EscapeString(label), html.EscapeString(name), html.EscapeString(value))
	}
	builder.WriteString(`</div>`)
	fmt.Fprintf(&builder, `<input type="text" class="autocomplete-input" id="%s" list="%s" autocomplete="off">`,
		html.EscapeString(id), html.EscapeString(listID))
	fmt.Fprintf(&builder, `<datalist id="%s"></datalist></div>`, html.EscapeString(listID))
	fmt.Fprintf(&builder, `<script>(function(){var root=document.getElementById(%q);if(!root||root.dataset.ready)return;root.dataset.ready="1";var input=root.querySelector(".autocomplete-input"),list=root.querySelector("datalist"),selected=root.querySelector(".autocomplete-selected"),multiple=root.dataset.multiple==="1",field=root.dataset.field,url=root.dataset.url;input.addEventListener("input",function(){if(!input.value){list.innerHTML="";return;}fetch(url+"&term="+encodeURIComponent(input.value)).then(function(r){return r.json();}).then(function(data){list.innerHTML="";(data.results||[]).forEach(function(item){var option=document.createElement("option");option.value=item.text;option.dataset.id=item.id;list.appendChild(option);});});});input.addEventListener("change",function(){var text=input.value,option=null;for(var i=0;i<list.options.length;i++){if(list.options[i].value===text){option=list.options[i];break;}}if(!option)return;if(!multiple){selected.innerHTML="";}else{var hidden=selected.querySelector('input[type=hidden][value="'+option.dataset.id+'"]');if(hidden)return;}var item=document.createElement("span");item.className="autocomplete-item";var label=document.createElement("span");label.textContent=text;var value=document.createElement("input");value.type="hidden";value.name=field;value.value=option.dataset.id;var remove=document.createElement("button");remove.type="button";remove.className="autocomplete-remove";remove.textContent="×";remove.addEventListener("click",function(){item.remove();});item.appendChild(label);item.appendChild(value);item.appendChild(remove);selected.appendChild(item);input.value="";list.innerHTML="";});})();</script>`,
		rootID)
	return builder.String()
}

func boolString(value bool) string {
	if value {
		return "1"
	}
	return "0"
}

func (admin *ModelAdmin) targetAdmin(fieldName string) *ModelAdmin {
	table := ""
	for _, field := range admin.Schema.Fields {
		if field.Name == fieldName {
			table = field.TargetTable
			break
		}
	}
	if table == "" {
		for _, relation := range admin.Schema.ManyToMany {
			if relation.Name == fieldName {
				table = relation.TargetTable
				break
			}
		}
	}
	if table == "" {
		return nil
	}
	site := admin.Site
	if site == nil {
		site = DefaultSite
	}
	for _, candidate := range site.Registered() {
		if candidate.Schema.Table == table {
			return candidate
		}
	}
	return nil
}

func (target *ModelAdmin) autocompleteLabel(ctx context.Context, id string) string {
	pk := primaryKeyName(target.Schema)
	rows, _, err := target.listRows(ctx, listQuery{
		Filters: map[string]string{pk: id},
		Limit:   1,
		Columns: target.ListDisplayFor(ctx),
	})
	if err != nil || len(rows) == 0 {
		return id
	}
	label := ""
	display := target.ListDisplayFor(ctx)
	if len(display) > 0 {
		label = target.displayColumn(display[0], rows[0][display[0]])
	}
	if label == "" || label == "-" {
		label = displayValue(rows[0]["__id"])
	}
	if label == "" {
		return id
	}
	return label
}

type autocompleteResult struct {
	ID   string `json:"id"`
	Text string `json:"text"`
}

type autocompleteResponse struct {
	Results    []autocompleteResult `json:"results"`
	Pagination struct {
		More bool `json:"more"`
	} `json:"pagination"`
}

func autocompleteView(w http.ResponseWriter, r *web.Request) {
	user, ok := staffUser(w, r)
	if !ok {
		return
	}
	query := r.URL.Query()
	source, found := siteFrom(r.Context()).Lookup(query.Get("app"), query.Get("model"))
	if !found {
		web.NotFound(w, r)
		return
	}
	if !user.IsSuperuser {
		allowed, err := user.HasPerm(r.Context(), "view_"+strings.ToLower(source.Name))
		if err != nil {
			web.ServerError(w, r, err)
			return
		}
		if !allowed {
			web.PermissionDenied(w, r)
			return
		}
	}
	fieldName := query.Get("field")
	enabled := false
	for _, name := range source.Options.AutocompleteFields {
		if name == fieldName {
			enabled = true
			break
		}
	}
	if !enabled {
		web.BadRequest(w, r, "This field does not use autocomplete.")
		return
	}
	target := source.targetAdmin(fieldName)
	if target == nil {
		web.BadRequest(w, r, "The related model is not registered in the admin.")
		return
	}
	ctx := r.Context()
	searchFields := target.SearchFieldsFor(ctx)
	if len(searchFields) == 0 {
		web.BadRequest(w, r, "The related admin has no SearchFields.")
		return
	}
	limit := 20
	if raw := query.Get("limit"); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil && parsed > 0 {
			limit = parsed
		}
	}
	if limit > 100 {
		limit = 100
	}
	rows, _, err := target.listRows(r.Context(), listQuery{
		Search:  query.Get("term"),
		Limit:   limit,
		Columns: target.ListDisplayFor(ctx),
	})
	if err != nil {
		web.ServerError(w, r, err)
		return
	}
	response := autocompleteResponse{Results: make([]autocompleteResult, 0, len(rows))}
	for _, row := range rows {
		id := toInt64(row["__id"])
		if id <= 0 {
			continue
		}
		text := ""
		display := target.ListDisplayFor(ctx)
		if len(display) > 0 {
			text = target.displayColumn(display[0], row[display[0]])
		}
		if text == "" || text == "-" {
			text = strconv.FormatInt(id, 10)
		}
		response.Results = append(response.Results, autocompleteResult{
			ID: strconv.FormatInt(id, 10), Text: text,
		})
	}
	response.Pagination.More = len(rows) >= limit
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(response)
}
