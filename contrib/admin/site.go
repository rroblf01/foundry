package admin

import (
	"context"
	"net/http"
	"strings"
	"sync"

	"github.com/rroblf01/foundry/v3/i18n"
	"github.com/rroblf01/foundry/v3/orm"
	"github.com/rroblf01/foundry/v3/templates"
	"github.com/rroblf01/foundry/v3/web"
)

type siteRegistry struct {
	mu     sync.RWMutex
	models map[string]*ModelAdmin
}

// AdminSite owns an independent admin registry and its chrome. Multiple sites
// can coexist in one process; the package-level functions operate on
// DefaultSite.
type AdminSite struct {
	// Title is used in the document title and as the header fallback.
	Title string
	// Header is the visible brand in the top bar.
	Header string
	// IndexTitle replaces the dashboard heading when set.
	IndexTitle string
	// BasePath is the URL prefix where Site.URLs is mounted. It defaults to
	// "/admin/".
	BasePath string
	// Namespace prefixes URL route names. It defaults to "admin"; independent
	// sites should use different namespaces.
	Namespace string
	// SiteURL is the "View site" link in the header. Empty means "/"; "-"
	// hides the link.
	SiteURL string
	// Ordering lists app labels or "app/model" keys shown first.
	Ordering []string
	// CSS and JS are injected into every admin page.
	CSS string
	JS  string
	// Language sets the html lang attribute; empty defaults to "en".
	Language string
	// Direction sets html dir ("ltr", "rtl" or "auto"). Empty omits it.
	Direction string
	// Logo and Favicon are optional URLs for the header brand and favicon.
	Logo    string
	Favicon string
	// Theme overrides the default palette. Empty fields keep the defaults.
	Theme Theme
	// Labels overrides admin UI strings. Missing keys fall back to i18n.
	Labels map[string]string
	// PageTemplate is an optional Go/Django-style template source used to
	// render every admin page instead of the built-in layout. It receives the
	// page context (Title, SiteTitle, Content, Sidebar, Breadcrumbs, Messages,
	// CSS, JS, User, Prefix, ...). HTML fragments are wrapped as safe values.
	PageTemplate string
	// Templates is an optional template engine used to load admin/page.html
	// when PageTemplate is empty. A missing template falls back to the
	// built-in layout.
	Templates *templates.Engine
	// ExtraRoutes holds additional admin URL patterns added with AddRoute.
	// They are appended to Site.URLs with the site context bound.
	ExtraRoutes []web.Pattern

	registry *siteRegistry
}

// Theme overrides the admin CSS variables. Empty values keep the defaults.
type Theme struct {
	Background string
	Foreground string
	Card       string
	Header     string
	HeaderText string
	Border     string
	Hover      string
	Muted      string
	Accent     string
	Danger     string
}

// NewSite returns an independent admin site. The title may be empty.
func NewSite(title string) *AdminSite {
	site := &AdminSite{Title: title, Header: title, Namespace: slugNamespace(title)}
	site.ensureRegistry()
	return site
}

func slugNamespace(value string) string {
	var builder strings.Builder
	lastDash := false
	for _, r := range strings.ToLower(value) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			builder.WriteRune(r)
			lastDash = false
		case !lastDash && builder.Len() > 0:
			builder.WriteByte('-')
			lastDash = true
		}
	}
	out := strings.Trim(builder.String(), "-")
	if out == "" {
		return "admin"
	}
	return out
}

// NamespaceName returns the URL namespace, defaulting to "admin".
func (s *AdminSite) NamespaceName() string {
	if strings.TrimSpace(s.Namespace) == "" {
		return "admin"
	}
	return s.Namespace
}

// AddRoute registers an extra route in this admin site's URL configuration.
// Pattern is relative to the site root (for example "reports/"); the handler
// runs with the admin site bound in the request context. Use RequireStaff for
// custom admin views that should require an authenticated staff user.
func (s *AdminSite) AddRoute(pattern string, handler web.Handler, name string) {
	routeName := s.NamespaceName()
	if name != "" {
		routeName += ":" + name
	}
	s.ExtraRoutes = append(s.ExtraRoutes, web.Path(pattern, s.bind(handler), routeName))
}

// RequireStaff wraps a custom admin handler with the same staff/superuser
// check used by built-in admin views.
func (s *AdminSite) RequireStaff(next web.Handler) web.Handler {
	return func(w http.ResponseWriter, r *web.Request) {
		if _, ok := staffUser(w, r); !ok {
			return
		}
		next(w, r)
	}
}

// DefaultSite is the process-wide admin configuration.
var DefaultSite = func() *AdminSite {
	site := NewSite("Foundry admin")
	site.Namespace = "admin"
	return site
}()

