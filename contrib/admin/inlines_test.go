package admin

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/orm"
)

type editableItem struct {
	orm.Model
	Name   string `foundry:"CharField,max_length=100"`
	Active bool   `foundry:"BooleanField,default=true"`
}

func (editableItem) Meta() orm.Meta { return orm.Meta{TableName: "editable_items"} }

type editableNote struct {
	orm.Model
	Item orm.FK[editableItem] `foundry:"ForeignKey,on_delete=CASCADE"`
	Body string               `foundry:"TextField"`
}

func (editableNote) Meta() orm.Meta { return orm.Meta{TableName: "editable_notes"} }

func init() {
	_ = orm.TryRegister[editableItem]()
	_ = orm.TryRegister[editableNote]()
	_ = Register[editableItem](Options{
		VerboseName: "Editable items",
		ListDisplay: []string{"Name", "Active"},
		Inlines:     []Inline{EditableInlineFor[editableNote]("Item", "Body")},
	})
}

func editablePaths(t *testing.T) (string, string) {
	t.Helper()
	schema, err := orm.SchemaFor[editableItem]()
	if err != nil {
		t.Fatal(err)
	}
	return "/admin/" + schema.AppLabel + "/" + strings.ToLower(schema.Name) + "/",
		"inline-" + strings.ToLower("editableNote")
}

func TestEditableInlineChangeAndDelete(t *testing.T) {
	handler, cookie, ctx := newAdmin(t)
	base, prefix := editablePaths(t)
	parent := &editableItem{Name: "Parent", Active: true}
	if err := orm.Create(ctx, parent); err != nil {
		t.Fatal(err)
	}
	existing := &editableNote{Body: "old body"}
	if err := existing.Item.Set(parent); err != nil {
		t.Fatal(err)
	}
	if err := orm.Create(ctx, existing); err != nil {
		t.Fatal(err)
	}
	changeURL := base + strconv.FormatInt(parent.ID, 10) + "/change/"
	page := do(handler, http.MethodGet, changeURL, cookie, nil)
	if page.Code != http.StatusOK {
		t.Fatalf("GET change = %d", page.Code)
	}
	for _, want := range []string{prefix + "-0-Body", "old body", prefix + "-1-Body"} {
		if !strings.Contains(page.Body.String(), want) {
			t.Errorf("change page missing %q", want)
		}
	}

	form := map[string]string{
		"Name":   "Parent updated",
		"Active": "on",
	}
	form[prefix+"-TOTAL_FORMS"] = "2"
	form[prefix+"-INITIAL_FORMS"] = "1"
	form[prefix+"-MIN_NUM_FORMS"] = "0"
	form[prefix+"-MAX_NUM_FORMS"] = "1000"
	form[prefix+"-0-id"] = strconv.FormatInt(existing.ID, 10)
	form[prefix+"-0-Body"] = "updated body"
	form[prefix+"-1-Body"] = "brand new"
	post := do(handler, http.MethodPost, changeURL, cookie, values(form))
	if post.Code != http.StatusFound {
		t.Fatalf("POST change = %d: %s", post.Code, post.Body.String())
	}
	notes, err := orm.Objects[editableNote]().Filter("Item", parent.ID).OrderBy("ID").All(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(notes) != 2 || notes[0].Body != "updated body" || notes[1].Body != "brand new" {
		t.Fatalf("notes = %+v", notes)
	}
	if reloaded, err := orm.Objects[editableItem]().Get(ctx, "ID", parent.ID); err != nil || reloaded.Name != "Parent updated" {
		t.Fatalf("parent = %+v, %v", reloaded, err)
	}

	deleteForm := map[string]string{
		"Name":   "Parent updated",
		"Active": "on",
	}
	deleteForm[prefix+"-TOTAL_FORMS"] = "1"
	deleteForm[prefix+"-INITIAL_FORMS"] = "1"
	deleteForm[prefix+"-0-id"] = strconv.FormatInt(notes[0].ID, 10)
	deleteForm[prefix+"-0-Body"] = "updated body"
	deleteForm[prefix+"-0-DELETE"] = "on"
	deleted := do(handler, http.MethodPost, changeURL, cookie, values(deleteForm))
	if deleted.Code != http.StatusFound {
		t.Fatalf("DELETE inline = %d: %s", deleted.Code, deleted.Body.String())
	}
	count, err := orm.Objects[editableNote]().Filter("Item", parent.ID).Count(ctx)
	if err != nil || count != 1 {
		t.Fatalf("notes after delete = %d, %v", count, err)
	}
}

func TestEditableInlineAddAndValidation(t *testing.T) {
	handler, cookie, ctx := newAdmin(t)
	base, prefix := editablePaths(t)
	parent := &editableItem{Name: "Parent", Active: true}
	if err := orm.Create(ctx, parent); err != nil {
		t.Fatal(err)
	}
	changeURL := base + strconv.FormatInt(parent.ID, 10) + "/change/"

	invalid := map[string]string{
		"Name":                    "Should roll back",
		"Active":                  "on",
		prefix + "-TOTAL_FORMS":   "1",
		prefix + "-INITIAL_FORMS": "0",
		prefix + "-MIN_NUM_FORMS": "0",
		prefix + "-MAX_NUM_FORMS": "1000",
		prefix + "-0-Body":        "",
	}
	response := do(handler, http.MethodPost, changeURL, cookie, values(invalid))
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "This field is required.") {
		t.Fatalf("invalid inline = %d %q", response.Code, response.Body.String())
	}
	reloaded, err := orm.Objects[editableItem]().Get(ctx, "ID", parent.ID)
	if err != nil || reloaded.Name != "Parent" {
		t.Fatalf("parent was not rolled back: %+v, %v", reloaded, err)
	}
	if count, err := orm.Objects[editableNote]().Filter("Item", parent.ID).Count(ctx); err != nil || count != 0 {
		t.Fatalf("invalid inline created notes: %d, %v", count, err)
	}

	addURL := base + "add/"
	addForm := map[string]string{
		"Name":                    "New parent",
		"Active":                  "on",
		prefix + "-TOTAL_FORMS":   "1",
		prefix + "-INITIAL_FORMS": "0",
		prefix + "-MIN_NUM_FORMS": "0",
		prefix + "-MAX_NUM_FORMS": "1000",
		prefix + "-0-Body":        "inline at creation",
	}
	created := do(handler, http.MethodPost, addURL, cookie, values(addForm))
	if created.Code != http.StatusFound {
		t.Fatalf("add = %d: %s", created.Code, created.Body.String())
	}
	newParent, err := orm.Objects[editableItem]().Filter("Name", "New parent").First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	notes, err := orm.Objects[editableNote]().Filter("Item", newParent.ID).All(ctx)
	if err != nil || len(notes) != 1 || notes[0].Body != "inline at creation" {
		t.Fatalf("inline notes = %+v, %v", notes, err)
	}
}

func values(input map[string]string) url.Values {
	out := make(url.Values, len(input))
	for key, value := range input {
		out.Set(key, value)
	}
	return out
}
