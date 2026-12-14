package admin

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v2/orm"
)

type fieldOrderItem struct {
	orm.Model
	Title     string    `foundry:"CharField,max_length=100"`
	Body      string    `foundry:"TextField"`
	Secret    string    `foundry:"CharField,max_length=100"`
	Published bool      `foundry:"BooleanField,default=false"`
	Created   time.Time `foundry:"DateTimeField,auto_now_add"`
}

func (fieldOrderItem) Meta() orm.Meta { return orm.Meta{TableName: "field_order_items"} }

type excludeControlItem struct {
	orm.Model
	Title  string `foundry:"CharField,max_length=100"`
	Secret string `foundry:"CharField,max_length=100"`
}

func (excludeControlItem) Meta() orm.Meta {
	return orm.Meta{TableName: "exclude_control_items"}
}

type readonlyControlItem struct {
	orm.Model
	Title  string `foundry:"CharField,max_length=100"`
	Secret string `foundry:"CharField,max_length=100"`
}

func (readonlyControlItem) Meta() orm.Meta {
	return orm.Meta{TableName: "readonly_control_items"}
}

func init() {
	_ = orm.TryRegister[fieldOrderItem]()
	_ = orm.TryRegister[excludeControlItem]()
	_ = orm.TryRegister[readonlyControlItem]()
	if err := Register[fieldOrderItem](Options{
		VerboseName:    "Ordered items",
		ListDisplay:    []string{"Title", "Published"},
		Fields:         []string{"Published", "Title", "Created"},
		ReadOnlyFields: []string{"Created"},
	}); err != nil {
		panic(err)
	}
	if err := Register[excludeControlItem](Options{
		VerboseName: "Excluded items",
		ListDisplay: []string{"Title"},
		Exclude:     []string{"Secret"},
	}); err != nil {
		panic(err)
	}
	if err := Register[readonlyControlItem](Options{
		VerboseName:    "Readonly items",
		ListDisplay:    []string{"Title"},
		ReadOnlyFields: []string{"Secret"},
	}); err != nil {
		panic(err)
	}
}

func TestFieldsOrderAndReadOnly(t *testing.T) {
	handler, cookie, _ := newAdmin(t)
	add := do(handler, http.MethodGet, "/admin/admin/fieldorderitem/add/", cookie, nil)
	if add.Code != http.StatusOK {
		t.Fatalf("add status = %d", add.Code)
	}
	body := add.Body.String()
	if !strings.Contains(body, `name="Published"`) || !strings.Contains(body, `name="Title"`) {
		t.Fatalf("fields missing: %q", body)
	}
	if strings.Contains(body, `name="Body"`) || strings.Contains(body, `name="Secret"`) {
		t.Error("fields outside Fields were rendered")
	}
	published := strings.Index(body, `name="Published"`)
	title := strings.Index(body, `name="Title"`)
	created := strings.Index(body, "<label>Created</label>")
	if !(published >= 0 && title > published && created > title) {
		t.Errorf("order = published %d, title %d, created %d", published, title, created)
	}
	if !strings.Contains(body, `<div class="readonly">-</div>`) {
		t.Error("read-only placeholder missing")
	}

	added := do(handler, http.MethodPost, "/admin/admin/fieldorderitem/add/", cookie, url.Values{
		"Title": {"Ordered"}, "Published": {"on"},
	})
	if added.Code != http.StatusFound {
		t.Fatalf("add = %d: %s", added.Code, added.Body.String())
	}
	item, err := orm.Objects[fieldOrderItem]().Filter("Title", "Ordered").First(handlerContext(t))
	if err != nil {
		t.Fatal(err)
	}
	if !item.Published || item.Body != "" || item.Secret != "" {
		t.Fatalf("item = %+v", item)
	}
	change := do(handler, http.MethodGet, "/admin/admin/fieldorderitem/"+strconv.FormatInt(item.ID, 10)+"/change/", cookie, nil)
	if change.Code != http.StatusOK || !strings.Contains(change.Body.String(), `<div class="form-row readonly"><label>Created</label><div class="readonly">`) {
		t.Fatalf("change readonly = %d %q", change.Code, change.Body.String())
	}
}

func TestExcludeRemovesField(t *testing.T) {
	handler, cookie, _ := newAdmin(t)
	add := do(handler, http.MethodGet, "/admin/admin/excludecontrolitem/add/", cookie, nil)
	body := add.Body.String()
	if !strings.Contains(body, `name="Title"`) {
		t.Fatalf("title missing: %q", body)
	}
	if strings.Contains(body, `name="Secret"`) || strings.Contains(body, "<label>Secret</label>") {
		t.Error("excluded field was rendered")
	}
	added := do(handler, http.MethodPost, "/admin/admin/excludecontrolitem/add/", cookie, url.Values{"Title": {"Kept"}})
	if added.Code != http.StatusFound {
		t.Fatalf("add = %d: %s", added.Code, added.Body.String())
	}
	item, err := orm.Objects[excludeControlItem]().Filter("Title", "Kept").First(handlerContext(t))
	if err != nil || item.Secret != "" {
		t.Fatalf("item = %+v, %v", item, err)
	}
}

func TestReadOnlyFieldsWithoutFieldList(t *testing.T) {
	handler, cookie, _ := newAdmin(t)
	add := do(handler, http.MethodGet, "/admin/admin/readonlycontrolitem/add/", cookie, nil)
	body := add.Body.String()
	if !strings.Contains(body, `name="Title"`) {
		t.Fatalf("title missing: %q", body)
	}
	title := strings.Index(body, `name="Title"`)
	secret := strings.Index(body, "<label>Secret</label>")
	if secret < title || !strings.Contains(body, `<label>Secret</label><div class="readonly">-</div>`) {
		t.Errorf("read-only field position = title %d, secret %d body %q", title, secret, body)
	}
	item := &readonlyControlItem{Title: "Shown", Secret: "hidden"}
	if err := orm.Create(handlerContext(t), item); err != nil {
		t.Fatal(err)
	}
	change := do(handler, http.MethodGet, "/admin/admin/readonlycontrolitem/"+strconv.FormatInt(item.ID, 10)+"/change/", cookie, nil)
	if !strings.Contains(change.Body.String(), `<label>Secret</label><div class="readonly">hidden</div>`) {
		t.Fatalf("read-only value missing: %q", change.Body.String())
	}
}

type invalidControlItem struct {
	orm.Model
	Name string `foundry:"CharField,max_length=10"`
}

func (invalidControlItem) Meta() orm.Meta { return orm.Meta{TableName: "invalid_control_items"} }

func init() { _ = orm.TryRegister[invalidControlItem]() }

func TestFieldControlValidation(t *testing.T) {
	cases := []struct {
		options Options
		want    string
	}{
		{Options{Fields: []string{"Missing"}}, "Fields references unknown field"},
		{Options{Exclude: []string{"Missing"}}, "Exclude references unknown field"},
		{Options{ReadOnlyFields: []string{"Missing"}}, "ReadOnlyFields references unknown field"},
		{Options{Fields: []string{"Name"}, Exclude: []string{"Name"}}, "Fields and Exclude cannot both"},
		{Options{Fields: []string{"Name"}, Fieldsets: []Fieldset{{Fields: []Field{{Name: "Name"}}}}}, "Fields and Fieldsets cannot both"},
	}
	for _, test := range cases {
		err := Register[invalidControlItem](test.options)
		if err == nil || !strings.Contains(err.Error(), test.want) {
			t.Errorf("Register(%+v) error = %v, want %q", test.options, err, test.want)
		}
	}
}