// SetSite replaces the default site configuration and returns a restore
// function. The registry is preserved.
func SetSite(site AdminSite) func() {
	previous := *DefaultSite
	registry := DefaultSite.registry
	*DefaultSite = site
	if DefaultSite.registry == nil {
		DefaultSite.registry = registry
	}
	return func() { *DefaultSite = previous }
}

func (s *AdminSite) ensureRegistry() *siteRegistry {
	if s.registry == nil {
		s.registry = &siteRegistry{models: make(map[string]*ModelAdmin)}
	}
	if s.registry.models == nil {
		s.registry.models = make(map[string]*ModelAdmin)
	}
	return s.registry
}

// Prefix returns the normalized mount path, always with leading and trailing
// slashes.
func (s *AdminSite) Prefix() string {
	prefix := strings.TrimSpace(s.BasePath)
	if prefix == "" {
		prefix = "/admin/"
	}
	if !strings.HasPrefix(prefix, "/") {
		prefix = "/" + prefix
	}
	if !strings.HasSuffix(prefix, "/") {
		prefix += "/"
	}
	return prefix
}

func (s *AdminSite) lookupKey(key string) (*ModelAdmin, bool) {
	store := s.ensureRegistry()
	store.mu.RLock()
	defer store.mu.RUnlock()
	admin, ok := store.models[strings.ToLower(key)]
	return admin, ok
}

func (s *AdminSite) store(key string, admin *ModelAdmin) {
	store := s.ensureRegistry()
	store.mu.Lock()
	store.models[strings.ToLower(key)] = admin
	store.mu.Unlock()
}

func (s *AdminSite) remove(key string) bool {
	store := s.ensureRegistry()
	store.mu.Lock()
	defer store.mu.Unlock()
	key = strings.ToLower(key)
	if _, ok := store.models[key]; !ok {
		return false
	}
	delete(store.models, key)
	return true
}

// Lookup finds a model admin in this site by app label and model name.
func (s *AdminSite) Lookup(app, model string) (*ModelAdmin, bool) {
	return s.lookupKey(strings.ToLower(app) + "/" + strings.ToLower(model))
}

// Registered returns every admin in this site sorted by app and model name.
func (s *AdminSite) Registered() []*ModelAdmin {
	store := s.ensureRegistry()
	store.mu.RLock()
	out := make([]*ModelAdmin, 0, len(store.models))
	for _, admin := range store.models {
		out = append(out, admin)
	}
	store.mu.RUnlock()
	sortAdmins(out)
	if len(s.Ordering) == 0 {
		return out
	}
	ordered := make([]*ModelAdmin, 0, len(out))
	seen := make(map[string]bool, len(out))
	for _, token := range s.Ordering {
		token = strings.ToLower(strings.TrimSpace(token))
		if token == "" {
			continue
		}
		for _, admin := range out {
			key := strings.ToLower(admin.AppLabel) + "/" + strings.ToLower(admin.Name)
			if seen[key] {
				continue
			}
			if token == strings.ToLower(admin.AppLabel) || token == key {
				ordered = append(ordered, admin)
				seen[key] = true
			}
		}
	}
	for _, admin := range out {
		key := strings.ToLower(admin.AppLabel) + "/" + strings.ToLower(admin.Name)
		if !seen[key] {
			ordered = append(ordered, admin)
		}
	}
	return ordered
}

// Reset clears this site's registry. It is meant for tests.
func (s *AdminSite) Reset() {
	store := s.ensureRegistry()
	store.mu.Lock()
	store.models = make(map[string]*ModelAdmin)
	store.mu.Unlock()
}

// Unregister removes a model from this site.
func (s *AdminSite) Unregister(app, model string) bool {
	return s.remove(strings.ToLower(app) + "/" + strings.ToLower(model))
}

// Unregister removes a model from the default site registry.
func Unregister(app, model string) bool {
	return DefaultSite.Unregister(app, model)
}

// UnregisterModel removes a registered model type from the default site.
func UnregisterModel[T any]() bool {
	schema, err := orm.SchemaFor[T]()
	if err != nil {
		return false
	}
	return Unregister(schema.AppLabel, schema.Name)
}

// Text localises an admin UI string using Labels, then i18n, then the key.
func (s *AdminSite) Text(ctx context.Context, key string) string {
	if s.Labels != nil {
		if value := s.Labels[key]; value != "" {
			return value
		}
	}
	if translated := i18n.Gettext(ctx, key); translated != key {
		return translated
	}
	return key
}

type siteContextKey struct{}

func withSite(ctx context.Context, site *AdminSite) context.Context {
	return context.WithValue(ctx, siteContextKey{}, site)
}

// siteFrom returns the site bound to a request context, or DefaultSite.
func siteFrom(ctx context.Context) *AdminSite {
	if site, ok := ctx.Value(siteContextKey{}).(*AdminSite); ok && site != nil {
		return site
	}
	return DefaultSite
}

func siteText(ctx context.Context, key string) string {
	return siteFrom(ctx).Text(ctx, key)
}
