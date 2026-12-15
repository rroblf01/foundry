package admin

import (
	"context"
	"errors"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"reflect"
	"strconv"
	"strings"
	"time"

	"github.com/rroblf01/foundry/v3/contrib/auth"
	"github.com/rroblf01/foundry/v3/csrf"
	"github.com/rroblf01/foundry/v3/errs"
	"github.com/rroblf01/foundry/v3/messages"
	"github.com/rroblf01/foundry/v3/orm"
	"github.com/rroblf01/foundry/v3/web"
)

// URLs returns the default site's admin URL configuration. Mount it under
// /admin/ with web.Include("admin/", admin.URLs()).
func URLs() *web.Router {
	return DefaultSite.URLs()
}

// URLs returns this site's admin URL configuration. Handlers resolve the site
// from the request, so several sites can be mounted at different prefixes.
func (s *AdminSite) URLs() *web.Router {
	auth.LoginURL = s.Prefix() + "login/"
	ns := s.NamespaceName()
	return web.Patterns(
		web.Path("", s.bind(dashboard), ns+":index"),
		web.Path("login/", s.bind(func(w http.ResponseWriter, r *web.Request) {
			auth.LoginView(w, r)
		}), ns+":login"),
		web.Path("autocomplete/", s.bind(autocompleteView), ns+":autocomplete"),
		web.Path("logout/", s.bind(func(w http.ResponseWriter, r *web.Request) {
			auth.LogoutView(w, r)
		}), ns+":logout"),
		web.Path("history/", s.bind(adminHistory), ns+":history-list"),
		web.Path("<app>/<model>/", s.bind(changelist), ns+":changelist"),
		web.Path("<app>/<model>/add/", s.bind(addView), ns+":add"),
		web.Path("<app>/<model>/<int:id>/change/", s.bind(changeView), ns+":change"),
		web.Path("<app>/<model>/<int:id>/delete/", s.bind(deleteView), ns+":delete"),
		web.Path("<app>/<model>/<int:id>/history/<int:log>/revert/", s.bind(historyRevert), ns+":history-revert"),
		web.Path("<app>/<model>/<int:id>/history/", s.bind(historyView), ns+":history"),
	)
}

func (s *AdminSite) bind(handler web.Handler) web.Handler {
	return func(w http.ResponseWriter, r *web.Request) {
		r.Request = r.Request.WithContext(withSite(r.Context(), s))
		handler(w, r)
	}
}

const layoutCSS = `:root{--admin-bg:#f4f5f7;--admin-fg:#1d2327;--admin-card:#fff;--admin-header:#1d2327;--admin-header-fg:#fff;--admin-border:#e2e4e7;--admin-hover:#fafafa;--admin-muted:#646970;--admin-accent:#2271b1;--admin-danger:#b00020}
@media (prefers-color-scheme: dark){:root{--admin-bg:#111418;--admin-fg:#e7e9ec;--admin-card:#1b1f24;--admin-header:#0b0d10;--admin-header-fg:#f2f4f7;--admin-border:#2c3238;--admin-hover:#22272d;--admin-muted:#9aa4ae;--admin-accent:#4da3ff;--admin-danger:#ff6b81}}
*{box-sizing:border-box}body{font-family:system-ui,sans-serif;margin:0;background:var(--admin-bg);color:var(--admin-fg)}
header{background:var(--admin-header);color:var(--admin-header-fg);padding:.9rem 1.5rem;display:flex;justify-content:space-between;align-items:center;gap:1rem;flex-wrap:wrap}
header a{color:var(--admin-header-fg);text-decoration:none;margin-right:1rem}main{max-width:70rem;margin:2rem auto;padding:0 1rem}
h1{font-size:1.6rem}table{width:100%;border-collapse:collapse;background:var(--admin-card);box-shadow:0 1px 3px rgba(0,0,0,.1)}
th,td{padding:.55rem .7rem;border-bottom:1px solid var(--admin-border);text-align:left;font-size:.95rem}
th{background:var(--admin-card);filter:brightness(.97)}tr:hover td{background:var(--admin-hover)}
.button{display:inline-block;background:var(--admin-accent);color:#fff;padding:.45rem .9rem;border-radius:3px;text-decoration:none;border:0;cursor:pointer}
.button.secondary{background:var(--admin-muted)}.actions{margin:1rem 0;display:flex;gap:.5rem;align-items:center;flex-wrap:wrap}
.form-buttons{margin:1rem 0;display:flex;gap:.5rem;align-items:center;flex-wrap:wrap}
.errors{color:var(--admin-danger)}.messages{list-style:none;padding:0;margin:0 0 1rem}
.messages .message{padding:.6rem .9rem;border-radius:3px;background:var(--admin-card);border-left:4px solid var(--admin-accent);margin-bottom:.4rem}
.messages .message.success{border-left-color:#2e7d32}.messages .message.error{border-left-color:var(--admin-danger)}.messages .message.warning{border-left-color:#f0a500}
.muted{color:var(--admin-muted)}.pagination{margin-top:1rem;display:flex;gap:.6rem;align-items:center;flex-wrap:wrap}
input[type=text],input[type=password],input[type=number],input[type=email],input[type=date],textarea,select{
width:100%;max-width:32rem;padding:.45rem;box-sizing:border-box}form.inline{display:inline}
.inline-formset{border-top:1px solid var(--admin-border);margin-top:1.5rem;padding-top:1rem}
.inline-tabular table,.inline-stacked .formset{width:100%}.inline-stacked .form-row{margin:.5rem 0}
.admin-logo{height:1.8rem;width:auto;vertical-align:middle;margin-inline-end:.5rem}
.filter-horizontal,.filter-vertical{min-height:8rem}.radio{display:flex;gap:1rem;flex-wrap:wrap}
.skip-link{position:absolute;left:-999px;top:.5rem;background:var(--admin-accent);color:#fff;padding:.5rem 1rem;z-index:10}
.skip-link:focus{left:.5rem}.visually-hidden{position:absolute;width:1px;height:1px;padding:0;margin:-1px;overflow:hidden;clip:rect(0,0,0,0);white-space:nowrap;border:0}
@media (max-width:640px){main{margin:1rem auto}h1{font-size:1.3rem}th,td{padding:.4rem}.button{padding:.5rem .7rem}}`

