package admin

import (
	"bytes"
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
	"github.com/rroblf01/foundry/v3/templates"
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
	patterns := []web.Pattern{
		web.Path("", s.bind(dashboard), ns+":index"),
		web.Path("login/", s.bind(s.loginView), ns+":login"),
		web.Path("autocomplete/", s.bind(autocompleteView), ns+":autocomplete"),
		web.Path("logout/", s.bind(func(w http.ResponseWriter, r *web.Request) {
			auth.LogoutView(w, r)
		}), ns+":logout"),
		web.Path("history/", s.bind(adminHistory), ns+":history-list"),
		web.Path("password_change/", s.bind(passwordChange), ns+":password_change"),
		web.Path("password_change/done/", s.bind(passwordChangeDone), ns+":password_change_done"),
		web.Path("<app>/<model>/", s.bind(changelist), ns+":changelist"),
		web.Path("<app>/<model>/add/", s.bind(addView), ns+":add"),
		web.Path("<app>/<model>/<int:id>/change/", s.bind(changeView), ns+":change"),
		web.Path("<app>/<model>/<int:id>/delete/", s.bind(deleteView), ns+":delete"),
		web.Path("<app>/<model>/<int:id>/history/<int:log>/revert/", s.bind(historyRevert), ns+":history-revert"),
		web.Path("<app>/<model>/<int:id>/history/", s.bind(historyView), ns+":history"),
	}
	patterns = append(patterns, s.ExtraRoutes...)
	return web.Patterns(patterns...)
}

func (s *AdminSite) loginView(w http.ResponseWriter, r *web.Request) {
	if r.URL.Query().Get("next") == "" {
		next := ""
		if r.Method == http.MethodPost {
			next = r.PostFormValue("next")
		}
		if next == "" {
			query := r.URL.Query()
			query.Set("next", s.Prefix())
			r.URL.RawQuery = query.Encode()
		}
	}
	auth.LoginView(w, r)
}

func (s *AdminSite) bind(handler web.Handler) web.Handler {
	return func(w http.ResponseWriter, r *web.Request) {
		r.Request = r.Request.WithContext(withSite(r.Context(), s))
		handler(w, r)
	}
}

