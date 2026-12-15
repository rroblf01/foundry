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
	"github.com/rroblf01/foundry/v3/sessions"
	"github.com/rroblf01/foundry/v3/web"
)

type editableComment struct {
	orm.Model
	Note orm.FK[editableNote] `foundry:"ForeignKey,on_delete=CASCADE"`
	Body string               `foundry:"TextField"`
}

func (editableComment) Meta() orm.Meta {
	return orm.Meta{TableName: "editable_comments"}
}

func init() { _ = orm.TryRegister[editableComment]() }

func nestedInlineHarness(t *testing.T) (http.Handler, *http.Cookie, context.Context, string) {
	t.Helper()
	_, _, ctx := newAdmin(t)
	connection, err := orm.Connection(ctx, "default")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := connection.Exec(ctx, `CREATE TABLE editable_comments (
		id INTEGER PRIMARY KEY,
		note_id INTEGER NOT NULL,
		body TEXT NOT NULL
	)`); err != nil {
		t.Fatal(err)
	}
	comments := EditableInlineFor[editableComment]("Note", "Body")
	notes := EditableInlineFor[editableNote]("Item", "Body")
	notes.Nested = []Inline{comments}
	site := NewSite("Nested inlines")
	site.BasePath = "/nested/"
	if err := RegisterOn[editableItem](site, Options{
		VerboseName: "Nested items",
		ListDisplay: []string{"Name", "Active"},
		Inlines:     []Inline{notes},
	}); err != nil {
		t.Fatal(err)
	}
	store, err := sessions.NewDBStore(ctx, connection)
	if err != nil {
		t.Fatal(err)
	}
	manager := sessions.NewManager(store)
	handler := manager.Middleware(auth.Middleware(web.Include("nested/", site.URLs())))
	cookie := loginAt(t, handler, "/nested/login/", "root", "pw")
	schema, err := orm.SchemaFor[editableItem]()
	if err != nil {
		t.Fatal(err)
	}
	base := "/nested/" + schema.AppLabel + "/" + strings.ToLower(schema.Name) + "/"
	return handler, cookie, ctx, base
}

