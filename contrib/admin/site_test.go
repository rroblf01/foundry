package admin

import (
	"net/http"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v2/i18n"
	"github.com/rroblf01/foundry/v2/orm"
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
