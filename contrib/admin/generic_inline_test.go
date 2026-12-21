package admin

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3/contrib/auth"
	"github.com/rroblf01/foundry/v3/contrib/contenttypes"
	"github.com/rroblf01/foundry/v3/db/sqlite"
	"github.com/rroblf01/foundry/v3/orm"
	"github.com/rroblf01/foundry/v3/sessions"
	"github.com/rroblf01/foundry/v3/web"
)

type genericInlineParent struct {
	orm.Model
	Name string `foundry:"CharField,max_length=80"`
}

func (genericInlineParent) Meta() orm.Meta { return orm.Meta{TableName: "generic_inline_parents"} }

type genericInlineNote struct {
	orm.Model
	contenttypes.GenericForeignKey
	Body string `foundry:"CharField,max_length=120"`
}

func (genericInlineNote) Meta() orm.Meta { return orm.Meta{TableName: "generic_inline_notes"} }

func TestGenericInlineEditableRoundTrip(t *testing.T) {
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "generic-inline.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	restore := orm.SetDatabase(connection)
	defer restore()
	ctx := context.Background()
	for _, statement := range []string{
		`CREATE TABLE generic_inline_parents (id INTEGER PRIMARY KEY, name TEXT NOT NULL)`,
		`CREATE TABLE generic_inline_notes (id INTEGER PRIMARY KEY, content_type_id INTEGER NOT NULL, object_id INTEGER NOT NULL, body TEXT NOT NULL)`,
	} {
		if _, err := connection.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	if err := orm.TryRegister[genericInlineParent](); err != nil {
		t.Fatal(err)
	}
	if err := orm.TryRegister[genericInlineNote](); err != nil {
		t.Fatal(err)
	}
	if err := auth.Install(ctx, connection); err != nil {
		t.Fatal(err)
	}
	if err := Install(ctx, connection); err != nil {
		t.Fatal(err)
	}
	if _, err := auth.CreateSuperuser(ctx, "root", "root@example.com", "pw"); err != nil {
		t.Fatal(err)
	}
	site := NewSite("Generic inline")
	site.BasePath = "/gi/"
	if err := RegisterOn[genericInlineParent](site, Options{
		VerboseName: "Parents",
		ListDisplay: []string{"Name"},
		Inlines: []Inline{
			GenericTabularInlineFor[genericInlineNote]("ContentType", "ObjectID", "Body"),
		},
	}); err != nil {
		t.Fatal(err)
	}
	store, err := sessions.NewDBStore(ctx, connection)
	if err != nil {
		t.Fatal(err)
	}
	manager := sessions.NewManager(store)
	router := web.Include("gi/", site.URLs())
	handler := manager.Middleware(auth.Middleware(router))
	cookie := loginAt(t, handler, "/gi/login/", "root", "pw")
	schema, _ := orm.SchemaFor[genericInlineParent]()
	addPath := "/gi/" + schema.AppLabel + "/" + strings.ToLower(schema.Name) + "/add/"
	prefix := "inline-genericinlinenote"
	form := url.Values{
		"Name":                    {"Parent one"},
		prefix + "-TOTAL_FORMS":   {"2"},
		prefix + "-INITIAL_FORMS": {"0"},
		prefix + "-0-id":          {""},
		prefix + "-0-Body":        {"First generic note"},
		prefix + "-1-id":          {""},
		prefix + "-1-Body":        {""},
	}
	request := httptest.NewRequest(http.MethodPost, addPath, strings.NewReader(form.Encode()))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	request.AddCookie(cookie)
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusFound {
		t.Fatalf("generic inline add status = %d body=%s", recorder.Code, recorder.Body.String())
	}
	parent, err := orm.Objects[genericInlineParent]().Get(ctx, "Name", "Parent one")
	if err != nil {
		t.Fatal(err)
	}
	notes, err := orm.Objects[genericInlineNote]().Filter("ObjectID", parent.ID).All(ctx)
	if err != nil || len(notes) != 1 || notes[0].Body != "First generic note" {
		t.Fatalf("generic notes = %+v, %v", notes, err)
	}
	ct, err := contenttypes.Get(ctx, schema.AppLabel, strings.ToLower(schema.Name))
	if err != nil {
		t.Fatal(err)
	}
	if notes[0].ContentType.ID != ct.ID {
		t.Fatalf("note content type = %d, want %d", notes[0].ContentType.ID, ct.ID)
	}
	changePath := "/gi/" + schema.AppLabel + "/" + strings.ToLower(schema.Name) + "/" + strconv.FormatInt(parent.ID, 10) + "/change/"
	request = httptest.NewRequest(http.MethodGet, changePath, nil)
	request.AddCookie(cookie)
	recorder = httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK || !strings.Contains(recorder.Body.String(), "First generic note") {
		t.Fatalf("generic inline change page = %d", recorder.Code)
	}
	// Deleting via the inline delete checkbox removes the note.
	form = url.Values{
		"Name":                    {"Parent one"},
		prefix + "-TOTAL_FORMS":   {"1"},
		prefix + "-INITIAL_FORMS": {"1"},
		prefix + "-0-id":          {strconv.FormatInt(notes[0].ID, 10)},
		prefix + "-0-Body":        {"First generic note"},
		prefix + "-0-DELETE":      {"on"},
	}
	request = httptest.NewRequest(http.MethodPost, changePath, strings.NewReader(form.Encode()))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	request.AddCookie(cookie)
	recorder = httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusFound {
		t.Fatalf("generic inline delete status = %d body=%s", recorder.Code, recorder.Body.String())
	}
	count, err := orm.Objects[genericInlineNote]().Filter("ObjectID", parent.ID).Count(ctx)
	if err != nil || count != 0 {
		t.Fatalf("generic notes after delete = %d, %v", count, err)
	}
}
