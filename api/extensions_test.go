package api

import (
	"bytes"
	"context"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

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

type apiTag struct {
	orm.Model
	Name string `foundry:"CharField,max_length=60"`
}

func (apiTag) Meta() orm.Meta { return orm.Meta{TableName: "api_tags"} }

type apiArticle struct {
	orm.Model
	Title string          `foundry:"CharField,max_length=120"`
	Tags  orm.M2M[apiTag] `foundry:"ManyToMany"`
}

func (apiArticle) Meta() orm.Meta { return orm.Meta{TableName: "api_articles"} }

func init() {
	_ = orm.TryRegister[apiTag]()
	_ = orm.TryRegister[apiArticle]()
}

func TestSerializerNestedWritesAndRollback(t *testing.T) {
	connection := apiDB(t)
	ctx := context.Background()
	serializer, err := NewSerializer[apiPost]()
	if err != nil {
		t.Fatal(err)
	}
	if err := serializer.AllowNested("author", NestedWrite{Create: true, Update: true, Fields: []string{"name"}}); err != nil {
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

func TestSerializerManyToManyAndNestedTags(t *testing.T) {
	connection := apiDB(t)
	ctx := context.Background()
	for _, statement := range []string{
		`CREATE TABLE api_tags (id INTEGER PRIMARY KEY, name TEXT NOT NULL)`,
		`CREATE TABLE api_articles (id INTEGER PRIMARY KEY, title TEXT NOT NULL)`,
		`CREATE TABLE api_articles_tags (api_article_id INTEGER NOT NULL, api_tag_id INTEGER NOT NULL)`,
	} {
		if _, err := connection.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	serializer, err := NewSerializer[apiArticle]()
	if err != nil {
		t.Fatal(err)
	}
	hasTags := false
	for _, field := range serializer.Fields() {
		if field.Name == "tags" && field.Type == "ManyToMany" && !field.ReadOnly {
			hasTags = true
		}
	}
	if !hasTags {
		t.Fatalf("fields = %+v", serializer.Fields())
	}
	if err := serializer.AllowNested("tags", NestedWrite{Create: true, Update: true, Fields: []string{"name"}}); err != nil {
		t.Fatal(err)
	}
	article, err := serializer.Save(ctx, map[string]any{
		"title": "Nested tags",
		"tags":  []any{map[string]any{"name": "go"}, map[string]any{"name": "web"}},
	}, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	encoded := serializer.SerializeWithContext(ctx, article)
	tags, ok := encoded["tags"].([]any)
	if !ok || len(tags) != 2 {
		t.Fatalf("serialized tags = %#v", encoded["tags"])
	}
	tagRecords, err := orm.Objects[apiTag]().OrderBy("ID").All(ctx)
	if err != nil || len(tagRecords) != 2 {
		t.Fatalf("tags = %+v, %v", tagRecords, err)
	}
	updated, err := serializer.Save(ctx, map[string]any{
		"tags": []any{map[string]any{"id": tagRecords[0].ID, "name": "golang"}, map[string]any{"name": "new"}},
	}, article, true)
	if err != nil {
		t.Fatal(err)
	}
	encoded = serializer.SerializeWithContext(ctx, updated)
	if got := encoded["tags"].([]any); len(got) != 2 {
		t.Fatalf("updated tags = %#v", got)
	}
	renamed, err := orm.Objects[apiTag]().Get(ctx, "ID", tagRecords[0].ID)
	if err != nil || renamed.Name != "golang" {
		t.Fatalf("renamed tag = %+v, %v", renamed, err)
	}
}

func TestViewSetCursorPagination(t *testing.T) {
	_ = apiDB(t)
	seedPosts(t, 5)
	viewset := testViewSet(t)
	viewset.Pagination = "cursor"
	viewset.PerPage = 2
	router := NewRouter("api")
	if err := router.Register("posts", viewset); err != nil {
		t.Fatal(err)
	}
	handler := router.URLs()
	target := "/api/posts/"
	seen := []int{}
	for page := 0; page < 5; page++ {
		recorder := apiRequest(t, handler, http.MethodGet, target, "")
		if recorder.Code != http.StatusOK {
			t.Fatalf("page %d = %d %s", page, recorder.Code, recorder.Body.String())
		}
		var response struct {
			Next    *string          `json:"next"`
			Results []map[string]any `json:"results"`
		}
		decodeBody(t, recorder, &response)
		for _, item := range response.Results {
			seen = append(seen, int(item["id"].(float64)))
		}
		if response.Next == nil {
			break
		}
		target = *response.Next
	}
	if len(seen) != 5 || seen[0] != 1 || seen[4] != 5 {
		t.Fatalf("cursor pages = %v", seen)
	}
	bad := apiRequest(t, handler, http.MethodGet, "/api/posts/?cursor=not-base64!", "")
	if bad.Code != http.StatusBadRequest {
		t.Fatalf("bad cursor = %d", bad.Code)
	}
}

func TestViewSetThrottleAndVersioning(t *testing.T) {
	_ = apiDB(t)
	seedPosts(t, 2)
	viewset := testViewSet(t)
	viewset.Throttle = &Throttle{Limit: 2, Window: time.Hour, Scope: "test"}
	router := NewRouter("api")
	router.Version = "v1"
	if err := router.Register("posts", viewset); err != nil {
		t.Fatal(err)
	}
	if err := router.RegisterVersion("v2", "posts", viewset); err != nil {
		t.Fatal(err)
	}
	handler := router.URLs()
	request := func(target string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, target, nil)
		req.RemoteAddr = "192.0.2.50:4444"
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, req)
		return recorder
	}
	first := request("/api/v1/posts/")
	if first.Code != http.StatusOK || first.Header().Get("X-API-Version") != "v1" {
		t.Fatalf("v1 response = %d header=%q", first.Code, first.Header().Get("X-API-Version"))
	}
	second := request("/api/v2/posts/")
	if second.Code != http.StatusOK || second.Header().Get("X-API-Version") != "v2" {
		t.Fatalf("v2 response = %d header=%q", second.Code, second.Header().Get("X-API-Version"))
	}
	third := request("/api/v1/posts/")
	if third.Code != http.StatusTooManyRequests || third.Header().Get("Retry-After") == "" {
		t.Fatalf("throttled response = %d retry=%q", third.Code, third.Header().Get("Retry-After"))
	}
	document := router.OpenAPI(OpenAPIOptions{})
	paths := document["paths"].(map[string]any)
	if paths["/api/v1/posts/"] == nil || paths["/api/v2/posts/"] == nil {
		t.Fatalf("versioned OpenAPI paths = %v", paths)
	}
	viewset.Throttle.Reset()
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

func TestViewSetOversizedMultipartReturns413(t *testing.T) {
	connection := apiDB(t)
	ctx := context.Background()
	if _, err := connection.Exec(ctx, `CREATE TABLE api_notes (id INTEGER PRIMARY KEY, title TEXT NOT NULL, attachment TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	serializer, err := NewSerializer[apiNote]()
	if err != nil {
		t.Fatal(err)
	}
	viewset := &ViewSet[apiNote]{
		Serializer:   serializer,
		Queryset:     func(*web.Request) *orm.QuerySet[apiNote] { return orm.Objects[apiNote]() },
		MaxBodyBytes: 128,
	}
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	if err := writer.WriteField("title", "too big"); err != nil {
		t.Fatal(err)
	}
	part, err := writer.CreateFormFile("attachment", "large.txt")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(bytes.Repeat([]byte("x"), 512)); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	router := NewRouter("api")
	if err := router.Register("notes", viewset); err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "/api/notes/", &body)
	request.Header.Set("Content-Type", writer.FormDataContentType())
	recorder := httptest.NewRecorder()
	router.URLs().ServeHTTP(recorder, request)
	if recorder.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d, want 413; body=%q", recorder.Code, recorder.Body.String())
	}
}

func TestThrottleMemoryWindowIsBounded(t *testing.T) {
	throttle := &Throttle{Limit: 10, Window: time.Hour, MaxEntries: 3}
	for i := 0; i < 10; i++ {
		req := &web.Request{Request: httptest.NewRequest(http.MethodGet, "/", nil)}
		req.RemoteAddr = fmt.Sprintf("192.0.2.%d:1234", i)
		throttle.Allow(req, nil)
	}
	throttle.mu.Lock()
	entries := len(throttle.windows)
	throttle.mu.Unlock()
	if entries > 3 {
		t.Fatalf("in-memory throttle windows = %d, want <= 3", entries)
	}
	// Expired windows are cleaned once their fixed window passes.
	now := time.Now()
	throttle.Reset()
	throttle.Now = func() time.Time { return now }
	for i := 0; i < 2; i++ {
		req := &web.Request{Request: httptest.NewRequest(http.MethodGet, "/", nil)}
		req.RemoteAddr = fmt.Sprintf("192.0.2.%d:1234", i)
		throttle.Allow(req, nil)
	}
	throttle.MaxEntries = 2
	throttle.Now = func() time.Time { return now.Add(2 * time.Hour) }
	req := &web.Request{Request: httptest.NewRequest(http.MethodGet, "/", nil)}
	req.RemoteAddr = "192.0.2.10:1234"
	throttle.Allow(req, nil)
	throttle.mu.Lock()
	entries = len(throttle.windows)
	throttle.mu.Unlock()
	if entries != 1 {
		t.Fatalf("expired throttle windows were not cleaned: %d", entries)
	}
}
