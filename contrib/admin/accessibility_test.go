package admin

import (
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/orm"
)

func TestAdminAccessibilityStructure(t *testing.T) {
	handler, cookie, ctx := newAdmin(t)
	item := createItem(t, ctx, "Accessible", true)

	dashboard := do(handler, http.MethodGet, "/admin/", cookie, nil)
	if dashboard.Code != http.StatusOK {
		t.Fatalf("dashboard = %d", dashboard.Code)
	}
	body := dashboard.Body.String()
	for _, want := range []string{
		`<html lang="en">`,
		`class="skip-link" href="#main"`,
		`<main id="main" tabindex="-1">`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("dashboard missing %q", want)
		}
	}

	schema, err := orm.SchemaFor[adminItem]()
	if err != nil {
		t.Fatal(err)
	}
	base := "/admin/" + schema.AppLabel + "/" + strings.ToLower(schema.Name) + "/"
	changelist := do(handler, http.MethodGet, base, cookie, nil)
	body = changelist.Body.String()
	for _, want := range []string{
		`<th scope="col">`,
		`aria-label="Search"`,
		`aria-label="Select row ` + strconv.FormatInt(item.ID, 10) + `"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("changelist missing %q", want)
		}
	}

	change := do(handler, http.MethodGet, base+strconv.FormatInt(item.ID, 10)+"/change/", cookie, nil)
	body = change.Body.String()
	for _, want := range []string{
		`<label for="id_Name">`,
		`id="id_Name"`,
		`name="Name"`,
		`href="` + base + strconv.FormatInt(item.ID, 10) + `/history/"`,
		`href="` + base + strconv.FormatInt(item.ID, 10) + `/delete/"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("change form missing %q", want)
		}
	}
}
