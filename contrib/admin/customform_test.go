package admin

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/orm"
)

type customFormItem struct {
	orm.Model
	Title string `foundry:"CharField,max_length=100"`
}

func (customFormItem) Meta() orm.Meta { return orm.Meta{TableName: "custom_form_items"} }

type bannerForm struct{ Form }

func (f bannerForm) AsDiv() string {
	return `<p id="custom-banner">Custom form</p>` + f.Form.AsDiv()
}

func init() {
	_ = orm.TryRegister[customFormItem]()
	if err := Register[customFormItem](Options{
		VerboseName: "Custom form items",
		ListDisplay: []string{"Title"},
		Form: func() (Form, error) {
			inner, err := NewForm[customFormItem]()
			if err != nil {
				return nil, err
			}
			return bannerForm{Form: inner}, nil
		},
	}); err != nil {
		panic(err)
	}
}

func TestCustomAdminForm(t *testing.T) {
	handler, cookie, ctx := newAdmin(t)
	add := do(handler, http.MethodGet, "/admin/admin/customformitem/add/", cookie, nil)
	if add.Code != http.StatusOK {
		t.Fatalf("add = %d", add.Code)
	}
	body := add.Body.String()
	if !strings.Contains(body, `id="custom-banner"`) || !strings.Contains(body, `name="Title"`) {
		t.Fatalf("custom form output = %q", body)
	}
	saved := do(handler, http.MethodPost, "/admin/admin/customformitem/add/", cookie, url.Values{"Title": {"Custom"}})
	if saved.Code != http.StatusFound {
		t.Fatalf("save = %d: %s", saved.Code, saved.Body.String())
	}
	item, err := orm.Objects[customFormItem]().Filter("Title", "Custom").First(ctx)
	if err != nil || item.Title != "Custom" {
		t.Fatalf("item = %+v, %v", item, err)
	}
}
