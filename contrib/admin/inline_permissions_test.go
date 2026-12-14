package admin

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3/contrib/auth"
	"github.com/rroblf01/foundry/v3/orm"
	"github.com/rroblf01/foundry/v3/web"
)

func TestInlinePermissions(t *testing.T) {
	handler, _, ctx := newAdmin(t)
	item := &adminItem{Name: "Parent"}
	if err := orm.Create(ctx, item); err != nil {
		t.Fatal(err)
	}
	if err := orm.Create(ctx, &adminNote{Item: orm.FK[adminItem]{Value: item, ID: item.ID}, Body: "inline note"}); err != nil {
		t.Fatal(err)
	}
	staff, err := auth.CreateUser(ctx, "inline-staff", "", "pw")
	if err != nil {
		t.Fatal(err)
	}
	staff.IsStaff = true
	if err := orm.Save(ctx, staff); err != nil {
		t.Fatal(err)
	}
	changePerm := &auth.Permission{AppLabel: "admin", Codename: "change_adminitem", Name: "Can change item"}
	if err := orm.Create(ctx, changePerm); err != nil {
		t.Fatal(err)
	}
	if err := staff.UserPermissions.Add(ctx, changePerm); err != nil {
		t.Fatal(err)
	}
	cookie := login(t, handler, "inline-staff", "pw")
	path := "/admin/admin/adminitem/" + strconv.FormatInt(item.ID, 10) + "/change/"
	page := do(handler, http.MethodGet, path, cookie, nil)
	if page.Code != http.StatusOK {
		t.Fatalf("change = %d", page.Code)
	}
	if strings.Contains(page.Body.String(), "inline note") {
		t.Fatal("inline rendered without its permission")
	}
	notePerm := &auth.Permission{AppLabel: "admin", Codename: "change_adminnote", Name: "Can change note"}
	if err := orm.Create(ctx, notePerm); err != nil {
		t.Fatal(err)
	}
	if err := staff.UserPermissions.Add(ctx, notePerm); err != nil {
		t.Fatal(err)
	}
	page = do(handler, http.MethodGet, path, cookie, nil)
	if page.Code != http.StatusOK || !strings.Contains(page.Body.String(), "inline note") {
		t.Fatalf("inline missing with permission: %d", page.Code)
	}
}

type customInlineParent struct {
	orm.Model
	Title string `foundry:"CharField,max_length=100"`
}

func (customInlineParent) Meta() orm.Meta {
	return orm.Meta{TableName: "custom_inline_parents"}
}

var customInlineSaves int

func init() {
	_ = orm.TryRegister[customInlineParent]()
	if err := Register[customInlineParent](Options{
		VerboseName: "Custom inline parents",
		ListDisplay: []string{"Title"},
		Inlines: []Inline{CustomInline(CustomInlineOptions{
			Label: "Custom inline", Editable: true,
			Render: func(r *web.Request, parentID int64) (string, error) {
				return `<div id="custom-inline">custom inline</div>`, nil
			},
			Save: func(ctx context.Context, r *web.Request, parentID int64) error {
				customInlineSaves++
				return nil
			},
		})},
	}); err != nil {
		panic(err)
	}
}

func TestCustomInline(t *testing.T) {
	handler, cookie, _ := newAdmin(t)
	add := do(handler, http.MethodGet, "/admin/admin/custominlineparent/add/", cookie, nil)
	if add.Code != http.StatusOK || !strings.Contains(add.Body.String(), `id="custom-inline"`) {
		t.Fatalf("custom inline add = %d %q", add.Code, add.Body.String())
	}
	before := customInlineSaves
	saved := do(handler, http.MethodPost, "/admin/admin/custominlineparent/add/", cookie,
		url.Values{"Title": {"Custom"}})
	if saved.Code != http.StatusFound {
		t.Fatalf("custom inline save = %d: %s", saved.Code, saved.Body.String())
	}
	if customInlineSaves <= before {
		t.Fatal("custom inline Save was not called")
	}
}