func page(w http.ResponseWriter, r *web.Request, user *auth.User, title, body string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	site := siteFrom(r.Context())
	siteTitle := site.Title
	if siteTitle == "" {
		siteTitle = "Foundry admin"
	}
	header := site.Header
	if header == "" {
		header = siteTitle
	}
	language := site.Language
	if language == "" {
		language = "en"
	}
	direction := ""
	if site.Direction != "" {
		direction = ` dir="` + html.EscapeString(site.Direction) + `"`
	}
	favicon := ""
	if site.Favicon != "" {
		favicon = `<link rel="icon" href="` + html.EscapeString(site.Favicon) + `">`
	}
	brand := `<strong>` + html.EscapeString(header) + `</strong>`
	if site.Logo != "" {
		brand = `<img class="admin-logo" src="` + html.EscapeString(site.Logo) +
			`" alt="">` + brand
	}
	hasTabs := strings.Contains(body, `data-admin-tabs`)
	styles := layoutCSS + fieldsetCSS
	if hasTabs {
		styles += tabsCSS
	}
	styles += rtlCSS(site.Direction) + themeCSS(site.Theme) + site.CSS
	scripts := layoutJS + filterJS
	if hasTabs {
		scripts += adminTabsJS
	}
	scripts += site.JS
	fmt.Fprintf(w, `<!DOCTYPE html><html lang="%s"%s><head><meta charset="utf-8">
%s<title>%s | %s</title><style>%s</style></head><body>
<a class="skip-link" href="#main">%s</a><header><div><a href="%s">%s</a></div>
<div><a href="%shistory/">%s</a> %s <form class="inline" method="post" action="%slogout/">%s<button class="button secondary" type="submit">%s</button></form></div></header>
<main id="main" tabindex="-1"><h1>%s</h1>%s%s</main>%s</body></html>`,
		html.EscapeString(language), direction, favicon,
		html.EscapeString(title), html.EscapeString(siteTitle), styles,
		html.EscapeString(site.Text(r.Context(), "Skip to content")),
		html.EscapeString(site.Prefix()), brand,
		html.EscapeString(site.Prefix()), html.EscapeString(site.Text(r.Context(), "History")),
		html.EscapeString(user.Username), html.EscapeString(site.Prefix()),
		csrfField(r), html.EscapeString(site.Text(r.Context(), "Log out")),
		html.EscapeString(title), renderMessages(r), body, scripts)
}

// filterJS auto-applies changelist filter selects while keeping the Apply
// button as the no-JavaScript fallback.
const filterJS = `<script>(function(){var form=document.getElementById('changelist-filters');if(!form)return;var timer=null;form.querySelectorAll('.filter-select').forEach(function(select){select.addEventListener('change',function(){form.setAttribute('aria-busy','true');clearTimeout(timer);timer=setTimeout(function(){form.submit();},150);});});})();</script>`

// layoutJS is the dependency-free admin enhancement layer: select-all, the
// indeterminate state and the live selected-row count for changelist actions.
const layoutJS = `<script>(function(){var t=document.getElementById('action-toggle');var b=document.querySelectorAll('input[name="_selected"]');var c=document.querySelectorAll('.action-counter');function s(){var n=0;for(var i=0;i<b.length;i++){if(b[i].checked)n++}if(t){t.checked=n>0&&n===b.length;t.indeterminate=n>0&&n<b.length}for(var j=0;j<c.length;j++){var total=c[j].getAttribute('data-total')||b.length;c[j].textContent=n+' of '+total+' selected';}}for(var i=0;i<b.length;i++){b[i].addEventListener('change',s)}if(t){t.addEventListener('change',function(){for(var i=0;i<b.length;i++){b[i].checked=t.checked}s()});}s()})();</script>`

func rtlCSS(direction string) string {
	if !strings.EqualFold(direction, "rtl") {
		return ""
	}
	return `[dir=rtl] body{text-align:right}[dir=rtl] th,[dir=rtl] td{text-align:right}` +
		`[dir=rtl] header a{margin-right:0;margin-left:1rem}` +
		`[dir=rtl] .form-row label{text-align:right}` +
		`[dir=rtl] .skip-link{left:auto;right:-999px}` +
		`[dir=rtl] .skip-link:focus{left:auto;right:.5rem}`
}

func themeCSS(theme Theme) string {
	var declarations strings.Builder
	add := func(name, value string) {
		if value == "" {
			return
		}
		declarations.WriteString("--")
		declarations.WriteString(name)
		declarations.WriteString(":")
		declarations.WriteString(value)
		declarations.WriteString(";")
	}
	add("admin-bg", theme.Background)
	add("admin-fg", theme.Foreground)
	add("admin-card", theme.Card)
	add("admin-header", theme.Header)
	add("admin-header-fg", theme.HeaderText)
	add("admin-border", theme.Border)
	add("admin-hover", theme.Hover)
	add("admin-muted", theme.Muted)
	add("admin-accent", theme.Accent)
	add("admin-danger", theme.Danger)
	if declarations.Len() == 0 {
		return ""
	}
	return ":root{" + declarations.String() + "}"
}

func renderMessages(r *web.Request) string {
	items := messages.Get(r.Request)
	if len(items) == 0 {
		return ""
	}
	var builder strings.Builder
	builder.WriteString(`<div role="status"><ul class="messages">`)
	for _, item := range items {
		fmt.Fprintf(&builder, `<li class="message %s">%s</li>`, html.EscapeString(item.Level), html.EscapeString(item.Text))
	}
	builder.WriteString(`</ul></div>`)
	return builder.String()
}

func csrfField(r *web.Request) string {
	token := csrf.Token(r.Request)
	if token == "" {
		return ""
	}
	return `<input type="hidden" name="csrfmiddlewaretoken" value="` + html.EscapeString(token) + `">`
}

