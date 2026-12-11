package admin

import (
	"context"
	"strings"

	"github.com/rroblf01/foundry/i18n"
	"github.com/rroblf01/foundry/orm"
)

// AdminSite customises the global admin chrome and ordering.
type AdminSite struct {
	// Title is used in the document title and as the header fallback.
	Title string
	// Header is the visible brand in the top bar.
	Header string
	// IndexTitle replaces the dashboard heading when set.
	IndexTitle string
	// Ordering lists app labels or "app/model" keys shown first.
	Ordering []string
	// CSS and JS are injected into every admin page.
	CSS string
	JS  string
	// Labels overrides admin UI strings. Missing keys fall back to i18n.
	Labels map[string]string
}

// DefaultSite is the process-wide admin configuration.
var DefaultSite = AdminSite{Title: "Foundry admin", Header: "Foundry admin"}

// SetSite replaces the admin configuration and returns a restore function.
func SetSite(site AdminSite) func() {
	previous := DefaultSite
	DefaultSite = site
	return func() { DefaultSite = previous }
}

// Unregister removes a model from the admin registry.
func Unregister(app, model string) bool {
	key := strings.ToLower(app) + "/" + strings.ToLower(model)
	if _, ok := registry[key]; !ok {
		return false
	}
	delete(registry, key)
	return true
}

// UnregisterModel removes a registered model type from the admin.
func UnregisterModel[T any]() bool {
	schema, err := orm.SchemaFor[T]()
	if err != nil {
		return false
	}
	return Unregister(schema.AppLabel, schema.Name)
}

// Text localises an admin UI string using Labels, then i18n, then the key.
func (s AdminSite) Text(ctx context.Context, key string) string {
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

func siteText(ctx context.Context, key string) string {
	return DefaultSite.Text(ctx, key)
}
