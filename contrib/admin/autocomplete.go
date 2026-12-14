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
	listID := id + "_suggestions"
	statusID := id + "_status"

	var builder strings.Builder
	fmt.Fprintf(&builder, `<div class="autocomplete" id="%s" data-url="%s" data-field="%s" data-multiple="%s">`,
		html.EscapeString(rootID), html.EscapeString(url), html.EscapeString(name), boolString(multiple))
	builder.WriteString(`<div class="autocomplete-selected" role="list">`)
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
		fmt.Fprintf(&builder, `<span class="autocomplete-item"><span>%s</span><input type="hidden" name="%s" value="%s"><button type="button" class="autocomplete-remove" aria-label="Remove %s">×</button></span>`,
			html.EscapeString(label), html.EscapeString(name), html.EscapeString(value), html.EscapeString(label))
	}
	builder.WriteString(`</div>`)
	fmt.Fprintf(&builder, `<div class="autocomplete-control"><input type="text" class="autocomplete-input" id="%s" role="combobox" aria-autocomplete="list" aria-expanded="false" aria-controls="%s" aria-describedby="%s" autocomplete="off">`,
		html.EscapeString(id), html.EscapeString(listID), html.EscapeString(statusID))
	fmt.Fprintf(&builder, `<ul class="autocomplete-suggestions" id="%s" role="listbox" hidden></ul>`, html.EscapeString(listID))
	fmt.Fprintf(&builder, `<span class="autocomplete-status" id="%s" role="status" aria-live="polite"></span></div></div>`, html.EscapeString(statusID))
	fmt.Fprintf(&builder, `<script>(function(){var root=document.getElementById(%q);if(!root||root.dataset.ready)return;root.dataset.ready="1";var input=root.querySelector(".autocomplete-input"),list=root.querySelector(".autocomplete-suggestions"),selected=root.querySelector(".autocomplete-selected"),status=root.querySelector(".autocomplete-status"),multiple=root.dataset.multiple==="1",field=root.dataset.field,url=root.dataset.url,active=-1,controller=null,timer=null;function close(){list.hidden=true;list.innerHTML="";active=-1;input.setAttribute("aria-expanded","false");input.removeAttribute("aria-activedescendant");}function choose(item){if(!item)return;var id=item.dataset.id,text=item.textContent;if(!multiple){selected.innerHTML="";}else{var existing=selected.querySelector('input[type=hidden][value="'+id+'"]');if(existing){input.value="";close();return;}}var row=document.createElement("span");row.className="autocomplete-item";var label=document.createElement("span");label.textContent=text;var hidden=document.createElement("input");hidden.type="hidden";hidden.name=field;hidden.value=id;var remove=document.createElement("button");remove.type="button";remove.className="autocomplete-remove";remove.setAttribute("aria-label","Remove "+text);remove.textContent="×";remove.addEventListener("click",function(){row.remove();});row.appendChild(label);row.appendChild(hidden);row.appendChild(remove);selected.appendChild(row);input.value="";close();input.focus();}function render(data){var results=data.results||[];list.innerHTML="";if(results.length===0){status.textContent="No results";close();return;}results.forEach(function(item,index){var option=document.createElement("li");option.id=field+"-option-"+index;option.setAttribute("role","option");option.dataset.id=item.id;option.textContent=item.text;option.addEventListener("mousedown",function(event){event.preventDefault();choose(option);});list.appendChild(option);});list.hidden=false;input.setAttribute("aria-expanded","true");status.textContent=data.pagination&&data.pagination.more?"More results available":"";}function highlight(index){var options=list.querySelectorAll("[role=option]");if(!options.length)return;if(index<0)index=options.length-1;if(index>=options.length)index=0;options.forEach(function(option,position){option.setAttribute("aria-selected",position===index?"true":"false");});active=index;input.setAttribute("aria-activedescendant",options[index].id);options[index].scrollIntoView({block:"nearest"});}function search(){var term=input.value.trim();if(!term){status.textContent="";close();return;}if(controller)controller.abort();controller=new AbortController();status.textContent="Searching…";fetch(url+"&limit=20&term="+encodeURIComponent(term),{signal:controller.signal}).then(function(response){if(!response.ok)throw new Error("autocomplete");return response.json();}).then(render).catch(function(error){if(error.name!=="AbortError"){status.textContent="Search failed";close();}});}input.addEventListener("input",function(){clearTimeout(timer);timer=setTimeout(search,150);});input.addEventListener("keydown",function(event){var options=list.querySelectorAll("[role=option]");if(event.key==="ArrowDown"){event.preventDefault();highlight(active+1);}else if(event.key==="ArrowUp"){event.preventDefault();highlight(active-1);}else if(event.key==="Enter"){if(active>=0){event.preventDefault();choose(options[active]);}}else if(event.key==="Escape"){close();}else if(event.key==="Tab"){close();}});input.addEventListener("blur",function(){setTimeout(close,150);});selected.addEventListener("click",function(event){var button=event.target.closest(".autocomplete-remove");if(button)button.parentElement.remove();});})();</script>`,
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