func dashboard(w http.ResponseWriter, r *web.Request) {
	user, ok := staffUser(w, r)
	if !ok {
		return
	}
	var builder strings.Builder
	site := siteFrom(r.Context())
	prefix := site.Prefix()
	apps := map[string][]*ModelAdmin{}
	var labels []string
	for _, admin := range site.Registered() {
		if _, exists := apps[admin.AppLabel]; !exists {
			labels = append(labels, admin.AppLabel)
		}
		apps[admin.AppLabel] = append(apps[admin.AppLabel], admin)
	}
	for _, label := range labels {
		fmt.Fprintf(&builder, "<h2>%s</h2><table><tbody>", html.EscapeString(label))
		for _, admin := range apps[label] {
			fmt.Fprintf(&builder, `<tr><td><a href="%s%s/%s/">%s</a></td><td><a class="button" href="%s%s/%s/add/">%s</a></td></tr>`,
				html.EscapeString(prefix), html.EscapeString(admin.AppLabel), strings.ToLower(admin.Name), html.EscapeString(admin.VerboseName),
				html.EscapeString(prefix), html.EscapeString(admin.AppLabel), strings.ToLower(admin.Name), html.EscapeString(siteText(r.Context(), "Add")))
		}
		builder.WriteString("</tbody></table>")
	}
	if builder.Len() == 0 {
		builder.WriteString(`<p class="muted">No models are registered.</p>`)
	}
	recent, err := recentActions(r.Context(), user, 10)
	if err != nil {
		web.ServerError(w, r, err)
		return
	}
	builder.WriteString(recent)
	title := siteText(r.Context(), "Dashboard")
	if site.IndexTitle != "" {
		title = site.IndexTitle
	}
	page(w, r, user, title, builder.String())
}

func changelist(w http.ResponseWriter, r *web.Request) {
	admin, user, ok := requireModel(w, r, "view")
	if !ok {
		return
	}
	if r.Method == http.MethodPost {
		if err := r.ParseForm(); err != nil {
			web.BadRequest(w, r, "Could not read the form.")
			return
		}
		page := listPage(r)
		if r.PostFormValue("_save") != "" && len(admin.Options.ListEditable) > 0 {
			messages, submitted, err := admin.saveListEditable(r, user)
			if err != nil {
				web.ServerError(w, r, err)
				return
			}
			if len(messages) > 0 {
				renderChangelist(w, r, admin, user, page, messages, submitted)
				return
			}
			http.Redirect(w, r.Request, listURL(r, page), http.StatusFound)
			return
		}
		name := r.PostFormValue("action")
		var selected []int64
		for _, raw := range r.PostForm["_selected"] {
			if id, err := strconv.ParseInt(raw, 10, 64); err == nil {
				selected = append(selected, id)
			}
		}
		action, found := admin.ActionFor(r.Context(), name)
		if !found {
			web.BadRequest(w, r, "Unknown action.")
			return
		}
		if !actionAllowed(r.Context(), user, action) {
			web.PermissionDenied(w, r)
			return
		}
		if r.PostFormValue("_dryrun") != "" {
			if action.Preview == nil {
				web.BadRequest(w, r, "This action does not support dry runs.")
				return
			}
			preview, err := action.Preview(r.Context(), selected)
			if err != nil {
				web.ServerError(w, r, err)
				return
			}
			renderActionPreview(w, r, admin, user, action, selected, preview)
			return
		}
		if len(selected) > 0 && action.RequiresConfirmation && r.PostFormValue("confirm") != "yes" {
			renderActionConfirmation(w, r, admin, user, action, selected)
			return
		}
		if len(selected) > 0 {
			err := orm.Atomic(r.Context(), func(ctx context.Context) error {
				batchSize := action.BatchSize
				if batchSize <= 0 || batchSize > len(selected) {
					batchSize = len(selected)
				}
				for start := 0; start < len(selected); start += batchSize {
					end := start + batchSize
					if end > len(selected) {
						end = len(selected)
					}
					if err := action.Run(ctx, selected[start:end]); err != nil {
						return err
					}
				}
				return recordBulkAction(ctx, user, admin, &action, selected)
			})
			if err != nil {
				web.ServerError(w, r, err)
				return
			}
			admin.messageUser(r, user, messages.Success, action.Label+" was applied successfully.")
		}
		http.Redirect(w, r.Request, listURL(r, 1), http.StatusFound)
		return
	}
	renderChangelist(w, r, admin, user, listPage(r), nil, nil)
}

func listPage(r *web.Request) int {
	page, _ := strconv.Atoi(r.URL.Query().Get("p"))
	if page < 1 {
		page = 1
	}
	return page
}

