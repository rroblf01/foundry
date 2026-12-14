package admin

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v2/contrib/auth"
	"github.com/rroblf01/foundry/v2/orm"
	"github.com/rroblf01/foundry/v2/web"
)

func TestThemeLogoFaviconAndRTL(t *testing.T) {
	site := NewSite("Themed")
	site.Language = "es"
	site.Direction = "rtl"
	site.Logo = "/static/logo.svg"
	site.Favicon = "/static/favicon.ico"
	site.Theme = Theme{Background: "#101010", Accent: "#123456", Danger: "#ff0000"}
	site.CSS = ".custom{color:red}"
	request := httptest.NewRequest(http.MethodGet, "/admin/", nil)
	request = request.WithContext(withSite(request.Context(), site))
	recorder := httptest.NewRecorder()
	page(recorder, &web.Request{Request: request}, &auth.User{Username: "root"}, "Dashboard", "<p>body</p>")
	body := recorder.Body.String()
	for _, want := range []string{
		`<html lang="es" dir="rtl">`,
		`<link rel="icon" href="/static/favicon.ico">`,
		`class="admin-logo" src="/static/logo.svg"`,
		`:root{--admin-bg:#101010;--admin-accent:#123456;--admin-danger:#ff0000;}`,
		`[dir=rtl] body{text-align:right}`,
		`.custom{color:red}`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("theme page missing %q", want)
		}
	}
}

func TestSensitiveFieldMaskingHelpers(t *testing.T) {
	admin := &ModelAdmin{Options: Options{SensitiveFields: []string{"Secret"}}}
	if got := admin.displayColumn("Secret", "top-secret"); got != MaskedValue {
		t.Fatalf("masked display = %q", got)
	}
	if got := admin.displayColumn("Name", "visible"); got != "visible" {
		t.Fatalf("visible display = %q", got)
	}
	masked := admin.maskedValues(map[string]any{"Name": "visible", "Secret": "top-secret"})
	if masked["Secret"] != MaskedValue || masked["Name"] != "visible" {
		t.Fatalf("masked values = %#v", masked)
	}
	snapshot := admin.snapshotValues(map[string]any{"Name": "visible", "Secret": "top-secret"})
	if _, ok := snapshot["Secret"]; ok {
		t.Fatalf("snapshot retained sensitive value: %#v", snapshot)
	}
	if snapshot["Name"] != "visible" {
		t.Fatalf("snapshot = %#v", snapshot)
	}
	readonly := admin.readonlyField(Field{Name: "Secret"}, "top-secret")
	if strings.Contains(readonly, "top-secret") || !strings.Contains(readonly, MaskedValue) {
		t.Fatalf("readonly leaked secret: %s", readonly)
	}
}

func TestSensitiveFieldChangelistAndValidation(t *testing.T) {
	handler, cookie, ctx := newAdmin(t)
	item := createItem(t, ctx, "Top Secret", true)
	admin := modelAdminForTest(t, "adminItem")
	original := admin.Options.SensitiveFields
	admin.Options.SensitiveFields = []string{"Name"}
	defer func() { admin.Options.SensitiveFields = original }()

	page := do(handler, http.MethodGet, "/admin/admin/adminitem/", cookie, nil)
	body := page.Body.String()
	if strings.Contains(body, "Top Secret") {
		t.Fatalf("changelist leaked a sensitive value:\n%s", body)
	}
	if !strings.Contains(body, MaskedValue) {
		t.Fatalf("changelist did not render the mask:\n%s", body)
	}

	changePath := "/admin/admin/adminitem/" + strconv.FormatInt(item.ID, 10) + "/change/"
	response := do(handler, http.MethodPost, changePath, cookie, url.Values{"Name": {"Updated Secret"}, "Active": {"on"}})
	if response.Code != http.StatusFound {
		t.Fatalf("change status = %d: %s", response.Code, response.Body.String())
	}
	entry, err := orm.Objects[LogEntry]().Filter("ObjectID", item.ID).OrderBy("-ID").First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(entry.ChangeMessage, "Top Secret") || strings.Contains(entry.ChangeMessage, "Updated Secret") {
		t.Fatalf("history message leaked a sensitive value: %s", entry.ChangeMessage)
	}
	if !strings.Contains(entry.ChangeMessage, MaskedValue) {
		t.Fatalf("history message did not mask the value: %s", entry.ChangeMessage)
	}
	var snapshot map[string]any
	if err := json.Unmarshal([]byte(entry.Snapshot), &snapshot); err != nil {
		t.Fatal(err)
	}
	if _, ok := snapshot["Name"]; ok {
		t.Fatalf("history snapshot retained a sensitive field: %#v", snapshot)
	}

	site := NewSite("sensitive-validation")
	if err := RegisterOn[adminItem](site, Options{SensitiveFields: []string{"Missing"}}); err == nil {
		t.Fatal("unknown SensitiveFields entry was accepted")
	}
}
