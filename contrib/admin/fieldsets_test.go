package admin

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v2/orm"
)

type fieldsetItem struct {
	orm.Model
	Title     string    `foundry:"CharField,max_length=100"`
	Body      string    `foundry:"TextField"`
	Published bool      `foundry:"BooleanField,default=false"`
	Secret    string    `foundry:"CharField,max_length=100"`
	Created   time.Time `foundry:"DateTimeField,auto_now_add"`
}

func (fieldsetItem) Meta() orm.Meta { return orm.Meta{TableName: "fieldset_items"} }

func init() {
	_ = orm.TryRegister[fieldsetItem]()
	err := Register[fieldsetItem](Options{
		VerboseName: "Fieldset items",
		ListDisplay: []string{"Title", "Published"},
		Fieldsets: []Fieldset{
			{
				Name:        "Content",
				Classes:     "wide",
				Description: "Main content",
				Fields: []Field{
					{Name: "Title", Classes: "title-field", Description: "Public title"},
					{Name: "Body"},
				},
			},
			{
				Name:   "Settings",
				Fields: []Field{{Name: "Published"}},
			},
			{
				Name:   "Metadata",
				Fields: []Field{{Name: "Created"}},
			},
		},
	})
	if err != nil {
		panic(err)
	}
}

func TestFieldsetsRenderAndFilterFields(t *testing.T) {
	handler, cookie, _ := newAdmin(t)
	add := do(handler, http.MethodGet, "/admin/admin/fieldsetitem/add/", cookie, nil)
	if add.Code != http.StatusOK {
		t.Fatalf("add status = %d", add.Code)
	}
	body := add.Body.String()
	for _, want := range []string{
		`<fieldset class="module aligned wide">`,
		`<h2>Content</h2>`,
		`<div class="description">Main content</div>`,
		`class="form-row title-field"`,
		`<p class="help">Public title</p>`,
		`name="Title"`,
		`name="Body"`,
		`<h2>Settings</h2>`,
		`name="Published"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("add page is missing %q", want)
		}
	}
	if strings.Contains(body, `name="Secret"`) || strings.Contains(body, "<label>Secret</label>") {
		t.Error("field omitted from every fieldset was rendered")
	}
	title := strings.Index(body, `name="Title"`)
	bodyField := strings.Index(body, `name="Body"`)
	published := strings.Index(body, `name="Published"`)
	settings := strings.Index(body, "<h2>Settings</h2>")
	metadata := strings.Index(body, "<h2>Metadata</h2>")
	created := strings.Index(body, "<label>Created</label>")
	if !(title < bodyField && bodyField < settings && settings < published && published < metadata && metadata < created) {
		t.Errorf("field order = title %d, body %d, published %d, settings %d, metadata %d, created %d",
			title, bodyField, published, settings, metadata, created)
	}
	if !strings.Contains(body, `<div class="readonly">-</div>`) {
		t.Error("read-only Created placeholder is missing on add")
	}

	added := do(handler, http.MethodPost, "/admin/admin/fieldsetitem/add/", cookie, url.Values{
		"Title": {"Grouped"}, "Body": {"Text"}, "Published": {"on"},
	})
	if added.Code != http.StatusFound {
		t.Fatalf("add = %d: %s", added.Code, added.Body.String())
	}
	item, err := orm.Objects[fieldsetItem]().Filter("Title", "Grouped").First(handlerContext(t))
	if err != nil {
		t.Fatal(err)
	}
	if item.Body != "Text" || !item.Published {
		t.Fatalf("item = %+v", item)
	}

	change := do(handler, http.MethodGet, "/admin/admin/fieldsetitem/"+strconv.FormatInt(item.ID, 10)+"/change/", cookie, nil)
	if change.Code != http.StatusOK {
		t.Fatalf("change status = %d", change.Code)
	}
	body = change.Body.String()
	if !strings.Contains(body, `<fieldset class="module aligned wide">`) || !strings.Contains(body, `name="Title"`) {
		t.Fatalf("change fieldsets = %q", body)
	}
	if !strings.Contains(body, `value="Grouped"`) {
		t.Error("change form has no Title value")
	}
	if strings.Contains(body, `name="Secret"`) {
		t.Error("Secret field was rendered on change")
	}
	if !strings.Contains(body, `<label>Created</label><div class="readonly">`) {
		t.Error("read-only Created value is missing on change")
	}
}

func TestFieldsetsValidation(t *testing.T) {
	if err := Register[badFieldsetItem](Options{Fieldsets: []Fieldset{{
		Name: "Bad", Fields: []Field{{Name: "Missing"}},
	}}}); err == nil || !strings.Contains(err.Error(), "Fieldsets references unknown field") {
		t.Fatalf("invalid fieldset error = %v", err)
	}
}

type badFieldsetItem struct {
	orm.Model
	Name string `foundry:"CharField,max_length=10"`
}

func (badFieldsetItem) Meta() orm.Meta { return orm.Meta{TableName: "bad_fieldset_items"} }

func init() { _ = orm.TryRegister[badFieldsetItem]() }
func handlerContext(t *testing.T) context.Context {
	t.Helper()
	return context.Background()
}