func renderChangelist(w http.ResponseWriter, r *web.Request, admin *ModelAdmin, user *auth.User, pageNumber int, messages []string, submitted map[int64]map[string]string) {
	query := r.URL.Query()
	ctx := r.Context()
	display := admin.ListDisplayFor(ctx)
	filterSpecs, err := admin.resolveFilters(ctx)
	if err != nil {
		web.ServerError(w, r, err)
		return
	}
	order := ""
	if raw := query.Get("o"); raw != "" {
		desc := strings.HasPrefix(raw, "-")
		index, _ := strconv.Atoi(strings.TrimPrefix(raw, "-"))
		if index >= 1 && index <= len(display) {
			order = admin.orderField(display[index-1])
			if desc {
				order = "-" + order
			}
		}
	}
	filters := make(map[string]string, len(filterSpecs))
	filterDefs := make(map[string]Filter)
	for _, spec := range filterSpecs {
		name := spec.filter.Name
		if value := query.Get(name); value != "" {
			filters[name] = value
		}
		if spec.custom {
			filterDefs[name] = spec.filter
		}
	}
	year, month, day, err := parseHierarchyValues(query, admin.Options.DateHierarchy)
	if err != nil {
		web.BadRequest(w, r, err.Error())
		return
	}
	limit := admin.Options.ListPerPage
	showAll := query.Get("all") == "1"
	listQuery := listQuery{
		Search:     query.Get("q"),
		Filters:    filters,
		FilterDefs: filterDefs,
		Order:      order,
		Offset:     (pageNumber - 1) * limit,
		Limit:      limit,
		Columns:    display,
		DateField:  admin.Options.DateHierarchy,
		Year:       year,
		Month:      month,
		Day:        day,
	}
	rows, result, err := admin.listRowsResult(r.Context(), listQuery)
	if err != nil {
		if errors.Is(err, errInvalidFilter) {
			web.BadRequest(w, r, err.Error())
			return
		}
		web.ServerError(w, r, err)
		return
	}
	total := result.Total
	counted := result.Counted
	more := result.More
	if counted && showAll && total > 0 && total <= int64(admin.Options.ListMaxShowAll) && int64(limit) < total {
		limit = int(total)
		listQuery.Limit = limit
		listQuery.Offset = 0
		rows, result, err = admin.listRowsResult(r.Context(), listQuery)
		if err != nil {
			if errors.Is(err, errInvalidFilter) {
				web.BadRequest(w, r, err.Error())
				return
			}
			web.ServerError(w, r, err)
			return
		}
		total, counted, more = result.Total, result.Counted, result.More
	}
	if showAll && counted && int64(limit) >= total {
		pageNumber = 1
	}
	hierarchy, err := admin.dateHierarchy(r.Context(), listQuery)
	if err != nil {
		if errors.Is(err, errInvalidFilter) {
			web.BadRequest(w, r, err.Error())
			return
		}
		web.ServerError(w, r, err)
		return
	}
	pages := int64(1)
	if counted {
		pages = (total + int64(limit) - 1) / int64(limit)
		if pages < 1 {
			pages = 1
		}
	}
	relatedLabels, err := admin.relationLabels(r.Context(), rows, display)
	if err != nil {
		web.ServerError(w, r, err)
		return
	}
	editable := make(map[string]bool, len(admin.Options.ListEditable))
	for _, name := range admin.Options.ListEditable {
		editable[name] = true
	}
	linked := make(map[string]bool, len(admin.Options.ListDisplayLinks))
	for _, name := range admin.Options.ListDisplayLinks {
		linked[name] = true
	}
	schemaFields := make(map[string]orm.SchemaField, len(admin.Schema.Fields))
	for _, field := range admin.Schema.Fields {
		schemaFields[field.Name] = field
	}

	var builder strings.Builder
	if len(messages) > 0 {
		builder.WriteString(`<ul class="errors">`)
		for _, message := range messages {
			fmt.Fprintf(&builder, `<li>%s</li>`, html.EscapeString(message))
		}
		builder.WriteString(`</ul>`)
	}
	builder.WriteString(renderDateHierarchy(r, hierarchy))
	builder.WriteString(`<form method="get" id="changelist-filters" class="actions" data-auto-submit="1">`)
	fmt.Fprintf(&builder, `<input type="text" name="q" value="%s" placeholder="Search" aria-label="Search">`, html.EscapeString(query.Get("q")))
	for _, spec := range filterSpecs {
		builder.WriteString(admin.renderFilterSpec(ctx, spec, query.Get(spec.filter.Name)))
	}
	builder.WriteString(`<button class="button" type="submit">Apply</button>`)
	activeFilter := strings.TrimSpace(query.Get("q")) != ""
	for _, spec := range filterSpecs {
		if query.Get(spec.filter.Name) != "" {
			activeFilter = true
			break
		}
	}
	if activeFilter {
		clearQuery := copyValues(query)
		clearQuery.Del("q")
		for _, spec := range filterSpecs {
			clearQuery.Del(spec.filter.Name)
		}
		builder.WriteString(`<a class="button secondary" href="?`)
		builder.WriteString(html.EscapeString(clearQuery.Encode()))
		builder.WriteString(`" aria-label="Clear filters">Clear filters</a>`)
	}
	builder.WriteString(`</form>`)

	if counted {
		fmt.Fprintf(&builder, `<p class="muted">%d object(s)</p>`, total)
	} else {
		fmt.Fprintf(&builder, `<p class="muted">%d+ object(s)</p>`, total)
	}
	builder.WriteString(`<form method="post">`)
	builder.WriteString(csrfField(r))
	actions := admin.ActionsFor(ctx)
	showTop := admin.Options.ActionsOnTop
	showBottom := admin.Options.ActionsOnBottom || !admin.Options.ActionsOnTop
	if showTop {
		builder.WriteString(admin.renderActions(r, false, actions, len(rows)))
	}
	builder.WriteString(`<table><thead><tr><th scope="col">`)
	if len(actions) > 0 {
		builder.WriteString(`<input type="checkbox" id="action-toggle" aria-label="Select all rows">`)
	} else {
		builder.WriteString(`<span class="visually-hidden">Select</span>`)
	}
	builder.WriteString(`</th>`)
	sortable := make(map[string]bool, len(admin.Options.SortableBy))
	for _, name := range admin.Options.SortableBy {
		sortable[name] = true
	}
	for i, name := range display {
		label := name
		if custom := admin.Options.DisplayLabels[name]; custom != "" {
			label = custom
		} else if field, ok := schemaFields[name]; ok && field.VerboseName != "" {
			label = field.VerboseName
		}
		if len(sortable) > 0 && !sortable[name] {
			fmt.Fprintf(&builder, `<th scope="col">%s</th>`, html.EscapeString(label))
			continue
		}
		next := strconv.Itoa(i + 1)
		if raw := query.Get("o"); raw == strconv.Itoa(i+1) {
			next = "-" + strconv.Itoa(i+1)
		} else if raw == "-"+strconv.Itoa(i+1) {
			next = strconv.Itoa(i + 1)
		}
		link := copyValues(query)
		link.Set("o", next)
		fmt.Fprintf(&builder, `<th scope="col"><a href="?%s">%s</a></th>`, link.Encode(), html.EscapeString(label))
	}
	builder.WriteString(`</tr></thead><tbody>`)
	for _, row := range rows {
		id := toInt64(row["__id"])
		fmt.Fprintf(&builder, `<tr><td><input type="checkbox" name="_selected" value="%d" aria-label="Select row %d"></td>`, id, id)
		if len(admin.Options.ListEditable) > 0 {
			fmt.Fprintf(&builder, `<input type="hidden" name="%s%d_presence" value="1">`, listEditablePrefix, id)
		}
		for i, name := range display {
			value := admin.displayColumn(name, row[name])
			if labels := relatedLabels[name]; labels != nil {
				if id := toInt64(row[name]); id > 0 {
					if label, ok := labels[id]; ok {
						value = label
					}
				}
			}
			if custom := admin.Options.DisplayFuncs[name]; custom != nil && !admin.isSensitive(name) {
				value = custom(r.Context(), row[name])
			}
			if editable[name] && i > 0 {
				field := schemaFields[name]
				inputValue := listInputValue(field, row[name])
				if submitted != nil {
					if values, ok := submitted[id]; ok {
						inputValue = values[name]
					}
				}
				builder.WriteString(`<td>`)
				builder.WriteString(listEditableInput(id, name, field, inputValue))
				builder.WriteString(`</td>`)
			} else if linked[name] {
				fmt.Fprintf(&builder, `<td><a href="%s%s/%s/%d/change/">%s</a></td>`,
					html.EscapeString(admin.Site.Prefix()),
					html.EscapeString(admin.AppLabel), strings.ToLower(admin.Name), id, html.EscapeString(admin.displayValue(value)))
			} else {
				fmt.Fprintf(&builder, `<td>%s</td>`, html.EscapeString(admin.displayValue(value)))
			}
		}
		builder.WriteString(`</tr>`)
	}
	builder.WriteString(`</tbody></table>`)
	if showBottom {
		builder.WriteString(admin.renderActions(r, true, actions, len(rows)))
	}
	builder.WriteString(`</form>`)

	builder.WriteString(`<div class="pagination">`)
	showingAll := counted && int64(limit) >= total && total > 0
	if showingAll {
		fmt.Fprintf(&builder, `<span class="muted">Showing all %d object(s)</span>`, total)
		if total > int64(admin.Options.ListPerPage) {
			fmt.Fprintf(&builder, `<a href="%s">Paginate</a>`, html.EscapeString(withoutQueryValue(r, "all")))
		}
	} else {
		if pageNumber > 1 {
			fmt.Fprintf(&builder, `<a href="%s">Previous</a>`, html.EscapeString(listURL(r, pageNumber-1)))
		}
		if counted {
			fmt.Fprintf(&builder, `<span class="muted">Page %d of %d</span>`, pageNumber, pages)
			if int64(pageNumber) < pages {
				fmt.Fprintf(&builder, `<a href="%s">Next</a>`, html.EscapeString(listURL(r, pageNumber+1)))
			}
			if total > 0 && total <= int64(admin.Options.ListMaxShowAll) && int64(admin.Options.ListPerPage) < total {
				values := r.URL.Query()
				values.Set("all", "1")
				values.Set("p", "1")
				fmt.Fprintf(&builder, `<a href="%s?%s">Show all</a>`, html.EscapeString(r.URL.Path), values.Encode())
			}
		} else {
			fmt.Fprintf(&builder, `<span class="muted">Page %d</span>`, pageNumber)
			if more {
				fmt.Fprintf(&builder, `<a href="%s">Next</a>`, html.EscapeString(listURL(r, pageNumber+1)))
			}
		}
	}
	builder.WriteString(`</div>`)

	page(w, r, user, admin.VerboseName, builder.String())
}