const layoutCSS = `:root{--admin-bg:#f3f5f7;--admin-fg:#1f2937;--admin-card:#fff;--admin-header:#264b5d;--admin-header-fg:#fff;--admin-border:#d9e0e6;--admin-hover:#f0f6f8;--admin-muted:#667085;--admin-accent:#417690;--admin-danger:#b42318}
@media (prefers-color-scheme: dark){:root{--admin-bg:#0f1720;--admin-fg:#e5edf5;--admin-card:#17212b;--admin-header:#0b141b;--admin-header-fg:#f3f6f9;--admin-border:#2b3a47;--admin-hover:#1e2c38;--admin-muted:#9aa9b8;--admin-accent:#5aa7c7;--admin-danger:#ff7b86}}
*{box-sizing:border-box}
html{background:var(--admin-bg)}
body{margin:0;background:var(--admin-bg);color:var(--admin-fg);font-family:system-ui,-apple-system,"Segoe UI",Roboto,sans-serif;font-size:15px;line-height:1.5;-webkit-font-smoothing:antialiased}
a{color:var(--admin-accent);text-decoration:none}
a:hover{text-decoration:underline}
h1,h2,h3{letter-spacing:-.02em}
.admin-header{position:sticky;top:0;z-index:20;display:flex;align-items:center;justify-content:space-between;gap:1rem;flex-wrap:wrap;min-height:3.65rem;padding:.65rem clamp(1rem,3vw,2rem);background:var(--admin-header);color:var(--admin-header-fg);box-shadow:0 2px 12px rgba(15,23,32,.18)}
.admin-header a{color:var(--admin-header-fg);text-decoration:none}
.admin-brand{display:inline-flex;align-items:center;gap:.55rem;font-size:1.05rem;font-weight:800;letter-spacing:-.02em}
.admin-brand:hover{text-decoration:none;opacity:.92}
.admin-tools{display:flex;align-items:center;gap:.65rem;flex-wrap:wrap;font-size:.86rem}
.admin-tools .inline{display:inline-flex;margin:0}
.admin-tool-link{padding:.38rem .6rem;border-radius:7px;font-weight:600;opacity:.92}
.admin-tool-link:hover{background:rgba(255,255,255,.14);text-decoration:none;opacity:1}
.admin-user{display:inline-flex;align-items:center;gap:.35rem;padding:.32rem .65rem;border:1px solid rgba(255,255,255,.25);border-radius:999px;background:rgba(255,255,255,.10);font-weight:600;font-size:.8rem}
.admin-user::before{content:"●";font-size:.55rem;color:#6ee7b7}
.admin-header .button.secondary{background:rgba(255,255,255,.10);border-color:rgba(255,255,255,.38);color:#fff;padding:.38rem .7rem;font-size:.8rem}
.admin-header .button.secondary:hover{background:rgba(255,255,255,.2);color:#fff}
.admin-shell{display:grid;grid-template-columns:250px minmax(0,1fr);gap:1.5rem;max-width:1440px;margin:0 auto;padding:1.5rem clamp(1rem,2.5vw,2rem) 3rem}
.admin-sidebar{min-width:0}
.admin-nav{position:sticky;top:5rem;display:flex;flex-direction:column;gap:.35rem;padding:1rem;border:1px solid var(--admin-border);border-radius:12px;background:var(--admin-card);box-shadow:0 1px 2px rgba(15,23,32,.04)}
.admin-nav-link{display:block;padding:.42rem .6rem;border-radius:7px;color:var(--admin-fg);font-size:.9rem;font-weight:550;line-height:1.3}
.admin-nav-link:hover{background:var(--admin-hover);text-decoration:none;color:var(--admin-accent)}
.admin-nav-link.is-active{background:var(--admin-hover);color:var(--admin-accent);font-weight:700}
.admin-nav-home{font-weight:750;margin-bottom:.2rem}
.admin-nav-group{margin-top:.55rem;padding-top:.55rem;border-top:1px solid var(--admin-border)}
.admin-nav-group h2{margin:0 0 .3rem;padding:0 .6rem;font-size:.68rem;font-weight:800;letter-spacing:.08em;text-transform:uppercase;color:var(--admin-muted)}
.admin-nav-group ul{list-style:none;margin:0;padding:0}
main{min-width:0;max-width:none;margin:0;padding:0}
.breadcrumbs{margin:0 0 .85rem;color:var(--admin-muted);font-size:.82rem}
.breadcrumbs ol{display:flex;align-items:center;gap:.45rem;flex-wrap:wrap;list-style:none;margin:0;padding:0}
.breadcrumbs li+li::before{content:"›";margin-right:.45rem;color:var(--admin-muted);opacity:.65}
.breadcrumbs a{color:var(--admin-muted);font-weight:600}
.breadcrumbs a:hover{color:var(--admin-accent)}
.breadcrumbs [aria-current=page]{color:var(--admin-fg);font-weight:650}
.page-head{display:flex;align-items:flex-start;justify-content:space-between;gap:1rem;flex-wrap:wrap;margin:0 0 1.1rem}
.page-head h1{margin:0;font-size:clamp(1.45rem,2.4vw,1.95rem);font-weight:800;line-height:1.2;color:var(--admin-fg)}
p{margin:.55rem 0}
.muted{color:var(--admin-muted)}
.errors{color:var(--admin-danger);background:rgba(180,35,24,.07);border:1px solid rgba(180,35,24,.25);border-radius:9px;padding:.7rem .85rem;margin:0 0 1rem;list-style:disc;list-style-position:inside}
.messages{list-style:none;padding:0;margin:0 0 1.2rem;display:grid;gap:.5rem}
.messages .message{padding:.72rem .9rem;border:1px solid var(--admin-border);border-left:4px solid var(--admin-accent);border-radius:9px;background:var(--admin-card);box-shadow:0 1px 2px rgba(15,23,32,.04)}
.messages .message.success{border-color:#abefc6;border-left-color:#067647;background:#ecfdf3;color:#067647}
.messages .message.error{border-color:#fecdca;border-left-color:var(--admin-danger);background:rgba(180,35,24,.07);color:var(--admin-danger)}
.messages .message.warning{border-color:#fedf89;border-left-color:#b54708;background:#fffaeb;color:#b54708}
.module{border:1px solid var(--admin-border);border-radius:12px;background:var(--admin-card);box-shadow:0 1px 2px rgba(15,23,32,.04);margin:0 0 1.15rem;padding:1.15rem 1.25rem}
fieldset.module{margin-inline:0;min-width:0}
.module>h2,.module>summary{margin:0 0 .85rem;padding:0 0 .65rem;border-bottom:1px solid var(--admin-border);font-size:1rem;font-weight:800;color:var(--admin-fg)}
.module>summary{cursor:pointer}
.module>.description{margin:-.35rem 0 .85rem;color:var(--admin-muted);font-size:.88rem}
.app-module{margin-bottom:1.5rem}
.app-module h2{margin:0 0 .55rem;font-size:.82rem;font-weight:800;letter-spacing:.06em;text-transform:uppercase;color:var(--admin-muted)}
.recent-actions{background:var(--admin-card);border:1px solid var(--admin-border);border-radius:12px;padding:1.15rem 1.25rem;box-shadow:0 1px 2px rgba(15,23,32,.04)}
.recent-actions h2{margin:0 0 .75rem;padding:0 0 .65rem;border-bottom:1px solid var(--admin-border);font-size:1rem;font-weight:800}
table{width:100%;border-collapse:separate;border-spacing:0;background:var(--admin-card);border:1px solid var(--admin-border);border-radius:10px;overflow:hidden;box-shadow:0 1px 2px rgba(15,23,32,.04);margin:.5rem 0 1rem}
.app-module table,.recent-actions table{margin:0}
th,td{padding:.68rem .8rem;border-bottom:1px solid var(--admin-border);text-align:left;vertical-align:middle;font-size:.9rem}
th{background:var(--admin-hover);color:var(--admin-muted);font-size:.72rem;font-weight:800;letter-spacing:.05em;text-transform:uppercase;white-space:nowrap}
th a{color:var(--admin-muted)}
th a:hover{color:var(--admin-accent)}
tbody tr:last-child td{border-bottom:0}
tbody tr:hover td{background:var(--admin-hover)}
td a{font-weight:650}
td input[type=checkbox],th input[type=checkbox]{width:1.05rem;height:1.05rem;accent-color:var(--admin-accent);vertical-align:middle}
td[colspan]{color:var(--admin-muted);padding:1rem}
.button{display:inline-flex;align-items:center;justify-content:center;gap:.3rem;background:var(--admin-accent);color:#fff;border:1px solid transparent;border-radius:7px;padding:.5rem .85rem;font:inherit;font-size:.84rem;font-weight:700;line-height:1.2;text-decoration:none;cursor:pointer;transition:background .15s,border-color .15s,filter .15s}
.button:hover{filter:brightness(.92);text-decoration:none;color:#fff}
.button.secondary{background:var(--admin-card);color:var(--admin-fg);border-color:var(--admin-border)}
.button.secondary:hover{background:var(--admin-hover);color:var(--admin-fg);filter:none}
.button.danger,a.button.danger{background:var(--admin-danger);color:#fff}
.actions{display:flex;align-items:flex-end;gap:.55rem;flex-wrap:wrap;margin:.9rem 0}
.changelist-toolbar{display:flex;align-items:flex-end;justify-content:space-between;gap:.75rem;flex-wrap:wrap;margin:0 0 .8rem}
.changelist-toolbar form{flex:1 1 32rem;margin:0}
form#changelist-filters{display:flex;align-items:flex-end;gap:.55rem;flex-wrap:wrap;padding:.8rem;border:1px solid var(--admin-border);border-radius:10px;background:var(--admin-card);box-shadow:0 1px 2px rgba(15,23,32,.04)}
.filter-field{display:flex;flex-direction:column;gap:.22rem;min-width:8rem;flex:1 1 8rem}
.filter-field.filter-search{flex:2 1 14rem}
.filter-label{font-size:.68rem;font-weight:800;letter-spacing:.05em;text-transform:uppercase;color:var(--admin-muted)}
form#changelist-filters .button{align-self:flex-end}
main>form:not(.actions):not(#changelist-filters){margin:.85rem 0;padding:1rem;border:1px solid var(--admin-border);border-radius:12px;background:var(--admin-card);box-shadow:0 1px 2px rgba(15,23,32,.04)}
main>form.actions{padding:.85rem;border:1px solid var(--admin-border);border-radius:10px;background:var(--admin-card);box-shadow:0 1px 2px rgba(15,23,32,.04)}
.form-buttons{display:flex;align-items:center;gap:.55rem;flex-wrap:wrap;margin:1rem 0 0;padding:1rem 0 0;border-top:1px solid var(--admin-border)}
.module .form-buttons:last-child{margin-bottom:0}
.form-row{display:grid;grid-template-columns:minmax(120px,220px) minmax(0,1fr);align-items:start;gap:.45rem 1.1rem;margin:0;padding:.55rem 0;border-bottom:1px solid var(--admin-border)}
.form-row:last-child{border-bottom:0}
.form-row>label{padding-top:.45rem;color:var(--admin-fg);font-size:.86rem;font-weight:700;line-height:1.35}
.form-row .help{margin:.15rem 0 0;color:var(--admin-muted);font-size:.8rem}
.form-row .errorlist{margin:.2rem 0 0;padding:0;list-style:none;color:var(--admin-danger);font-size:.82rem}
.form-row.readonly .readonly,.readonly{display:inline-block;padding:.25rem 0;color:var(--admin-fg)}
input[type=text],input[type=password],input[type=number],input[type=email],input[type=date],input[type=time],input[type=datetime-local],input[type=url],input[type=tel],textarea,select{width:100%;max-width:42rem;min-height:2.35rem;padding:.48rem .62rem;border:1px solid var(--admin-border);border-radius:7px;background:var(--admin-card);color:var(--admin-fg);font:inherit;font-size:.9rem}
textarea{min-height:8rem;resize:vertical}
input:focus,textarea:focus,select:focus{outline:2px solid color-mix(in srgb,var(--admin-accent) 30%,transparent);outline-offset:1px;border-color:var(--admin-accent)}
input[type=checkbox],input[type=radio]{width:1.1rem;height:1.1rem;accent-color:var(--admin-accent)}
.form-row input[type=checkbox]{margin-top:.55rem}
.form-row input[type=text],.form-row input[type=password],.form-row input[type=number],.form-row input[type=email],.form-row input[type=date],.form-row input[type=time],.form-row input[type=datetime-local],.form-row textarea,.form-row select{justify-self:start}
.form-row .help,.form-row .errorlist,.form-row .readonly{grid-column:2}
.form-row .help{grid-column:2}
.form-row .errorlist{grid-column:2}
form.inline{display:inline}
.object-tools{display:flex;align-items:center;gap:.5rem;flex-wrap:wrap;margin:0 0 .85rem}
.delete-confirmation{border-left:4px solid var(--admin-danger)}
.preview{background:var(--admin-bg);border:1px solid var(--admin-border);border-radius:8px;padding:.8rem;overflow:auto;white-space:pre-wrap}
.inline-formset{border:1px solid var(--admin-border);border-radius:12px;background:var(--admin-card);box-shadow:0 1px 2px rgba(15,23,32,.04);margin:1.15rem 0;padding:1.15rem 1.25rem}
.inline-formset>h2{margin:0 0 .75rem;padding:0 0 .6rem;border-bottom:1px solid var(--admin-border);font-size:1rem;font-weight:800}
.inline-formset .formset{display:grid;gap:.7rem}
.inline-formset .formset-form{display:grid;grid-template-columns:repeat(auto-fit,minmax(190px,1fr));gap:.55rem .85rem;margin:0;padding:.9rem;border:1px solid var(--admin-border);border-radius:9px;background:var(--admin-bg);min-width:0}
.inline-formset .formset-form .form-row{display:flex;flex-direction:column;align-items:stretch;gap:.2rem;padding:0;border:0}
.inline-formset .formset-form .form-row>label{padding:0;font-size:.74rem;font-weight:800;letter-spacing:.03em;text-transform:uppercase;color:var(--admin-muted)}
.inline-formset .formset-form .form-row input,.inline-formset .formset-form .form-row select,.inline-formset .formset-form .form-row textarea{max-width:none}
.inline-formset .formset-form>label{grid-column:1/-1;display:inline-flex;align-items:center;gap:.35rem;font-size:.8rem;font-weight:650;color:var(--admin-danger)}
.inline-formset .formset-form>.inline-formset{grid-column:1/-1;margin:.25rem 0 0;box-shadow:none}
.pagination{display:flex;align-items:center;gap:.65rem;flex-wrap:wrap;margin:.75rem 0 0;color:var(--admin-muted);font-size:.86rem}
.date-hierarchy{display:flex;align-items:center;gap:.35rem;flex-wrap:wrap;margin:.5rem 0 .75rem;padding:.55rem .75rem;border:1px solid var(--admin-border);border-radius:9px;background:var(--admin-card);font-size:.86rem}
.date-hierarchy strong{color:var(--admin-fg)}
.actions select[aria-label=Action]{width:auto;min-width:11rem}
.actions .action-counter{color:var(--admin-muted);font-size:.84rem}
.radio{display:flex;gap:1rem;flex-wrap:wrap}
.radio label{display:inline-flex;align-items:center;gap:.35rem;font-weight:500}
.filter-horizontal,.filter-vertical{min-height:8rem}
.autocomplete{position:relative}
.autocomplete-control{position:relative}
.autocomplete-input{max-width:none}
.autocomplete-suggestions{position:absolute;z-index:30;left:0;right:0;margin:.2rem 0 0;padding:.25rem;list-style:none;border:1px solid var(--admin-border);border-radius:8px;background:var(--admin-card);box-shadow:0 8px 22px rgba(15,23,32,.16);max-height:16rem;overflow:auto}
.autocomplete-suggestions li{padding:.45rem .55rem;border-radius:6px;cursor:pointer;font-size:.88rem}
.autocomplete-suggestions li:hover,.autocomplete-suggestions li[aria-selected=true]{background:var(--admin-hover);color:var(--admin-accent)}
.autocomplete-selected{display:flex;gap:.35rem;flex-wrap:wrap;margin-bottom:.35rem}
.autocomplete-item{display:inline-flex;align-items:center;gap:.3rem;padding:.22rem .45rem;border:1px solid var(--admin-border);border-radius:999px;background:var(--admin-bg);font-size:.82rem}
.autocomplete-remove{border:0;background:transparent;color:var(--admin-muted);cursor:pointer;padding:0 .15rem;font-size:1rem;line-height:1}
.autocomplete-remove:hover{color:var(--admin-danger)}
.autocomplete-status{font-size:.78rem;color:var(--admin-muted)}
.admin-logo{height:1.7rem;width:auto;vertical-align:middle;margin-inline-end:.45rem}
.skip-link{position:absolute;left:-999px;top:.5rem;z-index:100;background:var(--admin-accent);color:#fff;padding:.5rem 1rem;border-radius:6px;text-decoration:none}
.skip-link:focus{left:.5rem}
.visually-hidden{position:absolute;width:1px;height:1px;padding:0;margin:-1px;overflow:hidden;clip:rect(0,0,0,0);white-space:nowrap;border:0}
@media (max-width:900px){
.admin-shell{display:block;padding:1rem .8rem 2rem}
.admin-sidebar{margin-bottom:1rem}
.admin-nav{position:static;display:flex;flex-wrap:wrap;align-items:center;gap:.35rem;padding:.6rem}
.admin-nav-group{display:flex;align-items:center;gap:.35rem;flex-wrap:wrap;margin:0;padding:0 0 0 .55rem;border:0;border-left:1px solid var(--admin-border)}
.admin-nav-group h2{margin:0;padding:0}
.admin-nav-group ul{display:flex;flex-wrap:wrap;gap:.2rem}
}
@media (max-width:640px){
.admin-header{padding:.6rem .8rem}
.admin-tools{gap:.35rem}
.form-row{grid-template-columns:1fr;gap:.25rem;padding:.6rem 0}
.form-row>label{padding-top:0}
.form-row .help,.form-row .errorlist,.form-row .readonly{grid-column:1}
.module,.inline-formset,.recent-actions{padding:.9rem}
th,td{padding:.55rem .6rem}
table{display:block;overflow-x:auto;white-space:nowrap}
.inline-formset .formset-form{grid-template-columns:1fr}
}`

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
	sidebar := renderSidebar(r, site)
	breadcrumbs := renderBreadcrumbs(r, site)
	messagesHTML := renderMessages(r)
	skipLabel := site.Text(r.Context(), "Skip to content")
	historyLabel := site.Text(r.Context(), "History")
	logoutLabel := site.Text(r.Context(), "Log out")
	passwordLabel := site.Text(r.Context(), "Change password")
	siteURL := site.SiteURL
	switch siteURL {
	case "":
		siteURL = "/"
	case "-":
		siteURL = ""
	}
	siteLink := ""
	if siteURL != "" {
		siteLink = `<a class="admin-tool-link" href="` + html.EscapeString(siteURL) + `">` +
			html.EscapeString(site.Text(r.Context(), "View site")) + `</a>`
	}
	csrf := csrfField(r)
	prefix := site.Prefix()

	pageData := templates.D{
		"Title":        title,
		"SiteTitle":    siteTitle,
		"Language":     language,
		"Direction":    site.Direction,
		"Favicon":      templates.SafeString(favicon),
		"CSS":          templates.SafeString(styles),
		"JS":           templates.SafeString(scripts),
		"Header":       templates.SafeString(brand),
		"Brand":        templates.SafeString(brand),
		"User":         user,
		"Username":     user.Username,
		"Prefix":       prefix,
		"SkipLabel":    skipLabel,
		"HistoryLabel": historyLabel,
		"LogoutLabel":  logoutLabel,
		"SiteURL":      siteURL,
		"CSRF":         templates.SafeString(csrf),
		"Sidebar":      templates.SafeString(sidebar),
		"Breadcrumbs":  templates.SafeString(breadcrumbs),
		"Messages":     templates.SafeString(messagesHTML),
		"Content":      templates.SafeString(body),
		"Body":         templates.SafeString(body),
		"Site":         site,
		"Request":      r.Request,
		"HasTabs":      hasTabs,
	}
	if site.PageTemplate != "" {
		var rendered bytes.Buffer
		engine := templates.New()
		if err := engine.RenderString(&rendered, "admin/page.html", site.PageTemplate, pageData); err != nil {
			web.ServerError(w, r, err)
			return
		}
		_, _ = w.Write(rendered.Bytes())
		return
	}
	if site.Templates != nil {
		var rendered bytes.Buffer
		if err := site.Templates.RenderRequest(&rendered, "admin/page.html", pageData, r.Request); err == nil {
			_, _ = w.Write(rendered.Bytes())
			return
		}
	}
	fmt.Fprintf(w, `<!DOCTYPE html><html lang="%s"%s><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
%s<title>%s | %s</title><style>%s</style></head><body>
<a class="skip-link" href="#main">%s</a>
<header class="admin-header"><a class="admin-brand" href="%s">%s</a>
<div class="admin-tools">%s<a class="admin-tool-link" href="%shistory/">%s</a><span class="admin-user">%s</span><a class="admin-tool-link" href="%spassword_change/">%s</a><form class="inline" method="post" action="%slogout/">%s<button class="button secondary" type="submit">%s</button></form></div></header>
<div class="admin-shell">%s<main id="main" tabindex="-1">%s<div class="page-head"><h1>%s</h1></div>%s%s</main></div>%s</body></html>`,
		html.EscapeString(language), direction, favicon,
		html.EscapeString(title), html.EscapeString(siteTitle), styles,
		html.EscapeString(skipLabel),
		html.EscapeString(prefix), brand, siteLink,
		html.EscapeString(prefix), html.EscapeString(historyLabel),
		html.EscapeString(user.Username),
		html.EscapeString(prefix), html.EscapeString(passwordLabel), html.EscapeString(prefix),
		csrf, html.EscapeString(logoutLabel),
		sidebar, breadcrumbs,
		html.EscapeString(title), messagesHTML, body, scripts)
}

