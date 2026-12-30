package api

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v3/cache"
	"github.com/rroblf01/foundry/v3/db/sqlite"
	"github.com/rroblf01/foundry/v3/orm"
)

type regUser struct {
	orm.Model
	Name    string `foundry:"CharField,max_length=50"`
	IsAdmin bool   `foundry:"BooleanField,default=false"`
}

func (regUser) Meta() orm.Meta { return orm.Meta{TableName: "reg_users"} }

type regTag struct {
	orm.Model
	Name string `foundry:"CharField,max_length=50"`
}

func (regTag) Meta() orm.Meta { return orm.Meta{TableName: "reg_tags"} }

type regDoc struct {
	orm.Model
	Owner       orm.FK[regUser] `foundry:"ForeignKey,on_delete=CASCADE"`
	Title       string          `foundry:"CharField,max_length=50"`
	Status      string          `foundry:"CharField,max_length=20,blank"`
	PublishedAt string          `foundry:"CharField,max_length=20,blank"`
	Big         int64           `foundry:"BigIntegerField,default=0"`
	Extra       map[string]any  `foundry:"JSONField,blank"`
	Tags        orm.M2M[regTag] `foundry:"ManyToMany"`
}

func (regDoc) Meta() orm.Meta { return orm.Meta{TableName: "reg_docs", Ordering: []string{"ID"}} }

func init() {
	_ = orm.TryRegister[regUser]()
	_ = orm.TryRegister[regTag]()
	_ = orm.TryRegister[regDoc]()
}

// regSetup returns a database holding one user owning one document with one tag.
func regSetup(t *testing.T) (*regUser, *regDoc) {
	t.Helper()
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "reg.db"))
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
		`CREATE TABLE reg_users (id INTEGER PRIMARY KEY, name TEXT NOT NULL, is_admin INTEGER NOT NULL DEFAULT 0)`,
		`CREATE TABLE reg_tags (id INTEGER PRIMARY KEY, name TEXT NOT NULL)`,
		`CREATE TABLE reg_docs_tags (reg_doc_id INTEGER NOT NULL, reg_tag_id INTEGER NOT NULL)`,
		`CREATE TABLE reg_docs (id INTEGER PRIMARY KEY, owner_id INTEGER NOT NULL, title TEXT NOT NULL, status TEXT NOT NULL DEFAULT '', published_at TEXT NOT NULL DEFAULT '', big INTEGER NOT NULL DEFAULT 0, extra TEXT)`,
	} {
		if _, err := connection.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	user := &regUser{Name: "alice"}
	if err := orm.Create(ctx, user); err != nil {
		t.Fatal(err)
	}
	doc := &regDoc{Title: "t", Status: "secret", PublishedAt: "x", Big: 5, Extra: map[string]any{"a": "b"}}
	doc.Owner.ID = user.ID
	if err := orm.Create(ctx, doc); err != nil {
		t.Fatal(err)
	}
	tag := &regTag{Name: "go"}
	if err := orm.Create(ctx, tag); err != nil {
		t.Fatal(err)
	}
	loaded := regLoad(t, doc.ID)
	if err := loaded.Tags.Add(ctx, tag); err != nil {
		t.Fatal(err)
	}
	return user, doc
}