func (admin *ModelAdmin) renderActions(r *web.Request, includeAdd bool, actions []Action, total int) string {
	var builder strings.Builder
	builder.WriteString(`<div class="actions"><select name="action" aria-label="Action">`)
	for _, action := range actions {
		fmt.Fprintf(&builder, `<option value="%s">%s</option>`, html.EscapeString(action.Name), html.EscapeString(action.Label))
	}
	builder.WriteString(`</select><button class="button" type="submit">Go</button>`)
	if len(actions) > 0 {
		fmt.Fprintf(&builder, `<span class="action-counter" role="status" aria-live="polite" data-total="%d">0 of %d selected</span>`, total, total)
	}
	if len(admin.Options.ListEditable) > 0 {
		fmt.Fprintf(&builder, `<button class="button" type="submit" name="_save" value="Save">%s</button>`, html.EscapeString(siteText(r.Context(), "Save")))
	}
	if includeAdd {
		fmt.Fprintf(&builder, `<a class="button" href="%s%s/%s/add/">%s</a>`,
			html.EscapeString(admin.Site.Prefix()), html.EscapeString(admin.AppLabel), strings.ToLower(admin.Name),
			html.EscapeString(siteText(r.Context(), "Add")))
	}
	builder.WriteString(`</div>`)
	return builder.String()
}

func addView(w http.ResponseWriter, r *web.Request) {
	admin, user, ok := requireModel(w, r, "add")
	if !ok {
		return
	}
	form, err := admin.formFor(r.Context(), nil)
	if err != nil {
		web.ServerError(w, r, err)
		return
	}
	if closer, ok := form.(interface{ Close() error }); ok {
		defer closer.Close()
	}
	if r.Method == http.MethodPost {
		if err := bindFormRequest(form, r); err != nil {
			web.BadRequest(w, r, "Could not read the form.")
			return
		}
		if form.IsValid() {
			var createdObject any
			var createdID int64
			err := orm.Atomic(r.Context(), func(ctx context.Context) error {
				created, err := form.SaveNew(ctx)
				if err != nil {
					return err
				}
				createdObject = created
				id, err := adminObjectID(created)
				if err != nil {
					return err
				}
				createdID = id
				for _, inline := range admin.inlineInstances(ctx, created) {
					if inline.editable && inlineAllowed(ctx, user, inline) {
						if err := inline.save(ctx, r, id); err != nil {
							return err
						}
					}
				}
				snapshot, err := admin.rowValues(ctx, id)
				if err != nil {
					return err
				}
				return admin.logAddition(ctx, user, id, objectRepr(admin, id),
					admin.snapshotValues(snapshot))
			})
			if err != nil {
				var validation *errs.ValidationError
				if errors.As(err, &validation) {
					renderForm(w, r, admin, user, form, "Add "+admin.VerboseName, nil)
					return
				}
				web.ServerError(w, r, err)
				return
			}
			admin.messageUser(r, user, messages.Success, "The "+admin.VerboseName+" was added successfully.")
			if admin.Options.ResponseAdd != nil {
				target, handled, err := admin.Options.ResponseAdd(r.Context(), createdObject)
				if err != nil {
					web.ServerError(w, r, err)
					return
				}
				if handled {
					http.Redirect(w, r.Request, target, http.StatusFound)
					return
				}
			}
			if r.PostFormValue("_continue") != "" && createdID > 0 {
				http.Redirect(w, r.Request, fmt.Sprintf("%s%s/%s/%d/change/", admin.Site.Prefix(),
					admin.AppLabel, strings.ToLower(admin.Name), createdID), http.StatusFound)
				return
			}
			if r.PostFormValue("_addanother") != "" {
				http.Redirect(w, r.Request, listPath(admin)+"add/", http.StatusFound)
				return
			}
			http.Redirect(w, r.Request, listPath(admin), http.StatusFound)
			return
		}
	}
	renderForm(w, r, admin, user, form, "Add "+admin.VerboseName, nil)
}

