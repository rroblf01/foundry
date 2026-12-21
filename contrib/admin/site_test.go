package admin

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3/contrib/auth"
	"github.com/rroblf01/foundry/v3/i18n"
	"github.com/rroblf01/foundry/v3/orm"
	"github.com/rroblf01/foundry/v3/templates"
	"github.com/rroblf01/foundry/v3/web"
)

type siteTempItem struct {
	orm.Model
	Name string `foundry:"CharField,max_length=100"`
}

func (siteTempItem) Meta() orm.Meta { return orm.Meta{TableName: "site_temp_items"} }

func TestAdminSiteCustomization(t *testing.T) {
	_ = orm.TryRegister[siteTempItem]()
	if err := Register[siteTempItem](Options{VerboseName: "Site temp", ListDisplay: []string{"Name"}}); err != nil {
		t.Fatal(err)
	}
	restore := SetSite(AdminSite{
		Title:      "Acme control",
		Header:     "Acme admin",
		IndexTitle: "Acme dashboard",
		Ordering:   []string{"admin/adminnote", "admin/adminitem"},
		CSS:        ".acme{color:red}",
		JS:         `<script>window.acme=true</script>`,
		Labels: map[string]string{
			"Dashboard": "Panel", "Log out": "Salir", "Add": "Añadir",
		},
	})
	defer restore()
	handler, cookie, _ := newAdmin(t)
	dashboard := do(handler, http.MethodGet, "/admin/", cookie, nil)
	if dashboard.Code != http.StatusOK {
		t.Fatalf("dashboard = %d", dashboard.Code)
	}
	body := dashboard.Body.String()
	for _, want := range []string{
		"Acme dashboard", "Acme control", "Acme admin",
		".acme{color:red}", "window.acme=true", "Salir", "Añadir",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("dashboard missing %q", want)
		}
	}
	notes := strings.Index(body, "Notes")
	items := strings.Index(body, ">Items<")
	if notes < 0 || items < 0 || notes > items {
		t.Errorf("ordering notes=%d items=%d", notes, items)
	}

	if !Unregister("admin", "sitetempitem") {
		t.Fatal("Unregister did not remove the model")
	}
	dashboard = do(handler, http.MethodGet, "/admin/", cookie, nil)
	if strings.Contains(dashboard.Body.String(), "Site temp") {
		t.Fatal("unregistered model still appears")
	}
	if UnregisterModel[siteTempItem]() {
		t.Error("UnregisterModel removed an already-unregistered model")
	}
}

func TestAdminCustomPageTemplate(t *testing.T) {
	site := NewSite("Templated")
	site.PageTemplate = `<html><body>CUSTOM {{ Title }} {{ Content }}</body></html>`
	request := httptest.NewRequest(http.MethodGet, "/admin/", nil)
	request = request.WithContext(withSite(request.Context(), site))
	recorder := httptest.NewRecorder()
	page(recorder, &web.Request{Request: request}, &auth.User{Username: "root"}, "Dashboard", "<p>body</p>")
	body := recorder.Body.String()
	if !strings.Contains(body, "CUSTOM Dashboard <p>body</p>") {
		t.Fatalf("custom page template = %q", body)
	}

	dir := t.TempDir()
	adminDir := filepath.Join(dir, "admin")
	if err := os.MkdirAll(adminDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(adminDir, "page.html"), []byte(`FILE {{ Title }} {{ Content }}`), 0o644); err != nil {
		t.Fatal(err)
	}
	engine := templates.New(dir)
	site.PageTemplate = ""
	site.Templates = engine
	recorder = httptest.NewRecorder()
	page(recorder, &web.Request{Request: request}, &auth.User{Username: "root"}, "Dashboard", "<p>body</p>")
	if body := recorder.Body.String(); !strings.Contains(body, "FILE Dashboard <p>body</p>") {
		t.Fatalf("template file page = %q", body)
	}
	// A missing admin/page.html falls back to the built-in chrome.
	site.Templates = templates.New(t.TempDir())
	recorder = httptest.NewRecorder()
	page(recorder, &web.Request{Request: request}, &auth.User{Username: "root"}, "Dashboard", "<p>body</p>")
	if body := recorder.Body.String(); !strings.Contains(body, "admin-header") || !strings.Contains(body, "<p>body</p>") {
		t.Fatalf("fallback page = %q", body)
	}
}

func TestAdminCustomRoute(t *testing.T) {
	previous := append([]web.Pattern(nil), DefaultSite.ExtraRoutes...)
	t.Cleanup(func() { DefaultSite.ExtraRoutes = previous })
	DefaultSite.AddRoute("reports/", func(w http.ResponseWriter, r *web.Request) {
		_, _ = w.Write([]byte("custom report"))
	}, "reports")
	DefaultSite.AddRoute("protected-reports/", DefaultSite.RequireStaff(func(w http.ResponseWriter, r *web.Request) {
		_, _ = w.Write([]byte("staff report"))
	}), "protected-reports")
	handler, cookie, _ := newAdmin(t)
	custom := do(handler, http.MethodGet, "/admin/reports/", cookie, nil)
	if custom.Code != http.StatusOK || custom.Body.String() != "custom report" {
		t.Fatalf("custom route = %d %q", custom.Code, custom.Body.String())
	}
	protected := do(handler, http.MethodGet, "/admin/protected-reports/", cookie, nil)
	if protected.Code != http.StatusOK || protected.Body.String() != "staff report" {
		t.Fatalf("protected custom route = %d %q", protected.Code, protected.Body.String())
	}
	anonymous := do(handler, http.MethodGet, "/admin/protected-reports/", nil, nil)
	if anonymous.Code != http.StatusFound || !strings.Contains(anonymous.Header().Get("Location"), "/admin/login/") {
		t.Fatalf("anonymous custom route = %d %q", anonymous.Code, anonymous.Header().Get("Location"))
	}
}

func TestAdminLocalization(t *testing.T) {
	catalog := i18n.NewCatalog("es")
	catalog.Messages["Dashboard"] = i18n.Translation{ID: "Dashboard", Strings: []string{"Panel"}}
	catalog.Messages["Log out"] = i18n.Translation{ID: "Log out", Strings: []string{"Salir"}}
	catalog.Messages["Add"] = i18n.Translation{ID: "Add", Strings: []string{"Añadir"}}
	bundle := i18n.NewBundle("en")
	bundle.Add(catalog)
	i18n.SetDefaultBundle(bundle)
	t.Cleanup(i18n.Reset)

	handler, cookie, _ := newAdmin(t)
	handler = i18n.LocaleMiddleware{Bundle: bundle, DefaultLocale: "en"}.Process(handler)
	page := do(handler, http.MethodGet, "/admin/?lang=es", cookie, nil)
	if page.Code != http.StatusOK {
		t.Fatalf("dashboard = %d", page.Code)
	}
	for _, want := range []string{"Panel", "Salir", "Añadir"} {
		if !strings.Contains(page.Body.String(), want) {
			t.Errorf("localized dashboard missing %q", want)
		}
	}
}
