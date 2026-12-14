package admin

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3/orm"
)

type customFormItem struct {
	orm.Model
	Title string `foundry:"CharField,max_length=100"`
}

func (customFormItem) Meta() orm.Meta { return orm.Meta{TableName: "custom_form_items"} }

type bannerForm struct{ Form }

var customFormCalls int
var customListFormCalls int

func (f bannerForm) AsDiv() string {
	return `<p id="custom-banner">Custom form</p>` + f.Form.AsDiv()
}

func init() {
	_ = orm.TryRegister[customFormItem]()
	if err := Register[customFormItem](Options{
		VerboseName:  "Custom form items",
		ListDisplay:  []string{"ID", "Title"},
		ListEditable: []string{"Title"},
		Form: func(fields []string) (Form, error) {
			customFormCalls++
			if fields != nil {
				customListFormCalls++
			}
			inner, err := NewForm[customFormItem](fields...)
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
	list := do(handler, http.MethodGet, "/admin/admin/customformitem/", cookie, nil)
	if !strings.Contains(list.Body.String(), `name="list_editable_`) {
		t.Fatalf("list editable control missing: %q", list.Body.String())
	}
	before := customListFormCalls
	savedList := do(handler, http.MethodPost, "/admin/admin/customformitem/", cookie, url.Values{
		"_save": {"Save"},
		"list_editable_" + strconv.FormatInt(item.ID, 10) + "_Title": {"Inline custom"},
	})
	if savedList.Code != http.StatusFound {
		t.Fatalf("list save = %d: %s", savedList.Code, savedList.Body.String())
	}
	if customListFormCalls <= before {
		t.Fatal("custom form factory was not used for list_editable")
	}
	if err := item.RefreshFromDB(ctx); err != nil {
		t.Fatal(err)
	}
	if item.Title != "Inline custom" {
		t.Fatalf("list title = %q", item.Title)
	}
	if customFormCalls == 0 {
		t.Fatal("custom form factory was never called")
	}
}
