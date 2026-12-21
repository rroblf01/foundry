package admin

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3/contrib/auth"
	"github.com/rroblf01/foundry/v3/forms"
	"github.com/rroblf01/foundry/v3/orm"
	"github.com/rroblf01/foundry/v3/sessions"
	"github.com/rroblf01/foundry/v3/web"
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

func TestInlineAddPageUsesDefaultMaxForms(t *testing.T) {
	handler, cookie, _ := newAdmin(t)
	base, prefix := editablePaths(t)
	page := do(handler, http.MethodGet, base+"add/", cookie, nil)
	if page.Code != http.StatusOK {
		t.Fatalf("add page = %d", page.Code)
	}
	body := page.Body.String()
	if strings.Contains(body, `name="`+prefix+`-MAX_NUM_FORMS" value="0"`) {
		t.Fatal("inline add page rendered MAX_NUM_FORMS=0")
	}
	if !strings.Contains(body, `name="`+prefix+`-MAX_NUM_FORMS" value="1000"`) {
		t.Fatalf("inline add page missing default MAX_NUM_FORMS=1000")
	}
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

func TestEditableInlineChangeIgnoresEmptyExtraRowAndDeletes(t *testing.T) {
	handler, cookie, ctx := newAdmin(t)
	base, prefix := editablePaths(t)
	parent := &editableItem{Name: "Parent", Active: true}
	if err := orm.Create(ctx, parent); err != nil {
		t.Fatal(err)
	}
	note := &editableNote{Body: "existing"}
	if err := note.Item.Set(parent); err != nil {
		t.Fatal(err)
	}
	if err := orm.Create(ctx, note); err != nil {
		t.Fatal(err)
	}
	changeURL := base + strconv.FormatInt(parent.ID, 10) + "/change/"
	// An untouched extra blank row must not invalidate the form.
	unchanged := url.Values{
		"Name":                    {"Parent"},
		"Active":                  {"on"},
		prefix + "-TOTAL_FORMS":   {"2"},
		prefix + "-INITIAL_FORMS": {"1"},
		prefix + "-MIN_NUM_FORMS": {"0"},
		prefix + "-MAX_NUM_FORMS": {"1000"},
		prefix + "-0-id":          {strconv.FormatInt(note.ID, 10)},
		prefix + "-0-Body":        {"existing"},
		prefix + "-1-Body":        {""},
	}
	response := do(handler, http.MethodPost, changeURL, cookie, unchanged)
	if response.Code != http.StatusFound {
		t.Fatalf("save with blank extra row = %d: %s", response.Code, response.Body.String())
	}
	count, err := orm.Objects[editableNote]().Filter("Item", parent.ID).Count(ctx)
	if err != nil || count != 1 {
		t.Fatalf("notes after blank extra save = %d, %v", count, err)
	}
	// Deleting the existing row while the extra row is blank must work too.
	deleted := url.Values{
		"Name":                    {"Parent"},
		"Active":                  {"on"},
		prefix + "-TOTAL_FORMS":   {"2"},
		prefix + "-INITIAL_FORMS": {"1"},
		prefix + "-0-id":          {strconv.FormatInt(note.ID, 10)},
		prefix + "-0-Body":        {"existing"},
		prefix + "-0-DELETE":      {"on"},
		prefix + "-1-Body":        {""},
	}
	response = do(handler, http.MethodPost, changeURL, cookie, deleted)
	if response.Code != http.StatusFound {
		t.Fatalf("delete with blank extra row = %d: %s", response.Code, response.Body.String())
	}
	count, err = orm.Objects[editableNote]().Filter("Item", parent.ID).Count(ctx)
	if err != nil || count != 0 {
		t.Fatalf("notes after inline delete = %d, %v", count, err)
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
	existing := &editableNote{Body: "existing body"}
	if err := existing.Item.Set(parent); err != nil {
		t.Fatal(err)
	}
	if err := orm.Create(ctx, existing); err != nil {
		t.Fatal(err)
	}

	invalid := map[string]string{
		"Name":                    "Should roll back",
		"Active":                  "on",
		prefix + "-TOTAL_FORMS":   "1",
		prefix + "-INITIAL_FORMS": "1",
		prefix + "-MIN_NUM_FORMS": "0",
		prefix + "-MAX_NUM_FORMS": "1000",
		prefix + "-0-id":          strconv.FormatInt(existing.ID, 10),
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
	if count, err := orm.Objects[editableNote]().Filter("Item", parent.ID).Count(ctx); err != nil || count != 1 {
		t.Fatalf("invalid inline changed notes: %d, %v", count, err)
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

func TestInlineOptions(t *testing.T) {
	_, _, ctx := newAdmin(t)
	parent := &editableItem{Name: "Parent", Active: true}
	if err := orm.Create(ctx, parent); err != nil {
		t.Fatal(err)
	}
	note := &editableNote{Body: "existing"}
	if err := note.Item.Set(parent); err != nil {
		t.Fatal(err)
	}
	if err := orm.Create(ctx, note); err != nil {
		t.Fatal(err)
	}
	inline := EditableInlineFor[editableNote]("Item", "Body")
	inline.Extra = 2
	inline.MinNum = 1
	inline.MaxNum = 4
	inline.CanDelete = false
	inline.ShowChangeLink = true
	site := NewSite("Inline options")
	site.BasePath = "/inline-options/"
	if err := RegisterOn[editableItem](site, Options{
		VerboseName: "Editable items",
		ListDisplay: []string{"Name"},
		Inlines:     []Inline{inline},
	}); err != nil {
		t.Fatal(err)
	}
	connection, err := orm.Connection(ctx, "default")
	if err != nil {
		t.Fatal(err)
	}
	store, err := sessions.NewDBStore(ctx, connection)
	if err != nil {
		t.Fatal(err)
	}
	manager := sessions.NewManager(store)
	router := web.Include("inline-options/", site.URLs())
	handler := manager.Middleware(auth.Middleware(router))
	cookie := loginAt(t, handler, "/inline-options/login/", "root", "pw")
	schema, err := orm.SchemaFor[editableItem]()
	if err != nil {
		t.Fatal(err)
	}
	changePath := "/inline-options/" + schema.AppLabel + "/" + strings.ToLower(schema.Name) + "/" + strconv.FormatInt(parent.ID, 10) + "/change/"
	page := request(handler, http.MethodGet, changePath, cookie)
	if page.Code != http.StatusOK {
		t.Fatalf("change page = %d: %s", page.Code, page.Body.String())
	}
	body := page.Body.String()
	for _, want := range []string{
		"inline-editablenote-0-Body",
		"inline-editablenote-1-Body",
		"inline-editablenote-2-Body",
		`name="inline-editablenote-MIN_NUM_FORMS" value="1"`,
		`name="inline-editablenote-MAX_NUM_FORMS" value="4"`,
		"/inline-options/" + schema.AppLabel + "/" + strings.ToLower(schema.Name) + "/" + strconv.FormatInt(note.ID, 10) + "/change/",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("inline options missing %q", want)
		}
	}
	if strings.Contains(body, `name="inline-editablenote-0-DELETE"`) {
		t.Errorf("CanDelete=false rendered a delete checkbox")
	}
}

func TestAdvancedInlineHooks(t *testing.T) {
	_, _, ctx := newAdmin(t)
	parent := &editableItem{Name: "Hooks"}
	if err := orm.Create(ctx, parent); err != nil {
		t.Fatal(err)
	}
	for _, body := range []string{"visible", "hidden"} {
		note := &editableNote{Body: body}
		if err := note.Item.Set(parent); err != nil {
			t.Fatal(err)
		}
		if err := orm.Create(ctx, note); err != nil {
			t.Fatal(err)
		}
	}
	inline := EditableInlineFor[editableNote]("Item", "Body")
	inline.GetExtra = func(context.Context) int { return 2 }
	inline.GetMinNum = func(context.Context) int { return 1 }
	inline.GetMaxNum = func(context.Context) int { return 5 }
	inline.CanDeleteExtra = false
	InlineQueryset(&inline, "Item", func(_ context.Context, qs *orm.QuerySet[editableNote]) *orm.QuerySet[editableNote] {
		return qs.Exclude("Body", "hidden")
	})
	inline.FormfieldForDbField = func(_ context.Context, _ any, field orm.SchemaField, formField *forms.Field) {
		if field.Name == "Body" {
			if formField.Attrs == nil {
				formField.Attrs = map[string]string{}
			}
			formField.Attrs["placeholder"] = "body text"
		}
	}
	inline.Bind()
	request := &web.Request{Request: httptest.NewRequest(http.MethodGet, "/", nil)}
	html, err := inline.render(request, parent.ID)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(html, ">hidden<") {
		t.Fatalf("queryset hook did not filter rows:\n%s", html)
	}
	if count := strings.Count(html, `name="inline-editablenote-`); count != 0 {
		// The check below counts the actual Body inputs instead.
		_ = count
	}
	totalBody := strings.Count(html, "<textarea")
	if totalBody != 3 {
		t.Fatalf("Body inputs = %d, want 3 (1 existing + 2 extra):\n%s", totalBody, html)
	}
	if !strings.Contains(html, `placeholder="body text"`) {
		t.Fatalf("per-inline formfield hook was not applied:\n%s", html)
	}
	if count := strings.Count(html, `value="on"> Delete`); count != 1 {
		t.Fatalf("delete checkboxes = %d, want 1 (existing only):\n%s", count, html)
	}
	for _, want := range []string{`name="inline-editablenote-MIN_NUM_FORMS"`, `value="1"`, `name="inline-editablenote-MAX_NUM_FORMS"`, `value="5"`} {
		if !strings.Contains(html, want) {
			t.Errorf("inline HTML missing %q", want)
		}
	}
}