func changeView(w http.ResponseWriter, r *web.Request) {
	admin, user, ok := requireModel(w, r, "change")
	if !ok {
		return
	}
	id, err := r.ParamInt("id")
	if err != nil {
		web.NotFound(w, r)
		return
	}
	object, err := admin.get(r.Context(), id)
	if err != nil {
		if errors.Is(err, errs.ErrDoesNotExist) {
			web.NotFound(w, r)
			return
		}
		web.ServerError(w, r, err)
		return
	}
	if allowed, err := admin.permissionAllowed(r.Context(), user, "change", object); err != nil {
		web.ServerError(w, r, err)
		return
	} else if !allowed {
		web.PermissionDenied(w, r)
		return
	}
	form, err := admin.formFor(r.Context(), object)
	if err != nil {
		web.ServerError(w, r, err)
		return
	}
	if closer, ok := form.(interface{ Close() error }); ok {
		defer closer.Close()
	}
	var beforeValues map[string]any
	if values, err := admin.rowValues(r.Context(), id); err == nil {
		form.SetInitial(values)
		beforeValues = values
	}
	if err := form.SetInitialModel(r.Context(), object); err != nil {
		web.ServerError(w, r, err)
		return
	}
	if r.Method == http.MethodPost {
		if err := bindFormRequest(form, r); err != nil {
			web.BadRequest(w, r, "Could not read the form.")
			return
		}
		if form.IsValid() {
			saveAsNew := admin.Options.SaveAs && r.PostFormValue("_saveasnew") != ""
			newID := int64(0)
			err := orm.Atomic(r.Context(), func(ctx context.Context) error {
				if saveAsNew {
					created, err := form.SaveNew(ctx)
					if err != nil {
						return err
					}
					newID, err = adminObjectID(created)
					if err != nil {
						return err
					}
					for _, inline := range admin.inlineInstances(ctx, created) {
						if inline.editable && inlineAllowed(ctx, user, inline) {
							if err := inline.save(ctx, r, newID); err != nil {
								return err
							}
						}
					}
					snapshot, err := admin.rowValues(ctx, newID)
					if err != nil {
						return err
					}
					return admin.logAddition(ctx, user, newID, objectRepr(admin, newID),
						admin.snapshotValues(snapshot))
				}
				if err := form.SaveExisting(ctx, object); err != nil {
					return err
				}
				for _, inline := range admin.inlineInstances(ctx, object) {
					if inline.editable && inlineAllowed(ctx, user, inline) {
						if err := inline.save(ctx, r, id); err != nil {
							return err
						}
					}
				}
				after, err := admin.rowValues(ctx, id)
				if err != nil {
					return err
				}
				message := changedFieldMessage(beforeValues, after)
				if admin.Options.ChangeMessage != nil {
					message = admin.Options.ChangeMessage(admin.maskedValues(beforeValues), admin.maskedValues(after))
				} else {
					message = admin.maskMessage(message, beforeValues, after)
				}
				return admin.logChange(ctx, user, id, objectRepr(admin, id), message,
					admin.snapshotValues(beforeValues))
			})
			if err != nil {
				var validation *errs.ValidationError
				if errors.As(err, &validation) {
					renderForm(w, r, admin, user, form, "Change "+admin.VerboseName, &id)
					return
				}
				web.ServerError(w, r, err)
				return
			}
			if saveAsNew {
				http.Redirect(w, r.Request, fmt.Sprintf("%s%s/%s/%d/change/", admin.Site.Prefix(),
					admin.AppLabel, strings.ToLower(admin.Name), newID), http.StatusFound)
				return
			}
			admin.messageUser(r, user, messages.Success, "The "+admin.VerboseName+" was changed successfully.")
			if admin.Options.ResponseChange != nil {
				target, handled, err := admin.Options.ResponseChange(r.Context(), object)
				if err != nil {
					web.ServerError(w, r, err)
					return
				}
				if handled {
					http.Redirect(w, r.Request, target, http.StatusFound)
					return
				}
			}
			if r.PostFormValue("_continue") != "" {
				http.Redirect(w, r.Request, fmt.Sprintf("%s%s/%s/%d/change/", admin.Site.Prefix(),
					admin.AppLabel, strings.ToLower(admin.Name), id), http.StatusFound)
				return
			}
			if r.PostFormValue("_addanother") != "" {
				http.Redirect(w, r.Request, listPath(admin)+"add/", http.StatusFound)
				return
			}
			http.Redirect(w, r.Request, listPath(admin), http.StatusFound)
			return
		}
	}
	renderForm(w, r, admin, user, form, "Change "+admin.VerboseName, &id)
}

func deleteView(w http.ResponseWriter, r *web.Request) {
	admin, user, ok := requireModel(w, r, "delete")
	if !ok {
		return
	}
	id, err := r.ParamInt("id")
	if err != nil {
		web.NotFound(w, r)
		return
	}
	object, err := admin.get(r.Context(), id)
	if err != nil {
		if errors.Is(err, errs.ErrDoesNotExist) {
			web.NotFound(w, r)
			return
		}
		web.ServerError(w, r, err)
		return
	}
	if allowed, err := admin.permissionAllowed(r.Context(), user, "delete", object); err != nil {
		web.ServerError(w, r, err)
		return
	} else if !allowed {
		web.PermissionDenied(w, r)
		return
	}
	if r.Method == http.MethodPost {
		err := orm.Atomic(r.Context(), func(ctx context.Context) error {
			snapshot, err := admin.rowValues(ctx, id)
			if err != nil {
				return err
			}
			if err := admin.deleteIDs(ctx, []int64{id}); err != nil {
				return err
			}
			return admin.logDeletion(ctx, user, id, objectRepr(admin, id),
				admin.snapshotValues(snapshot))
		})
		if err != nil {
			web.ServerError(w, r, err)
			return
		}
		admin.messageUser(r, user, messages.Success, "The "+admin.VerboseName+" was deleted successfully.")
		if admin.Options.ResponseDelete != nil {
			target, handled, err := admin.Options.ResponseDelete(r.Context(), object)
			if err != nil {
				web.ServerError(w, r, err)
				return
			}
			if handled {
				http.Redirect(w, r.Request, target, http.StatusFound)
				return
			}
		}
		http.Redirect(w, r.Request, listPath(admin), http.StatusFound)
		return
	}
	var builder strings.Builder
	fmt.Fprintf(&builder, `<p>Are you sure you want to delete <strong>%s</strong>?</p>`, html.EscapeString(objectDisplay(admin, object, id)))
	fmt.Fprintf(&builder, `<form method="post">%s<button class="button" type="submit">%s</button>`,
		csrfField(r), html.EscapeString(siteText(r.Context(), "Delete")))
	if optionBool(admin.Options.ShowClose, true) {
		fmt.Fprintf(&builder, ` <a class="button secondary" href="%s">%s</a>`,
			html.EscapeString(listPath(admin)), html.EscapeString(siteText(r.Context(), "Cancel")))
	}
	builder.WriteString(`</form>`)
	page(w, r, user, "Delete "+admin.VerboseName, builder.String())
}

