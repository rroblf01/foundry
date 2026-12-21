package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v3/db/sqlite"
	"github.com/rroblf01/foundry/v3/orm"
	"github.com/rroblf01/foundry/v3/web"
)

type apiAuthor struct {
	orm.Model
	Name string `foundry:"CharField,max_length=100"`
}

func (apiAuthor) Meta() orm.Meta { return orm.Meta{TableName: "api_authors"} }

type apiPost struct {
	orm.Model
	Author    orm.FK[apiAuthor] `foundry:"ForeignKey,on_delete=CASCADE"`
	Title     string            `foundry:"CharField,max_length=120"`
	Body      string            `foundry:"TextField,blank"`
	Published bool              `foundry:"BooleanField,default=false"`
	Views     int               `foundry:"IntegerField,default=0"`
}

func (apiPost) Meta() orm.Meta { return orm.Meta{TableName: "api_posts", Ordering: []string{"ID"}} }

func init() {
	_ = orm.TryRegister[apiAuthor]()
	_ = orm.TryRegister[apiPost]()
}

func apiDB(t *testing.T) *sqlite.DB {
	t.Helper()
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "api.db"))
	if err != nil {
		t.Fatal(err)
	}
	restore := orm.SetDatabase(connection)
	t.Cleanup(func() {
		_ = connection.Close()
		restore()
	})
	ctx := context.Background()
	for _, statement := range []string{
		`CREATE TABLE api_authors (id INTEGER PRIMARY KEY, name TEXT NOT NULL)`,
		`CREATE TABLE api_posts (id INTEGER PRIMARY KEY, author_id INTEGER NOT NULL, title TEXT NOT NULL, body TEXT NOT NULL DEFAULT '', published INTEGER NOT NULL DEFAULT 0, views INTEGER NOT NULL DEFAULT 0)`,
	} {
		if _, err := connection.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	return connection
}

func seedAuthor(t *testing.T) *apiAuthor {
	t.Helper()
	author := &apiAuthor{Name: "Ada"}
	if err := orm.Create(context.Background(), author); err != nil {
		t.Fatal(err)
	}
	return author
}