func regLoad(t *testing.T, id int64) *regDoc {
	t.Helper()
	doc, err := orm.Objects[regDoc]().Filter("ID", id).Get(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return doc
}

func regTags(t *testing.T, id int64) int {
	t.Helper()
	tags, err := regLoad(t, id).Tags.All(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return len(tags)
}

func regServe(t *testing.T, viewset *ViewSet[regDoc]) http.Handler {
	t.Helper()
	router := NewRouter("api")
	if err := router.Register("docs", viewset); err != nil {
		t.Fatal(err)
	}
	return router.URLs()
}

func regSerializer(t *testing.T, fields ...string) *Serializer[regDoc] {
	t.Helper()
	serializer, err := NewSerializer[regDoc](fields...)
	if err != nil {
		t.Fatal(err)
	}
	return serializer
}

func regRequest(handler http.Handler, method, target, contentType, body string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, target, strings.NewReader(body))
	if contentType != "" {
		request.Header.Set("Content-Type", contentType)
	}
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	return recorder
}

func TestNestedWritesNeedOptIn(t *testing.T) {
	user, doc := regSetup(t)
	ctx := context.Background()
	url := fmt.Sprintf("/api/docs/%d/", doc.ID)
	escalate := fmt.Sprintf(`{"owner":{"id":%d,"name":"pwned","is_admin":true}}`, user.ID)
	for name, body := range map[string]string{
		"update through relation": escalate,
		"create through relation": `{"owner":{"name":"new"}}`,
		"excluded many-to-many":   `{"tags":[{"name":"injected"}]}`,
	} {
		handler := regServe(t, &ViewSet[regDoc]{Serializer: regSerializer(t, "id", "title", "owner")})
		if got := regRequest(handler, "PATCH", url, "application/json", body); got.Code != http.StatusBadRequest {
			t.Errorf("%s: %d %s", name, got.Code, got.Body)
		}
	}
	// A relation outside the serializer is rejected even as a plain reference.
	handler := regServe(t, &ViewSet[regDoc]{Serializer: regSerializer(t, "id", "title")})
	if got := regRequest(handler, "PATCH", url, "application/json", fmt.Sprintf(`{"owner":{"id":%d}}`, user.ID)); got.Code != http.StatusBadRequest {
		t.Errorf("excluded reference: %d %s", got.Code, got.Body)
	}

	// Opting in writes only the listed fields, and Authorize can refuse.
	serializer := regSerializer(t, "id", "title", "owner")
	if err := serializer.AllowNested("owner", NestedWrite{Update: true, Fields: []string{"name"}}); err != nil {
		t.Fatal(err)
	}
	handler = regServe(t, &ViewSet[regDoc]{Serializer: serializer})
	if got := regRequest(handler, "PATCH", url, "application/json", escalate); got.Code != http.StatusBadRequest {
		t.Errorf("unlisted field: %d %s", got.Code, got.Body)
	}
	if got := regRequest(handler, "PATCH", url, "application/json", `{"owner":{"name":"new"}}`); got.Code != http.StatusBadRequest {
		t.Errorf("create without Create: %d %s", got.Code, got.Body)
	}
	denied := regSerializer(t, "id", "owner")
	if err := denied.AllowNested("owner", NestedWrite{Update: true, Fields: []string{"name"},
		Authorize: func(context.Context, any) error { return errors.New("not yours") }}); err != nil {
		t.Fatal(err)
	}
	if got := regRequest(regServe(t, &ViewSet[regDoc]{Serializer: denied}), "PATCH", url, "application/json",
		fmt.Sprintf(`{"owner":{"id":%d,"name":"x"}}`, user.ID)); got.Code != http.StatusBadRequest {
		t.Errorf("authorize: %d %s", got.Code, got.Body)
	}
	stored, err := orm.Objects[regUser]().Filter("ID", user.ID).Get(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if stored.Name != "alice" || stored.IsAdmin {
		t.Fatalf("user was modified: %q %v", stored.Name, stored.IsAdmin)
	}
	if n, _ := orm.Objects[regUser]().Count(ctx); n != 1 {
		t.Fatalf("users = %d", n)
	}
	if n, _ := orm.Objects[regTag]().Count(ctx); n != 1 {
		t.Fatalf("tags = %d", n)
	}
}

func TestAllowNestedValidatesConfiguration(t *testing.T) {
	serializer := regSerializer(t, "id", "title", "owner")
	for name, write := range map[string]NestedWrite{
		"title": {},
		"tags":  {},
		"owner": {Fields: []string{"id"}},
	} {
		if err := serializer.AllowNested(name, write); err == nil {
			t.Errorf("AllowNested(%q, %+v) succeeded", name, write)
		}
	}
}

func TestRestrictedSerializerKeepsExcludedData(t *testing.T) {
	_, doc := regSetup(t)
	for _, fields := range [][]string{{"id", "title"}, {"id", "title", "owner"}} {
		handler := regServe(t, &ViewSet[regDoc]{Serializer: regSerializer(t, fields...)})
		for _, method := range []string{"PATCH", "PUT"} {
			got := regRequest(handler, method, fmt.Sprintf("/api/docs/%d/", doc.ID), "application/json", `{"title":"new","status":"evil"}`)
			if got.Code != http.StatusOK {
				t.Fatalf("%v %s: %d %s", fields, method, got.Code, got.Body)
			}
		}
		stored := regLoad(t, doc.ID)
		if stored.Title != "new" || stored.Status != "secret" || stored.PublishedAt != "x" || stored.Big != 5 || stored.Extra["a"] != "b" {
			t.Fatalf("%v: %+v", fields, stored)
		}
		if n := regTags(t, doc.ID); n != 1 {
			t.Fatalf("%v: tags = %d", fields, n)
		}
	}
}

func TestPatchKeepsManyToMany(t *testing.T) {
	_, doc := regSetup(t)
	handler := regServe(t, &ViewSet[regDoc]{Serializer: regSerializer(t)})
	url := fmt.Sprintf("/api/docs/%d/", doc.ID)
	got := regRequest(handler, "PATCH", url, "application/json", `{"title":"new"}`)
	if got.Code != http.StatusOK || regTags(t, doc.ID) != 1 {
		t.Fatalf("patch: %d %s tags=%d", got.Code, got.Body, regTags(t, doc.ID))
	}
	got = regRequest(handler, "PATCH", url, "application/json", `{"tags":[]}`)
	if got.Code != http.StatusOK || regTags(t, doc.ID) != 0 {
		t.Fatalf("clear: %d %s tags=%d", got.Code, got.Body, regTags(t, doc.ID))
	}
}

func TestInputValuesAreNotCorrupted(t *testing.T) {
	user, _ := regSetup(t)
	handler := regServe(t, &ViewSet[regDoc]{Serializer: regSerializer(t)})
	got := regRequest(handler, "POST", "/api/docs/", "application/json",
		fmt.Sprintf(`{"owner":%d,"title":"big","big":9007199254740993,"extra":{"k":[1,"x"]}}`, user.ID))
	if got.Code != http.StatusCreated {
		t.Fatalf("json: %d %s", got.Code, got.Body)
	}
	stored, err := orm.Objects[regDoc]().Filter("Title", "big").Get(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if stored.Big != 9007199254740993 || fmt.Sprint(stored.Extra["k"]) != "[1 x]" {
		t.Fatalf("stored = %d %v", stored.Big, stored.Extra)
	}
	got = regRequest(handler, "POST", "/api/docs/", "application/xml",
		fmt.Sprintf(`<root><owner>%d</owner><title>007</title><status>true</status></root>`, user.ID))
	if got.Code != http.StatusCreated || !strings.Contains(got.Body.String(), `"title":"007"`) || !strings.Contains(got.Body.String(), `"status":"true"`) {
		t.Fatalf("xml: %d %s", got.Code, got.Body)
	}
	got = regRequest(handler, "POST", "/api/docs/", "application/json",
		fmt.Sprintf(`{"owner":%d,"title":"bad","extra":"{"}`, user.ID))
	if got.Code != http.StatusBadRequest {
		t.Fatalf("invalid document: %d %s", got.Code, got.Body)
	}
}

func TestFilterByJSONName(t *testing.T) {
	regSetup(t)
	handler := regServe(t, &ViewSet[regDoc]{Serializer: regSerializer(t), FilterFields: []string{"published_at"}})
	got := regRequest(handler, "GET", "/api/docs/?published_at=nope", "", "")
	if !strings.Contains(got.Body.String(), `"count":0`) {
		t.Fatalf("filter ignored: %s", got.Body)
	}
}

func TestBadFormatDoesNotWrite(t *testing.T) {
	user, _ := regSetup(t)
	handler := regServe(t, &ViewSet[regDoc]{Serializer: regSerializer(t)})
	got := regRequest(handler, "POST", "/api/docs/?format=csv", "application/json", fmt.Sprintf(`{"owner":%d,"title":"z"}`, user.ID))
	if got.Code != http.StatusBadRequest {
		t.Fatalf("status = %d", got.Code)
	}
	if n, _ := orm.Objects[regDoc]().Count(context.Background()); n != 1 {
		t.Fatalf("docs = %d", n)
	}
}

func TestCursorWithoutSerializedKey(t *testing.T) {
	user, _ := regSetup(t)
	second := &regDoc{Title: "second"}
	second.Owner.ID = user.ID
	if err := orm.Create(context.Background(), second); err != nil {
		t.Fatal(err)
	}
	handler := regServe(t, &ViewSet[regDoc]{Serializer: regSerializer(t, "title"), Pagination: "cursor", PerPage: 1})
	var page struct {
		Next    string           `json:"next"`
		Results []map[string]any `json:"results"`
	}
	decodeBody(t, regRequest(handler, "GET", "/api/docs/", "", ""), &page)
	decodeBody(t, regRequest(handler, "GET", page.Next, "", ""), &page)
	if len(page.Results) != 1 || page.Results[0]["title"] != "second" {
		t.Fatalf("second page = %+v", page)
	}
}

func TestFailedAuthenticationIsThrottled(t *testing.T) {
	regSetup(t)
	for name, shared := range map[string]cache.Cache{"memory": nil, "cache": cache.NewLocMemCache("reg")} {
		handler := regServe(t, &ViewSet[regDoc]{
			Serializer:    regSerializer(t),
			Throttle:      &Throttle{Limit: 2, Window: time.Hour, Cache: shared},
			Authenticator: StaticTokenAuth{Tokens: map[string]string{"good": "a"}},
		})
		var codes []int
		for _, token := range []string{"g1", "g2", "g3", "good"} {
			request := httptest.NewRequest("GET", "/api/docs/", nil)
			request.Header.Set("Authorization", "Bearer "+token)
			recorder := httptest.NewRecorder()
			handler.ServeHTTP(recorder, request)
			codes = append(codes, recorder.Code)
		}
		if fmt.Sprint(codes) != "[401 401 429 429]" {
			t.Errorf("%s: codes = %v", name, codes)
		}
	}
}

func TestMultipartTempFilesAreRemoved(t *testing.T) {
	regSetup(t)
	temp := t.TempDir()
	t.Setenv("TMPDIR", temp)
	server := httptest.NewServer(regServe(t, &ViewSet[regDoc]{
		Serializer:    regSerializer(t),
		Authenticator: StaticTokenAuth{Tokens: map[string]string{"good": "a"}},
	}))
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, err := writer.CreateFormFile("x", "big.bin")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = part.Write(make([]byte, 12<<20))
	_ = writer.Close()
	request, _ := http.NewRequest(http.MethodPost, server.URL+"/api/docs/", &body)
	request.Header.Set("Content-Type", writer.FormDataContentType())
	request.Header.Set("Authorization", "Bearer good")
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	server.Close()
	left, err := os.ReadDir(temp)
	if err != nil {
		t.Fatal(err)
	}
	if len(left) != 0 {
		t.Fatalf("temporary files left: %v", left)
	}
}

func TestXMLFieldList(t *testing.T) {
	decoded, err := decodeXMLObject([]byte(`<object><field name="title">a</field><field name="body">b</field></object>`))
	if err != nil || decoded["title"] != "a" || decoded["body"] != "b" {
		t.Fatalf("decoded = %v, %v", decoded, err)
	}
}