func TestNestedAdminInlinesRenderAndSave(t *testing.T) {
	handler, cookie, ctx, base := nestedInlineHarness(t)
	parent := &editableItem{Name: "Parent", Active: true}
	if err := orm.Create(ctx, parent); err != nil {
		t.Fatal(err)
	}
	note := &editableNote{Body: "old note"}
	if err := note.Item.Set(parent); err != nil {
		t.Fatal(err)
	}
	if err := orm.Create(ctx, note); err != nil {
		t.Fatal(err)
	}
	comment := &editableComment{Body: "old comment"}
	if err := comment.Note.Set(note); err != nil {
		t.Fatal(err)
	}
	if err := orm.Create(ctx, comment); err != nil {
		t.Fatal(err)
	}

	changeURL := base + strconv.FormatInt(parent.ID, 10) + "/change/"
	change := do(handler, http.MethodGet, changeURL, cookie, nil)
	if change.Code != http.StatusOK {
		t.Fatalf("GET change = %d: %s", change.Code, change.Body.String())
	}
	body := change.Body.String()
	parentPrefix := "inline-editablenote"
	childPrefix := parentPrefix + "-0-inline-editablecomment"
	for _, want := range []string{
		parentPrefix + "-0-Body",
		"old note",
		childPrefix + "-0-Body",
		"old comment",
		`name="` + childPrefix + `-0-id" value="` + strconv.FormatInt(comment.ID, 10) + `"`,
		`class="inline-formset"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("nested change page missing %q", want)
		}
	}

	form := url.Values{
		"Name":                          {"Parent updated"},
		"Active":                        {"on"},
		parentPrefix + "-TOTAL_FORMS":   {"1"},
		parentPrefix + "-INITIAL_FORMS": {"1"},
		parentPrefix + "-MIN_NUM_FORMS": {"0"},
		parentPrefix + "-MAX_NUM_FORMS": {"1000"},
		parentPrefix + "-0-id":          {strconv.FormatInt(note.ID, 10)},
		parentPrefix + "-0-Body":        {"updated note"},
		childPrefix + "-TOTAL_FORMS":    {"1"},
		childPrefix + "-INITIAL_FORMS":  {"1"},
		childPrefix + "-MIN_NUM_FORMS":  {"0"},
		childPrefix + "-MAX_NUM_FORMS":  {"1000"},
		childPrefix + "-0-id":           {strconv.FormatInt(comment.ID, 10)},
		childPrefix + "-0-Body":         {"updated comment"},
	}
	updated := do(handler, http.MethodPost, changeURL, cookie, form)
	if updated.Code != http.StatusFound {
		t.Fatalf("POST nested change = %d: %s", updated.Code, updated.Body.String())
	}
	reloadedNote, err := orm.Objects[editableNote]().Get(ctx, "ID", note.ID)
	if err != nil || reloadedNote.Body != "updated note" {
		t.Fatalf("note = %+v, %v", reloadedNote, err)
	}
	reloadedComment, err := orm.Objects[editableComment]().Get(ctx, "ID", comment.ID)
	if err != nil || reloadedComment.Body != "updated comment" {
		t.Fatalf("comment = %+v, %v", reloadedComment, err)
	}

	// Validation failures in the nested form roll back the whole change.
	invalid := url.Values{
		"Name":                          {"Should rollback"},
		"Active":                        {"on"},
		parentPrefix + "-TOTAL_FORMS":   {"1"},
		parentPrefix + "-INITIAL_FORMS": {"1"},
		parentPrefix + "-0-id":          {strconv.FormatInt(note.ID, 10)},
		parentPrefix + "-0-Body":        {"changed note"},
		childPrefix + "-TOTAL_FORMS":    {"1"},
		childPrefix + "-INITIAL_FORMS":  {"1"},
		childPrefix + "-0-id":           {strconv.FormatInt(comment.ID, 10)},
		childPrefix + "-0-Body":         {""},
	}
	response := do(handler, http.MethodPost, changeURL, cookie, invalid)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "This field is required.") {
		t.Fatalf("invalid nested change = %d: %s", response.Code, response.Body.String())
	}
	unchangedParent, err := orm.Objects[editableItem]().Get(ctx, "ID", parent.ID)
	if err != nil || unchangedParent.Name != "Parent updated" {
		t.Fatalf("parent was not rolled back: %+v, %v", unchangedParent, err)
	}
	unchangedNote, err := orm.Objects[editableNote]().Get(ctx, "ID", note.ID)
	if err != nil || unchangedNote.Body != "updated note" {
		t.Fatalf("note was not rolled back: %+v, %v", unchangedNote, err)
	}

	// Creating a parent, child and grandchild in one request.
	addForm := url.Values{
		"Name":                          {"Nested new"},
		"Active":                        {"on"},
		parentPrefix + "-TOTAL_FORMS":   {"1"},
		parentPrefix + "-INITIAL_FORMS": {"0"},
		parentPrefix + "-MIN_NUM_FORMS": {"0"},
		parentPrefix + "-MAX_NUM_FORMS": {"1000"},
		parentPrefix + "-0-Body":        {"new note"},
		childPrefix + "-TOTAL_FORMS":    {"1"},
		childPrefix + "-INITIAL_FORMS":  {"0"},
		childPrefix + "-MIN_NUM_FORMS":  {"0"},
		childPrefix + "-MAX_NUM_FORMS":  {"1000"},
		childPrefix + "-0-Body":         {"new comment"},
	}
	added := do(handler, http.MethodPost, base+"add/", cookie, addForm)
	if added.Code != http.StatusFound {
		t.Fatalf("POST nested add = %d: %s", added.Code, added.Body.String())
	}
	newParent, err := orm.Objects[editableItem]().Filter("Name", "Nested new").First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	newNote, err := orm.Objects[editableNote]().Filter("Item", newParent.ID).First(ctx)
	if err != nil || newNote.Body != "new note" {
		t.Fatalf("new note = %+v, %v", newNote, err)
	}
	newComment, err := orm.Objects[editableComment]().Filter("Note", newNote.ID).First(ctx)
	if err != nil || newComment.Body != "new comment" {
		t.Fatalf("new comment = %+v, %v", newComment, err)
	}
}

func TestNestedInlineRegistrationValidation(t *testing.T) {
	site := NewSite("Nested validation")
	list := EditableInlineFor[editableNote]("Item", "Body")
	list.Nested = []Inline{InlineFor[editableComment]("Note", "Body")}
	if err := RegisterOn[editableItem](site, Options{
		ListDisplay: []string{"Name"},
		Inlines:     []Inline{list},
	}); err == nil || !strings.Contains(err.Error(), "nested inline") {
		t.Fatalf("non-editable nested inline error = %v", err)
	}

	site = NewSite("Nested mismatch")
	noteInline := EditableInlineFor[editableNote]("Item", "Body")
	noteInline.Nested = []Inline{EditableInlineFor[editableNote]("Item", "Body")}
	if err := RegisterOn[editableItem](site, Options{
		ListDisplay: []string{"Name"},
		Inlines:     []Inline{noteInline},
	}); err == nil || !strings.Contains(err.Error(), "does not point") {
		t.Fatalf("mismatched nested inline error = %v", err)
	}

	site = NewSite("Nested read-only parent")
	readOnlyParent := InlineFor[editableNote]("Item", "Body")
	readOnlyParent.Nested = []Inline{EditableInlineFor[editableComment]("Note", "Body")}
	if err := RegisterOn[editableItem](site, Options{
		ListDisplay: []string{"Name"},
		Inlines:     []Inline{readOnlyParent},
	}); err == nil || !strings.Contains(err.Error(), "not editable") {
		t.Fatalf("read-only nested parent error = %v", err)
	}
}