func TestSerializerCreateUpdateAndSerialize(t *testing.T) {
	_ = apiDB(t)
	author := seedAuthor(t)
	serializer, err := NewSerializer[apiPost]()
	if err != nil {
		t.Fatal(err)
	}
	fields := serializer.Fields()
	if len(fields) != 6 {
		t.Fatalf("fields = %+v", fields)
	}
	if fields[0].Name != "id" || !fields[0].ReadOnly {
		t.Fatalf("id field = %+v", fields[0])
	}

	model, err := serializer.Save(context.Background(), map[string]any{
		"author":    author.ID,
		"title":     "Hello",
		"body":      "World",
		"published": true,
		"views":     7,
	}, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if model.Title != "Hello" || model.Body != "World" || !model.Published || model.Views != 7 || model.Author.ID != author.ID {
		t.Fatalf("model = %+v", model)
	}
	encoded := serializer.Serialize(model)
	if encoded["title"] != "Hello" || encoded["published"] != true || encoded["views"] != int64(7) || encoded["author"] != author.ID {
		t.Fatalf("serialized = %+v", encoded)
	}

	_, err = serializer.Save(context.Background(), map[string]any{"body": "missing title"}, nil, false)
	var validation *ValidationError
	if !errors.As(err, &validation) || len(validation.Errors["Title"]) == 0 {
		t.Fatalf("validation = %v", err)
	}

	updated, err := serializer.Save(context.Background(), map[string]any{"title": "Changed"}, model, true)
	if err != nil {
		t.Fatal(err)
	}
	if updated.Title != "Changed" || updated.Body != "World" || updated.Views != 7 {
		t.Fatalf("partial update = %+v", updated)
	}
}

type apiUniqueItem struct {
	orm.Model
	Code string `foundry:"CharField,max_length=40,unique"`
}

func (apiUniqueItem) Meta() orm.Meta { return orm.Meta{TableName: "api_unique_items"} }

func TestSerializerUniqueIntegrityIsValidationError(t *testing.T) {
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "api-unique.db"))
	if err != nil {
		t.Fatal(err)
	}
	restore := orm.SetDatabase(connection)
	t.Cleanup(func() { _ = connection.Close(); restore() })
	ctx := context.Background()
	if _, err := connection.Exec(ctx, `CREATE TABLE api_unique_items (id INTEGER PRIMARY KEY, code TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	if err := orm.TryRegister[apiUniqueItem](); err != nil {
		t.Fatal(err)
	}
	serializer, err := NewSerializer[apiUniqueItem]()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := serializer.Save(ctx, map[string]any{"code": "same"}, nil, false); err != nil {
		t.Fatalf("first save: %v", err)
	}
	_, err = serializer.Save(ctx, map[string]any{"code": "same"}, nil, false)
	var validation *ValidationError
	if !errors.As(err, &validation) {
		t.Fatalf("duplicate save error = %v, want ValidationError", err)
	}
	if validation.Errors[""] == nil {
		t.Fatalf("validation errors = %v", validation.Errors)
	}
}

func TestSerializerMany(t *testing.T) {
	_ = apiDB(t)
	author := seedAuthor(t)
	serializer, _ := NewSerializer[apiPost]()
	for i := 1; i <= 3; i++ {
		if _, err := serializer.Save(context.Background(), map[string]any{
			"author": author.ID, "title": "Post " + strconv.Itoa(i),
		}, nil, false); err != nil {
			t.Fatal(err)
		}
	}
	items, err := orm.Objects[apiPost]().OrderBy("ID").All(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	encoded := serializer.SerializeMany(items)
	if len(encoded) != 3 || encoded[2]["title"] != "Post 3" {
		t.Fatalf("many = %+v", encoded)
	}
}

func testViewSet(t *testing.T) *ViewSet[apiPost] {
	t.Helper()
	serializer, err := NewSerializer[apiPost]()
	if err != nil {
		t.Fatal(err)
	}
	return &ViewSet[apiPost]{
		Serializer:     serializer,
		Queryset:       func(*web.Request) *orm.QuerySet[apiPost] { return orm.Objects[apiPost]() },
		PerPage:        2,
		FilterFields:   []string{"Published"},
		SearchFields:   []string{"Title"},
		OrderingFields: []string{"Title", "ID"},
	}
}

func apiRequest(t *testing.T, handler http.Handler, method, target string, body string) *httptest.ResponseRecorder {
	t.Helper()
	var reader *strings.Reader
	if body == "" {
		reader = strings.NewReader("")
	} else {
		reader = strings.NewReader(body)
	}
	request := httptest.NewRequest(method, target, reader)
	if body != "" {
		request.Header.Set("Content-Type", "application/json")
	}
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	return recorder
}

func decodeBody(t *testing.T, recorder *httptest.ResponseRecorder, target any) {
	t.Helper()
	if err := json.Unmarshal(recorder.Body.Bytes(), target); err != nil {
		t.Fatalf("decode %q: %v", recorder.Body.String(), err)
	}
}

func seedPosts(t *testing.T, count int) {
	t.Helper()
	author := seedAuthor(t)
	for i := 1; i <= count; i++ {
		post := &apiPost{Author: orm.FK[apiAuthor]{ID: author.ID}, Title: "Post " + strconv.Itoa(i), Views: i}
		post.Published = i%2 == 0
		if err := orm.Create(context.Background(), post); err != nil {
			t.Fatal(err)
		}
	}
}

func TestViewSetCRUD(t *testing.T) {
	_ = apiDB(t)
	seedPosts(t, 5)
	router := NewRouter("api")
	if err := router.Register("posts", testViewSet(t)); err != nil {
		t.Fatal(err)
	}
	handler := router.URLs()

	recorder := apiRequest(t, handler, http.MethodGet, "/api/posts/?page=2", "")
	if recorder.Code != http.StatusOK {
		t.Fatalf("list status = %d body=%s", recorder.Code, recorder.Body.String())
	}
	var list struct {
		Count   int              `json:"count"`
		Next    *string          `json:"next"`
		Results []map[string]any `json:"results"`
	}
	decodeBody(t, recorder, &list)
	if list.Count != 5 || len(list.Results) != 2 || list.Results[0]["title"] != "Post 3" || list.Next == nil {
		t.Fatalf("list = %+v", list)
	}

	recorder = apiRequest(t, handler, http.MethodGet, "/api/posts/?published=true&search=post&ordering=-title", "")
	decodeBody(t, recorder, &list)
	if len(list.Results) != 2 || list.Results[0]["title"] != "Post 4" {
		t.Fatalf("filtered = %+v", list)
	}

	recorder = apiRequest(t, handler, http.MethodGet, "/api/posts/?published=notabool", "")
	if recorder.Code != http.StatusOK {
		t.Fatalf("bool filter status = %d", recorder.Code)
	}
	recorder = apiRequest(t, handler, http.MethodGet, "/api/posts/?ordering=Body", "")
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("invalid ordering status = %d", recorder.Code)
	}
	recorder = apiRequest(t, handler, http.MethodGet, "/api/posts/?page=9", "")
	if recorder.Code != http.StatusNotFound {
		t.Fatalf("invalid page status = %d", recorder.Code)
	}

	author := seedAuthor(t)
	recorder = apiRequest(t, handler, http.MethodPost, "/api/posts/",
		`{"author":`+strconv.FormatInt(author.ID, 10)+`,"title":"Created","body":"Body","published":true}`)
	if recorder.Code != http.StatusCreated {
		t.Fatalf("create status = %d body=%s", recorder.Code, recorder.Body.String())
	}
	var created map[string]any
	decodeBody(t, recorder, &created)
	id := int64(created["id"].(float64))

	recorder = apiRequest(t, handler, http.MethodGet, "/api/posts/"+strconv.FormatInt(id, 10)+"/", "")
	if recorder.Code != http.StatusOK {
		t.Fatalf("retrieve status = %d", recorder.Code)
	}
	decodeBody(t, recorder, &created)
	if created["title"] != "Created" || created["published"] != true {
		t.Fatalf("retrieved = %+v", created)
	}

	recorder = apiRequest(t, handler, http.MethodPatch, "/api/posts/"+strconv.FormatInt(id, 10)+"/", `{"title":"Patched"}`)
	if recorder.Code != http.StatusOK {
		t.Fatalf("patch status = %d body=%s", recorder.Code, recorder.Body.String())
	}
	decodeBody(t, recorder, &created)
	if created["title"] != "Patched" || created["body"] != "Body" {
		t.Fatalf("patched = %+v", created)
	}

	recorder = apiRequest(t, handler, http.MethodDelete, "/api/posts/"+strconv.FormatInt(id, 10)+"/", "")
	if recorder.Code != http.StatusNoContent {
		t.Fatalf("delete status = %d", recorder.Code)
	}
	recorder = apiRequest(t, handler, http.MethodGet, "/api/posts/"+strconv.FormatInt(id, 10)+"/", "")
	if recorder.Code != http.StatusNotFound {
		t.Fatalf("deleted retrieve status = %d", recorder.Code)
	}

	recorder = apiRequest(t, handler, http.MethodPost, "/api/posts/", `{"body":"no title"}`)
	if recorder.Code != http.StatusBadRequest || !strings.Contains(recorder.Body.String(), "Title") {
		t.Fatalf("invalid create = %d %s", recorder.Code, recorder.Body.String())
	}
	recorder = apiRequest(t, handler, http.MethodPut, "/api/posts/1/", `{}`)
	if recorder.Code != http.StatusOK && recorder.Code != http.StatusNotFound {
		t.Fatalf("put status = %d", recorder.Code)
	}
	recorder = apiRequest(t, handler, http.MethodPost, "/api/nope/", "")
	if recorder.Code != http.StatusNotFound {
		t.Fatalf("missing route status = %d", recorder.Code)
	}
}

func TestViewSetMethodNotAllowed(t *testing.T) {
	_ = apiDB(t)
	router := NewRouter("api")
	if err := router.Register("posts", testViewSet(t)); err != nil {
		t.Fatal(err)
	}
	recorder := apiRequest(t, router.URLs(), http.MethodPost, "/api/posts/1/", `{}`)
	if recorder.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d", recorder.Code)
	}
	if allow := recorder.Header().Get("Allow"); !strings.Contains(allow, "PATCH") {
		t.Fatalf("allow = %q", allow)
	}
}

func TestJWTAuth(t *testing.T) {
	auth := &JWTAuth{Secret: []byte("secret"), Issuer: "foundry", TTL: time.Minute}
	token, err := auth.Issue("user-1", map[string]any{"role": "admin", "sub": "ignored"})
	if err != nil {
		t.Fatal(err)
	}
	principal, err := auth.Verify(token)
	if err != nil {
		t.Fatal(err)
	}
	if principal.Subject != "user-1" || principal.Claims["role"] != "admin" || principal.Claims["sub"] != "user-1" {
		t.Fatalf("principal = %+v", principal)
	}
	if _, err := auth.Verify(token + "x"); err == nil {
		t.Fatal("tampered token accepted")
	}
	if _, err := (&JWTAuth{Secret: []byte("other")}).Verify(token); err == nil {
		t.Fatal("wrong secret accepted")
	}
	expired := &JWTAuth{Secret: []byte("secret"), TTL: -time.Minute}
	expiredToken, err := expired.Issue("user-1", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := expired.Verify(expiredToken); err == nil {
		t.Fatal("expired token accepted")
	}
	if _, err := (&JWTAuth{Secret: []byte("secret"), Issuer: "other"}).Verify(token); err == nil {
		t.Fatal("wrong issuer accepted")
	}

	request := httptest.NewRequest(http.MethodGet, "/", nil)
	request.Header.Set("Authorization", "Bearer "+token)
	if _, err := auth.Authenticate(request); err != nil {
		t.Fatal(err)
	}
	static := StaticTokenAuth{Tokens: map[string]string{"opaque": "user-2"}}
	request.Header.Set("Authorization", "Bearer opaque")
	if principal, err := static.Authenticate(request); err != nil || principal.Subject != "user-2" {
		t.Fatalf("static = %+v, %v", principal, err)
	}
}

func TestViewSetAuthentication(t *testing.T) {
	_ = apiDB(t)
	seedPosts(t, 1)
	auth := &JWTAuth{Secret: []byte("secret"), TTL: time.Minute}
	viewset := testViewSet(t)
	viewset.Authenticator = auth
	viewset.Permission = func(_ *web.Request, principal *Principal) bool {
		return principal != nil && principal.Subject == "allowed"
	}
	router := NewRouter("api")
	if err := router.Register("posts", viewset); err != nil {
		t.Fatal(err)
	}
	handler := router.URLs()
	if recorder := apiRequest(t, handler, http.MethodGet, "/api/posts/", ""); recorder.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous status = %d", recorder.Code)
	}
	denied, _ := auth.Issue("denied", nil)
	request := httptest.NewRequest(http.MethodGet, "/api/posts/", nil)
	request.Header.Set("Authorization", "Bearer "+denied)
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusForbidden {
		t.Fatalf("denied status = %d", recorder.Code)
	}
	allowed, _ := auth.Issue("allowed", nil)
	request = httptest.NewRequest(http.MethodGet, "/api/posts/", nil)
	request.Header.Set("Authorization", "Bearer "+allowed)
	recorder = httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("allowed status = %d", recorder.Code)
	}
}

func TestOpenAPI(t *testing.T) {
	_ = apiDB(t)
	viewset := testViewSet(t)
	viewset.Authenticator = &JWTAuth{Secret: []byte("secret")}
	router := NewRouter("api")
	if err := router.Register("posts", viewset); err != nil {
		t.Fatal(err)
	}
	document := router.OpenAPI(OpenAPIOptions{Title: "Test", Version: "1.0"})
	if document["openapi"] != "3.0.3" {
		t.Fatalf("document = %+v", document)
	}
	paths := document["paths"].(map[string]any)
	if paths["/api/posts/"] == nil || paths["/api/posts/{id}/"] == nil {
		t.Fatalf("paths = %+v", paths)
	}
	components := document["components"].(map[string]any)
	schemas := components["schemas"].(map[string]any)
	schema := schemas["apiPost"].(map[string]any)
	properties := schema["properties"].(map[string]any)
	for _, name := range []string{"id", "author", "title", "body", "published", "views"} {
		if properties[name] == nil {
			t.Errorf("schema missing %s", name)
		}
	}
	if components["securitySchemes"] == nil {
		t.Fatal("security scheme missing")
	}
	handler := router.OpenAPIHandler(OpenAPIOptions{})
	httpHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handler(w, &web.Request{Request: r, Params: map[string]string{}})
	})
	recorder := apiRequest(t, httpHandler, http.MethodGet, "/openapi.json", "")
	if recorder.Code != http.StatusOK || !strings.Contains(recorder.Body.String(), "\"openapi\":\"3.0.3\"") {
		t.Fatalf("handler = %d %s", recorder.Code, recorder.Body.String())
	}
}

func TestRouterErrors(t *testing.T) {
	router := NewRouter("api")
	if err := router.Register("", testViewSet(t)); err == nil {
		t.Fatal("empty path accepted")
	}
	var nilViewSet *ViewSet[apiPost]
	if err := router.Register("posts", nilViewSet); err == nil {
		t.Fatal("nil viewset accepted")
	}
}

func TestViewSetOversizedJSONReturns413(t *testing.T) {
	_ = apiDB(t)
	viewset := testViewSet(t)
	viewset.MaxBodyBytes = 64
	router := NewRouter("api")
	if err := router.Register("posts", viewset); err != nil {
		t.Fatal(err)
	}
	body := `{"title":"` + strings.Repeat("x", 256) + `"}`
	recorder := apiRequest(t, router.URLs(), http.MethodPost, "/api/posts/", body)
	if recorder.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d, want 413; body=%q", recorder.Code, recorder.Body.String())
	}
	if !strings.Contains(recorder.Body.String(), "too large") {
		t.Fatalf("body = %q", recorder.Body.String())
	}
}