func bindFormRequest(form Form, r *web.Request) error {
	if strings.HasPrefix(strings.ToLower(r.Header.Get("Content-Type")), "multipart/form-data") {
		if streamer, ok := form.(interface{ BindStreamingRequest(*http.Request) error }); ok {
			return streamer.BindStreamingRequest(r.Request)
		}
	}
	return form.BindRequest(r.Request)
}

func renderForm(w http.ResponseWriter, r *web.Request, admin *ModelAdmin, user *auth.User, form Form, title string, objectID *int64) {
	var object any
	if objectID != nil {
		if loaded, err := admin.get(r.Context(), *objectID); err == nil {
			object = loaded
		}
	}
	inlines := admin.inlineInstances(r.Context(), object)
	var builder strings.Builder
	if len(form.Errors()[""]) > 0 {
		builder.WriteString(`<ul class="errors">`)
		for _, message := range form.Errors()[""] {
			fmt.Fprintf(&builder, `<li>%s</li>`, html.EscapeString(message))
		}
		builder.WriteString(`</ul>`)
	}
	prefix := admin.Site.Prefix()
	action := prefix + admin.AppLabel + "/" + strings.ToLower(admin.Name) + "/add/"
	parentID := int64(0)
	if objectID != nil {
		parentID = *objectID
		action = fmt.Sprintf("%s%s/%s/%d/change/", prefix, admin.AppLabel, strings.ToLower(admin.Name), *objectID)
	}
	if objectID != nil {
		fmt.Fprintf(&builder, `<p><a class="button secondary" href="%s%s/%s/%d/history/">%s</a></p>`,
			html.EscapeString(prefix), html.EscapeString(admin.AppLabel), strings.ToLower(admin.Name), *objectID, html.EscapeString(siteText(r.Context(), "History")))
		if admin.Options.ViewOnSite != nil && object != nil {
			if target := admin.Options.ViewOnSite(object); target != "" {
				fmt.Fprintf(&builder, `<p><a class="button secondary" href="%s">%s</a></p>`,
					html.EscapeString(target), html.EscapeString(siteText(r.Context(), "View on site")))
			}
		}
		if object != nil && optionBool(admin.Options.ShowDelete, true) {
			if allowed, err := admin.permissionAllowed(r.Context(), user, "delete", object); err == nil && allowed {
				fmt.Fprintf(&builder, `<p><a class="button secondary" href="%s%s/%s/%d/delete/">%s</a></p>`,
					html.EscapeString(prefix), html.EscapeString(admin.AppLabel), strings.ToLower(admin.Name), *objectID,
					html.EscapeString(siteText(r.Context(), "Delete")))
			}
		}
	}
	enctype := form.Enctype()
	for _, inline := range inlines {
		if inline.enctype == "multipart/form-data" {
			enctype = "multipart/form-data"
		}
	}
	fmt.Fprintf(&builder, `<form method="post" action="%s" enctype="%s">%s`,
		html.EscapeString(action), html.EscapeString(enctype), csrfField(r))
	if admin.Options.SaveOnTop {
		builder.WriteString(admin.saveButtons(r, user, objectID))
	}
	renderedFields, err := admin.renderFieldsWith(r.Context(), form, objectID, admin.fieldsetsFor(r.Context(), object))
	if err != nil {
		web.ServerError(w, r, err)
		return
	}
	builder.WriteString(renderedFields)
	for _, inline := range inlines {
		if !inline.editable || !inlineAllowed(r.Context(), user, inline) {
			continue
		}
		rendered, err := inline.render(r, parentID)
		if err != nil {
			web.ServerError(w, r, err)
			return
		}
		builder.WriteString(rendered)
	}
	builder.WriteString(prepopulatedScript(admin.Options.PrepopulatedFields))
	builder.WriteString(admin.saveButtons(r, user, objectID))
	builder.WriteString(`</form>`)

	if objectID != nil {
		for _, inline := range inlines {
			if inline.editable || !inlineAllowed(r.Context(), user, inline) {
				continue
			}
			if inline.render != nil {
				rendered, err := inline.render(r, *objectID)
				if err != nil {
					web.ServerError(w, r, err)
					return
				}
				builder.WriteString(rendered)
				continue
			}
			rows, err := inline.list(r.Context(), *objectID)
			if err != nil {
				web.ServerError(w, r, err)
				return
			}
			fmt.Fprintf(&builder, `<h2>%s</h2><table><thead><tr>`, html.EscapeString(inline.Label))
			for _, name := range inline.fields {
				fmt.Fprintf(&builder, `<th>%s</th>`, html.EscapeString(name))
			}
			builder.WriteString(`</tr></thead><tbody>`)
			for _, row := range rows {
				builder.WriteString(`<tr>`)
				for _, name := range inline.fields {
					fmt.Fprintf(&builder, `<td>%s</td>`, html.EscapeString(displayValue(row[name])))
				}
				builder.WriteString(`</tr>`)
			}
			builder.WriteString(`</tbody></table>`)
		}
	}
	page(w, r, user, title, builder.String())
}

func adminObjectID(object any) (int64, error) {
	value := reflect.ValueOf(object)
	if value.Kind() == reflect.Pointer {
		if value.IsNil() {
			return 0, errs.ImproperlyConfigured("admin: saved object is nil")
		}
		value = value.Elem()
	}
	field := value.FieldByName("ID")
	if !field.IsValid() {
		return 0, errs.ImproperlyConfigured("admin: saved object has no ID field")
	}
	return field.Int(), nil
}

func staffUser(w http.ResponseWriter, r *web.Request) (*auth.User, bool) {
	user, ok := auth.CurrentUser(r)
	if !ok {
		redirectLogin(w, r)
		return nil, false
	}
	if !user.IsStaff && !user.IsSuperuser {
		web.PermissionDenied(w, r)
		return nil, false
	}
	return user, true
}

