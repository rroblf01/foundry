package admin

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3/contrib/auth"
	"github.com/rroblf01/foundry/v3/orm"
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
		`class="admin-header"`,
		`class="admin-sidebar"`,
		`class="breadcrumbs"`,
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

	add := do(handler, http.MethodGet, base+"add/", cookie, nil)
	body = add.Body.String()
	for _, want := range []string{`class="skip-link" href="#main"`, `<main id="main"`, `<label for="id_Name">`} {
		if !strings.Contains(body, want) {
			t.Errorf("add form missing %q", want)
		}
	}

	deletePage := do(handler, http.MethodGet, base+strconv.FormatInt(item.ID, 10)+"/delete/", cookie, nil)
	body = deletePage.Body.String()
	for _, want := range []string{`class="skip-link" href="#main"`, `<main id="main"`, "Are you sure"} {
		if !strings.Contains(body, want) {
			t.Errorf("delete page missing %q", want)
		}
	}

	user, err := orm.Objects[auth.User]().Filter("Username", "root").First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	admin, ok := Lookup("admin", "adminitem")
	if !ok {
		t.Fatal("adminItem not registered")
	}
	if err := recordLog(ctx, user, admin, "add", item.ID, "Accessible", ""); err != nil {
		t.Fatal(err)
	}
	history := do(handler, http.MethodGet, base+strconv.FormatInt(item.ID, 10)+"/history/", cookie, nil)
	if !strings.Contains(history.Body.String(), `<th scope="col">When</th>`) {
		t.Errorf("history table missing column scope")
	}

	confirmation := do(handler, http.MethodPost, base, cookie, url.Values{
		"action": {"delete_selected"}, "_selected": {strconv.FormatInt(item.ID, 10)},
	})
	body = confirmation.Body.String()
	for _, want := range []string{`class="skip-link" href="#main"`, `<main id="main"`, "Confirm"} {
		if !strings.Contains(body, want) {
			t.Errorf("confirmation page missing %q", want)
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