type adminCrumb struct {
	Label string
	URL   string
}

func renderSidebar(r *web.Request, site *AdminSite) string {
	ctx := r.Context()
	prefix := site.Prefix()
	user, _ := auth.CurrentUser(r)
	// A failed permission lookup leaves the navigation empty; the page views
	// report their own errors.
	models, _ := site.visibleModels(ctx, user)
	var builder strings.Builder
	builder.WriteString(`<aside class="admin-sidebar"><nav class="admin-nav" aria-label="`)
	builder.WriteString(html.EscapeString(site.Text(ctx, "Admin navigation")))
	builder.WriteString(`">`)
	homeClass := "admin-nav-link admin-nav-home"
	homeCurrent := ""
	if r.URL.Path == prefix {
		homeClass += " is-active"
		homeCurrent = ` aria-current="page"`
	}
	fmt.Fprintf(&builder, `<a class="%s" href="%s"%s>%s</a>`,
		homeClass, html.EscapeString(prefix), homeCurrent, html.EscapeString(site.Text(ctx, "Dashboard")))
	if len(models) > 0 {
		apps := map[string][]*ModelAdmin{}
		var labels []string
		for _, access := range models {
			admin := access.admin
			if !access.view {
				continue
			}
			if _, exists := apps[admin.AppLabel]; !exists {
				labels = append(labels, admin.AppLabel)
			}
			apps[admin.AppLabel] = append(apps[admin.AppLabel], admin)
		}
		for _, label := range labels {
			fmt.Fprintf(&builder, `<div class="admin-nav-group"><h2>%s</h2><ul>`, html.EscapeString(label))
			for _, admin := range apps[label] {
				href := prefix + admin.AppLabel + "/" + strings.ToLower(admin.Name) + "/"
				class := "admin-nav-link"
				current := ""
				if strings.HasPrefix(r.URL.Path, href) {
					class += " is-active"
					current = ` aria-current="true"`
				}
				fmt.Fprintf(&builder, `<li><a class="%s" href="%s"%s>%s</a></li>`,
					class, html.EscapeString(href), current, html.EscapeString(capFirst(admin.VerboseNamePlural)))
			}
			builder.WriteString(`</ul></div>`)
		}
	}
	builder.WriteString(`</nav></aside>`)
	return builder.String()
}

