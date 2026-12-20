package api

import (
	"bytes"
	"context"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3/files"
	"github.com/rroblf01/foundry/v3/orm"
	"github.com/rroblf01/foundry/v3/web"
)

type apiNote struct {
	orm.Model
	Title      string `foundry:"CharField,max_length=100"`
	Attachment string `foundry:"FileField,max_length=200"`
}

func (apiNote) Meta() orm.Meta { return orm.Meta{TableName: "api_notes"} }

func init() { _ = orm.TryRegister[apiNote]() }

func TestSerializerNestedWritesAndRollback(t *testing.T) {
	connection := apiDB(t)
	ctx := context.Background()
	serializer, err := NewSerializer[apiPost]()
	if err != nil {
		t.Fatal(err)
	}
	post, err := serializer.Save(ctx, map[string]any{
		"title":  "Nested",
		"author": map[string]any{"name": "Grace"},
	}, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if post.Author.ID == 0 || post.Title != "Nested" {
		t.Fatalf("post = %+v", post)
	}
	author, err := orm.Objects[apiAuthor]().Get(ctx, "ID", post.Author.ID)
	if err != nil || author.Name != "Grace" {
		t.Fatalf("nested author = %+v, %v", author, err)
	}
	updated, err := serializer.Save(ctx, map[string]any{
		"author": map[string]any{"id": author.ID, "name": "Grace Hopper"},
	}, post, true)
	if err != nil {
		t.Fatal(err)
	}
	if updated.Author.ID != author.ID {
		t.Fatalf("updated author id = %d", updated.Author.ID)
	}
	reloaded, err := orm.Objects[apiAuthor]().Get(ctx, "ID", author.ID)
	if err != nil || reloaded.Name != "Grace Hopper" {
		t.Fatalf("updated nested author = %+v, %v", reloaded, err)
	}
	countBefore, err := orm.Objects[apiAuthor]().Count(ctx)
	if err != nil {
		t.Fatal(err)
	}
	_, err = serializer.Save(ctx, map[string]any{
		"author": map[string]any{"name": "Should Roll Back"},
	}, nil, false)
	var validation *ValidationError
	if err == nil || !asValidation(err, &validation) {
		t.Fatalf("invalid nested create error = %v", err)
	}
	countAfter, err := orm.Objects[apiAuthor]().Count(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if countAfter != countBefore {
		t.Fatalf("failed create left %d extra authors", countAfter-countBefore)
	}
	// Nested writes with an explicit id only reuse the existing row.
	existing, err := serializer.Save(ctx, map[string]any{
		"title":  "Reuse",
		"author": map[string]any{"id": author.ID},
	}, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if existing.Author.ID != author.ID {
		t.Fatalf("explicit nested id = %d, want %d", existing.Author.ID, author.ID)
	}
	_ = connection
}

func asValidation(err error, target **ValidationError) bool {
	validation, ok := err.(*ValidationError)
	if ok {
		*target = validation
	}
	return ok
}

func TestViewSetMultipartUpload(t *testing.T) {
	connection := apiDB(t)
	ctx := context.Background()
	if _, err := connection.Exec(ctx, `CREATE TABLE api_notes (id INTEGER PRIMARY KEY, title TEXT NOT NULL, attachment TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	previousStorage := files.DefaultStorage
	files.DefaultStorage = files.NewInMemoryStorage()
	t.Cleanup(func() { files.DefaultStorage = previousStorage })

	serializer, err := NewSerializer[apiNote]()
	if err != nil {
		t.Fatal(err)
	}
	viewset := &ViewSet[apiNote]{
		Serializer: serializer,
		Queryset:   func(*web.Request) *orm.QuerySet[apiNote] { return orm.Objects[apiNote]() },
	}
	router := NewRouter("api")
	if err := router.Register("notes", viewset); err != nil {
		t.Fatal(err)
	}
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	if err := writer.WriteField("title", "Uploaded"); err != nil {
		t.Fatal(err)
	}
	part, err := writer.CreateFormFile("attachment", "note.txt")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write([]byte("multipart content")); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "/api/notes/", &body)
	request.Header.Set("Content-Type", writer.FormDataContentType())
	recorder := httptest.NewRecorder()
	router.URLs().ServeHTTP(recorder, request)
	if recorder.Code != http.StatusCreated {
		t.Fatalf("multipart create = %d %s", recorder.Code, recorder.Body.String())
	}
	var created map[string]any
	decodeBody(t, recorder, &created)
	if created["title"] != "Uploaded" || !strings.HasPrefix(created["attachment"].(string), "note") {
		t.Fatalf("created = %+v", created)
	}
	id := int64(created["id"].(float64))
	// Editing text fields without re-uploading keeps the stored file.
	patchRequest := httptest.NewRequest(http.MethodPatch, "/api/notes/"+strconv.FormatInt(id, 10)+"/",
		strings.NewReader(`{"title":"Renamed"}`))
	patchRequest.Header.Set("Content-Type", "application/json")
	patchRecorder := httptest.NewRecorder()
	router.URLs().ServeHTTP(patchRecorder, patchRequest)
	if patchRecorder.Code != http.StatusOK {
		t.Fatalf("patch = %d %s", patchRecorder.Code, patchRecorder.Body.String())
	}
	var patched map[string]any
	decodeBody(t, patchRecorder, &patched)
	if patched["title"] != "Renamed" || patched["attachment"] != created["attachment"] {
		t.Fatalf("patched = %+v", patched)
	}
	// A multipart update replaces the file.
	var editBody bytes.Buffer
	editWriter := multipart.NewWriter(&editBody)
	if err := editWriter.WriteField("title", "Replaced"); err != nil {
		t.Fatal(err)
	}
	editPart, err := editWriter.CreateFormFile("attachment", "replacement.txt")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := editPart.Write([]byte("replacement")); err != nil {
		t.Fatal(err)
	}
	if err := editWriter.Close(); err != nil {
		t.Fatal(err)
	}
	editRequest := httptest.NewRequest(http.MethodPatch, "/api/notes/"+strconv.FormatInt(id, 10)+"/", &editBody)
	editRequest.Header.Set("Content-Type", editWriter.FormDataContentType())
	editRecorder := httptest.NewRecorder()
	router.URLs().ServeHTTP(editRecorder, editRequest)
	if editRecorder.Code != http.StatusOK {
		t.Fatalf("multipart patch = %d %s", editRecorder.Code, editRecorder.Body.String())
	}
	var replaced map[string]any
	decodeBody(t, editRecorder, &replaced)
	if replaced["attachment"] == created["attachment"] || !strings.HasPrefix(replaced["attachment"].(string), "replacement") {
		t.Fatalf("replaced = %+v", replaced)
	}
}