func requireModel(w http.ResponseWriter, r *web.Request, action string) (*ModelAdmin, *auth.User, bool) {
	user, ok := staffUser(w, r)
	if !ok {
		return nil, nil, false
	}
	admin, found := siteFrom(r.Context()).Lookup(r.Param("app"), r.Param("model"))
	if !found {
		web.NotFound(w, r)
		return nil, nil, false
	}
	// Object-level hooks need the loaded object; changeView and deleteView
	// check them after fetching the row.
	if action != "change" && action != "delete" || admin.permissionHook(action) == nil {
		allowed, err := admin.permissionAllowed(r.Context(), user, action, nil)
		if err != nil {
			web.ServerError(w, r, err)
			return nil, nil, false
		}
		if !allowed {
			web.PermissionDenied(w, r)
			return nil, nil, false
		}
	}
	return admin, user, true
}

func redirectLogin(w http.ResponseWriter, r *web.Request) {
	http.Redirect(w, r.Request, auth.LoginURL+"?next="+url.QueryEscape(r.URL.RequestURI()), http.StatusFound)
}

func listPath(admin *ModelAdmin) string {
	prefix := "/admin/"
	if admin.Site != nil {
		prefix = admin.Site.Prefix()
	}
	return prefix + admin.AppLabel + "/" + strings.ToLower(admin.Name) + "/"
}

func listURL(r *web.Request, page int) string {
	values := r.URL.Query()
	values.Set("p", strconv.Itoa(page))
	return r.URL.Path + "?" + values.Encode()
}

func withoutQueryValue(r *web.Request, name string) string {
	values := r.URL.Query()
	values.Del(name)
	values.Set("p", "1")
	return r.URL.Path + "?" + values.Encode()
}

func copyValues(values url.Values) url.Values {
	out := make(url.Values, len(values))
	for key, items := range values {
		out[key] = append([]string(nil), items...)
	}
	return out
}

func (admin *ModelAdmin) displayFieldValue(name string, value any) string {
	if stamp, ok := value.(time.Time); ok {
		if field, ok := admin.Field(name); ok {
			switch field.Type {
			case "TimeField":
				return stamp.Format("15:04:05")
			case "DateField":
				return stamp.Format("2006-01-02")
			}
		}
	}
	return admin.displayValue(value)
}

func (admin *ModelAdmin) displayValue(value any) string {
	text := displayValue(value)
	if text == "-" && admin.Options.EmptyValueDisplay != "" {
		return admin.Options.EmptyValueDisplay
	}
	return text
}

func displayValue(value any) string {
	switch typed := value.(type) {
	case nil:
		return "-"
	case bool:
		if typed {
			return "Yes"
		}
		return "No"
	case time.Time:
		return typed.Format("2006-01-02 15:04")
	case []byte:
		return string(typed)
	}
	return fmt.Sprint(value)
}

func toInt64(value any) int64 {
	switch typed := value.(type) {
	case int64:
		return typed
	case int:
		return int64(typed)
	case float64:
		return int64(typed)
	case string:
		parsed, _ := strconv.ParseInt(typed, 10, 64)
		return parsed
	}
	return 0
}

func inlineAllowed(ctx context.Context, user *auth.User, inline Inline) bool {
	if inline.Permission == "" {
		return true
	}
	if user == nil {
		return false
	}
	if user.IsSuperuser {
		return true
	}
	allowed, err := user.HasPerm(ctx, inline.Permission)
	return err == nil && allowed
}

func actionAllowed(ctx context.Context, user *auth.User, action Action) bool {
	if action.Permission == "" {
		return true
	}
	if user == nil {
		return false
	}
	if user.IsSuperuser {
		return true
	}
	allowed, err := user.HasPerm(ctx, action.Permission)
	return err == nil && allowed
}

func renderActionPreview(w http.ResponseWriter, r *web.Request, admin *ModelAdmin, user *auth.User, action Action, ids []int64, preview string) {
	label := action.Label
	if label == "" {
		label = action.Name
	}
	var builder strings.Builder
	fmt.Fprintf(&builder, `<p>Dry run of <strong>%s</strong> on %d object(s). No changes were made.</p>`,
		html.EscapeString(label), len(ids))
	if preview != "" {
		fmt.Fprintf(&builder, `<pre class="preview">%s</pre>`, html.EscapeString(preview))
	}
	fmt.Fprintf(&builder, `<p><a class="button secondary" href="%s">%s</a></p>`,
		html.EscapeString(listPath(admin)), html.EscapeString(siteText(r.Context(), "Back")))
	page(w, r, user, siteText(r.Context(), "Action preview"), builder.String())
}

func renderActionConfirmation(w http.ResponseWriter, r *web.Request, admin *ModelAdmin, user *auth.User, action Action, ids []int64) {
	var builder strings.Builder
	label := action.Label
	if label == "" {
		label = action.Name
	}
	fmt.Fprintf(&builder, `<p>Are you sure you want to run <strong>%s</strong> on %d object(s)?</p>`,
		html.EscapeString(label), len(ids))
	builder.WriteString(`<ul>`)
	for _, id := range ids {
		fmt.Fprintf(&builder, `<li>%s</li>`, html.EscapeString(objectRepr(admin, id)))
	}
	builder.WriteString(`</ul>`)
	if action.Preview != nil {
		if preview, err := action.Preview(r.Context(), ids); err == nil && preview != "" {
			fmt.Fprintf(&builder, `<pre class="preview">%s</pre>`, html.EscapeString(preview))
		}
	}
	fmt.Fprintf(&builder, `<form method="post" action="%s">%s`, html.EscapeString(listPath(admin)), csrfField(r))
	fmt.Fprintf(&builder, `<input type="hidden" name="action" value="%s"><input type="hidden" name="confirm" value="yes">`,
		html.EscapeString(action.Name))
	for _, id := range ids {
		fmt.Fprintf(&builder, `<input type="hidden" name="_selected" value="%d">`, id)
	}
	fmt.Fprintf(&builder, `<button class="button" type="submit">%s</button>`,
		html.EscapeString(siteText(r.Context(), "Confirm")))
	if action.Preview != nil {
		fmt.Fprintf(&builder, ` <button class="button secondary" type="submit" name="_dryrun" value="yes">%s</button>`,
			html.EscapeString(siteText(r.Context(), "Dry run")))
	}
	fmt.Fprintf(&builder, ` <a class="button secondary" href="%s">%s</a></form>`,
		html.EscapeString(listPath(admin)), html.EscapeString(siteText(r.Context(), "Cancel")))
	page(w, r, user, siteText(r.Context(), "Confirm action"), builder.String())
}