func renderBreadcrumbs(r *web.Request, site *AdminSite) string {
	ctx := r.Context()
	prefix := site.Prefix()
	crumbs := []adminCrumb{{Label: site.Text(ctx, "Home"), URL: prefix}}
	path := strings.Trim(strings.TrimPrefix(r.URL.Path, prefix), "/")
	if path != "" {
		parts := strings.Split(path, "/")
		if len(parts) == 1 && strings.EqualFold(parts[0], "history") {
			crumbs = append(crumbs, adminCrumb{Label: site.Text(ctx, "History")})
		} else if strings.EqualFold(parts[0], "password_change") {
			crumbs = append(crumbs, adminCrumb{Label: site.Text(ctx, "Change password")})
		} else if len(parts) >= 2 {
			if admin, ok := site.Lookup(parts[0], parts[1]); ok {
				modelURL := prefix + admin.AppLabel + "/" + strings.ToLower(admin.Name) + "/"
				if len(parts) == 2 {
					crumbs = append(crumbs, adminCrumb{Label: capFirst(admin.VerboseNamePlural)})
				} else {
					crumbs = append(crumbs, adminCrumb{Label: capFirst(admin.VerboseNamePlural), URL: modelURL})
					action := parts[len(parts)-1]
					label := action
					switch strings.ToLower(action) {
					case "add":
						label = site.Text(ctx, "Add")
					case "change":
						label = site.Text(ctx, "Change")
					case "delete":
						label = site.Text(ctx, "Delete")
					case "history":
						label = site.Text(ctx, "History")
					}
					crumbs = append(crumbs, adminCrumb{Label: label})
				}
			}
		}
	}
	var builder strings.Builder
	builder.WriteString(`<nav class="breadcrumbs" aria-label="Breadcrumb"><ol>`)
	for index, crumb := range crumbs {
		if crumb.URL != "" && index < len(crumbs)-1 {
			fmt.Fprintf(&builder, `<li><a href="%s">%s</a></li>`,
				html.EscapeString(crumb.URL), html.EscapeString(crumb.Label))
		} else {
			fmt.Fprintf(&builder, `<li><span aria-current="page">%s</span></li>`,
				html.EscapeString(crumb.Label))
		}
	}
	builder.WriteString(`</ol></nav>`)
	return builder.String()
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
		`[dir=rtl] .admin-tools{margin-left:0}` +
		`[dir=rtl] .form-row>label{text-align:right}` +
		`[dir=rtl] .breadcrumbs li+li::before{content:"‹";margin-right:0;margin-left:.45rem}` +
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
	models, err := site.visibleModels(r.Context(), user)
	if err != nil {
		web.ServerError(w, r, err)
		return
	}
	apps := map[string][]modelAccess{}
	var labels []string
	for _, access := range models {
		label := access.admin.AppLabel
		if _, exists := apps[label]; !exists {
			labels = append(labels, label)
		}
		apps[label] = append(apps[label], access)
	}
	for _, label := range labels {
		fmt.Fprintf(&builder, `<section class="app-module"><h2>%s</h2><table><tbody>`, html.EscapeString(label))
		for _, access := range apps[label] {
			admin := access.admin
			base := prefix + admin.AppLabel + "/" + strings.ToLower(admin.Name) + "/"
			name := html.EscapeString(capFirst(admin.VerboseNamePlural))
			if access.view {
				name = `<a href="` + html.EscapeString(base) + `">` + name + `</a>`
			}
			add := ""
			if access.add {
				add = `<a class="button" href="` + html.EscapeString(base+"add/") + `">` + html.EscapeString(siteText(r.Context(), "Add")) + `</a>`
			}
			fmt.Fprintf(&builder, `<tr><td>%s</td><td style="text-align:right;white-space:nowrap">%s</td></tr>`, name, add)
		}
		builder.WriteString("</tbody></table></section>")
	}
	if builder.Len() == 0 {
		message := "No models are registered."
		if len(site.Registered()) > 0 {
			message = "You don't have permission to view or edit anything."
		}
		fmt.Fprintf(&builder, `<div class="module"><p class="muted">%s</p></div>`, html.EscapeString(siteText(r.Context(), message)))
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
		if len(selected) == 0 {
			admin.messageUser(r, user, messages.Warning, siteText(r.Context(), "No items selected."))
			http.Redirect(w, r.Request, listURL(r, listPage(r)), http.StatusFound)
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
		if action.Name == "delete_selected" {
			plan, err := admin.planDeletion(r.Context(), selected)
			if err != nil {
				web.ServerError(w, r, err)
				return
			}
			if len(plan.protected) > 0 {
				renderProtected(w, r, user, admin, plan, "Cannot delete "+admin.VerboseNamePlural)
				return
			}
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

	facets := admin.Options.ShowFacets
	showFacets := facets == FacetsAlways || facets == FacetsAllow && query.Get(facetsParam) != ""
	if showFacets {
		filterSpecs, err = admin.facetChoices(ctx, filterSpecs, listQuery)
		if err != nil {
			web.ServerError(w, r, err)
			return
		}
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
	describedBy := ""
	if admin.Options.SearchHelpText != "" {
		describedBy = ` aria-describedby="search-help"`
	}
	fmt.Fprintf(&builder, `<label class="filter-field filter-search"><span class="filter-label">%s</span><input type="text" name="q" value="%s" placeholder="%s" aria-label="%s"%s></label>`,
		html.EscapeString(siteText(ctx, "Search")), html.EscapeString(query.Get("q")),
		html.EscapeString(siteText(ctx, "Search")), html.EscapeString(siteText(ctx, "Search")), describedBy)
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
	if facets == FacetsAllow && len(filterSpecs) > 0 {
		toggle := copyValues(query)
		label := "Show counts"
		if showFacets {
			toggle.Del(facetsParam)
			label = "Hide counts"
			fmt.Fprintf(&builder, `<input type="hidden" name="%s" value="True">`, facetsParam)
		} else {
			toggle.Set(facetsParam, "True")
		}
		fmt.Fprintf(&builder, `<a href="?%s">%s</a>`, html.EscapeString(toggle.Encode()), html.EscapeString(siteText(ctx, label)))
	}
	builder.WriteString(`</form>`)
	if admin.Options.SearchHelpText != "" {
		fmt.Fprintf(&builder, `<p class="muted" id="search-help">%s</p>`, html.EscapeString(admin.Options.SearchHelpText))
	}

	if counted {
		fmt.Fprintf(&builder, `<p class="muted">%d object(s)</p>`, total)
	} else {
		fmt.Fprintf(&builder, `<p class="muted">%d+ object(s)</p>`, total)
	}
	builder.WriteString(`<form method="post">`)
	builder.WriteString(csrfField(r))
	var actions []Action
	for _, action := range admin.ActionsFor(ctx) {
		if actionAllowed(ctx, user, action) {
			actions = append(actions, action)
		}
	}
	canAdd, err := admin.permissionAllowed(ctx, user, "add", nil)
	if err != nil {
		web.ServerError(w, r, err)
		return
	}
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
		label := admin.Options.DisplayLabels[name]
		if label == "" {
			label = admin.LabelForField(name)
		}
		if len(sortable) > 0 && !sortable[name] ||
			admin.computed[name] && admin.Options.DisplayOrderFields[name] == "" {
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
				fmt.Fprintf(&builder, `<td><a href="%s%s/%s/%d/change/%s">%s</a></td>`,
					html.EscapeString(admin.Site.Prefix()),
					html.EscapeString(admin.AppLabel), strings.ToLower(admin.Name), id,
					html.EscapeString(filtersSuffix(r)), html.EscapeString(admin.displayValue(value)))
			} else {
				fmt.Fprintf(&builder, `<td>%s</td>`, html.EscapeString(admin.displayValue(value)))
			}
		}
		builder.WriteString(`</tr>`)
	}
	builder.WriteString(`</tbody></table>`)
	if showBottom {
		builder.WriteString(admin.renderActions(r, canAdd, actions, len(rows)))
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

	page(w, r, user, capFirst(admin.VerboseNamePlural), builder.String())
}

func (admin *ModelAdmin) renderActions(r *web.Request, includeAdd bool, actions []Action, total int) string {
	var builder strings.Builder
	builder.WriteString(`<div class="actions"><select name="action" aria-label="`)
	builder.WriteString(html.EscapeString(siteText(r.Context(), "Action")))
	builder.WriteString(`">`)
	for _, action := range actions {
		label := action.Label
		if action.Name == "delete_selected" && label == "Delete selected" {
			label = siteText(r.Context(), "Delete selected")
		}
		fmt.Fprintf(&builder, `<option value="%s">%s</option>`, html.EscapeString(action.Name), html.EscapeString(label))
	}
	builder.WriteString(`</select><button class="button" type="submit">`)
	builder.WriteString(html.EscapeString(siteText(r.Context(), "Go")))
	builder.WriteString(`</button>`)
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
			web.BindError(w, r, err, "Could not read the form.")
			return
		}
		if form.IsValid() {
			var createdObject any
			var createdID int64
			var createdLabel string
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
				createdLabel = objectLabel(ctx, admin, id)
				return admin.logAddition(ctx, user, id, createdLabel,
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
			admin.messageUser(r, user, messages.Success, admin.successMessage(createdLabel, "added"))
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
					admin.AppLabel, strings.ToLower(admin.Name), createdID)+preservedSuffix(r), http.StatusFound)
				return
			}
			if r.PostFormValue("_addanother") != "" {
				http.Redirect(w, r.Request, listPath(admin)+"add/"+preservedSuffix(r), http.StatusFound)
				return
			}
			http.Redirect(w, r.Request, preservedListPath(r, admin), http.StatusFound)
			return
		}
	}
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		form.SetInitial(admin.initialData(r.Context(), r, form))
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
			web.BindError(w, r, err, "Could not read the form.")
			return
		}
		if form.IsValid() {
			saveAsNew := admin.Options.SaveAs && r.PostFormValue("_saveasnew") != ""
			newID := int64(0)
			changedLabel := ""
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
					return admin.logAddition(ctx, user, newID, objectLabel(ctx, admin, newID),
						admin.snapshotValues(snapshot))
				}
				if err := form.SaveExisting(ctx, object); err != nil {
					return err
				}
				// Editing your own password must not log you out.
				if edited, ok := object.(*auth.User); ok && edited.ID == user.ID {
					auth.UpdateSessionAuthHash(r, edited)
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
				changedLabel = objectLabel(ctx, admin, id)
				return admin.logChange(ctx, user, id, changedLabel, message,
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
					admin.AppLabel, strings.ToLower(admin.Name), newID)+preservedSuffix(r), http.StatusFound)
				return
			}
			admin.messageUser(r, user, messages.Success, admin.successMessage(changedLabel, "changed"))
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
					admin.AppLabel, strings.ToLower(admin.Name), id)+preservedSuffix(r), http.StatusFound)
				return
			}
			if r.PostFormValue("_addanother") != "" {
				http.Redirect(w, r.Request, listPath(admin)+"add/"+preservedSuffix(r), http.StatusFound)
				return
			}
			http.Redirect(w, r.Request, preservedListPath(r, admin), http.StatusFound)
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
	plan, err := admin.planDeletion(r.Context(), []int64{id})
	if err != nil {
		web.ServerError(w, r, err)
		return
	}
	if len(plan.protected) > 0 {
		renderProtected(w, r, user, admin, plan, "Cannot delete "+admin.VerboseName)
		return
	}
	if r.Method == http.MethodPost {
		label := objectDisplay(admin, object, id)
		err := orm.Atomic(r.Context(), func(ctx context.Context) error {
			snapshot, err := admin.rowValues(ctx, id)
			if err != nil {
				return err
			}
			if err := admin.deleteIDs(ctx, []int64{id}); err != nil {
				return err
			}
			return admin.logDeletion(ctx, user, id, label,
				admin.snapshotValues(snapshot))
		})
		if err != nil {
			web.ServerError(w, r, err)
			return
		}
		admin.messageUser(r, user, messages.Success, admin.successMessage(label, "deleted"))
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
		http.Redirect(w, r.Request, preservedListPath(r, admin), http.StatusFound)
		return
	}
	var builder strings.Builder
	fmt.Fprintf(&builder, `<div class="module delete-confirmation"><p>Are you sure you want to delete <strong>%s</strong>?</p>`, html.EscapeString(objectDisplay(admin, object, id)))
	plan.writeSummary(&builder)
	fmt.Fprintf(&builder, `<form method="post">%s<button class="button danger" type="submit">%s</button>`,
		csrfField(r), html.EscapeString(siteText(r.Context(), "Delete")))
	if optionBool(admin.Options.ShowClose, true) {
		fmt.Fprintf(&builder, ` <a class="button secondary" href="%s">%s</a>`,
			html.EscapeString(preservedListPath(r, admin)), html.EscapeString(siteText(r.Context(), "Cancel")))
	}
	builder.WriteString(`</form></div>`)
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
	action += preservedSuffix(r)
	if objectID != nil {
		var tools strings.Builder
		fmt.Fprintf(&tools, `<a class="button secondary" href="%s%s/%s/%d/history/">%s</a>`,
			html.EscapeString(prefix), html.EscapeString(admin.AppLabel), strings.ToLower(admin.Name), *objectID, html.EscapeString(siteText(r.Context(), "History")))
		if admin.Options.ViewOnSite != nil && object != nil {
			if target := admin.Options.ViewOnSite(object); target != "" {
				fmt.Fprintf(&tools, `<a class="button secondary" href="%s">%s</a>`,
					html.EscapeString(target), html.EscapeString(siteText(r.Context(), "View on site")))
			}
		}
		if object != nil && optionBool(admin.Options.ShowDelete, true) {
			if allowed, err := admin.permissionAllowed(r.Context(), user, "delete", object); err == nil && allowed {
				fmt.Fprintf(&tools, `<a class="button secondary danger" href="%s%s/%s/%d/delete/%s">%s</a>`,
					html.EscapeString(prefix), html.EscapeString(admin.AppLabel), strings.ToLower(admin.Name), *objectID,
					html.EscapeString(preservedSuffix(r)),
					html.EscapeString(siteText(r.Context(), "Delete")))
			}
		}
		if tools.Len() > 0 {
			builder.WriteString(`<div class="object-tools">`)
			builder.WriteString(tools.String())
			builder.WriteString(`</div>`)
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
	r.Request = r.Request.WithContext(context.WithValue(r.Context(), editorKey{}, user))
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

func changelistWithQuery(r *web.Request, admin *ModelAdmin) string {
	target := listPath(admin)
	if r.URL.RawQuery != "" {
		target += "?" + r.URL.RawQuery
	}
	return target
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
	// SQLite and MySQL return booleans as integers.
	if number, ok := value.(int64); ok && (number == 0 || number == 1) {
		if field, found := admin.Field(name); found && field.Type == "BooleanField" {
			return displayValue(number == 1)
		}
	}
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
	case int32:
		return int64(typed)
	case int16:
		return int64(typed)
	case uint64:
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
		html.EscapeString(changelistWithQuery(r, admin)), html.EscapeString(siteText(r.Context(), "Back")))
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
		fmt.Fprintf(&builder, `<li>%s</li>`, html.EscapeString(objectLabel(r.Context(), admin, id)))
	}
	builder.WriteString(`</ul>`)
	if action.Name == "delete_selected" {
		plan, err := admin.planDeletion(r.Context(), ids)
		if err != nil {
			web.ServerError(w, r, err)
			return
		}
		plan.writeSummary(&builder)
	}
	if action.Preview != nil {
		if preview, err := action.Preview(r.Context(), ids); err == nil && preview != "" {
			fmt.Fprintf(&builder, `<pre class="preview">%s</pre>`, html.EscapeString(preview))
		}
	}
	target := changelistWithQuery(r, admin)
	fmt.Fprintf(&builder, `<form method="post" action="%s">%s`, html.EscapeString(target), csrfField(r))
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
		html.EscapeString(target), html.EscapeString(siteText(r.Context(), "Cancel")))
	page(w, r, user, siteText(r.Context(), "Confirm action"), builder.String())
}
