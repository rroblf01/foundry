package views

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3/db/sqlite"
	"github.com/rroblf01/foundry/v3/forms"
	"github.com/rroblf01/foundry/v3/orm"
	"github.com/rroblf01/foundry/v3/templates"
	"github.com/rroblf01/foundry/v3/web"
)

type viewPost struct {
	orm.Model
	Title     string `foundry:"CharField,max_length=100"`
	Body      string `foundry:"TextField,blank"`
	Published bool   `foundry:"BooleanField,default=false"`
}

func (viewPost) Meta() orm.Meta { return orm.Meta{TableName: "view_posts", Ordering: []string{"id"}} }

func init() { _ = orm.TryRegister[viewPost]() }

func crudDB(t *testing.T) *sqlite.DB {
	t.Helper()
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "crud.db"))
	if err != nil {
		t.Fatal(err)
	}
	restore := orm.SetDatabase(connection)
	t.Cleanup(func() {
		_ = connection.Close()
		restore()
	})
	if _, err := connection.Exec(context.Background(), `CREATE TABLE view_posts (
		id INTEGER PRIMARY KEY,
		title TEXT NOT NULL,
		body TEXT NOT NULL DEFAULT '',
		published INTEGER NOT NULL DEFAULT 0
	)`); err != nil {
		t.Fatal(err)
	}
	return connection
}

func postRequest(target string, values url.Values) *web.Request {
	encoded := values.Encode()
	request := httptest.NewRequest(http.MethodPost, target, strings.NewReader(encoded))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if err := request.ParseForm(); err != nil {
		panic(err)
	}
	return &web.Request{Request: request, Params: map[string]string{}}
}

func TestPaginator(t *testing.T) {
	paginator := NewPaginator(95, 10)
	if paginator.NumPages != 10 {
		t.Fatalf("num pages = %d", paginator.NumPages)
	}
	page, err := paginator.Page(10)
	if err != nil {
		t.Fatal(err)
	}
	if page.StartIndex != 91 || page.EndIndex != 95 || !page.HasPrev || page.HasNext {
		t.Fatalf("page = %+v", page)
	}
	if _, err := paginator.Page(0); err == nil {
		t.Fatal("page 0 accepted")
	}
	if _, err := paginator.Page(11); err == nil {
		t.Fatal("page 11 accepted")
	}
	empty := NewPaginator(0, 10)
	if empty.NumPages != 0 {
		t.Fatalf("empty pages = %d", empty.NumPages)
	}
	if _, err := empty.Page(1); err != nil {
		t.Fatalf("empty page 1: %v", err)
	}
	if _, err := empty.Page(2); err == nil {
		t.Fatal("empty page 2 accepted")
	}
}

func TestPaginateSlice(t *testing.T) {
	items := []int{1, 2, 3, 4, 5}
	page, err := PaginateSlice(items, 2, 2)
	if err != nil {
		t.Fatal(err)
	}
	if got := page.Items.([]int); len(got) != 2 || got[0] != 3 || got[1] != 4 {
		t.Fatalf("items = %v", got)
	}
	last, err := PaginateSlice(items, 3, 2)
	if err != nil || len(last.Items.([]int)) != 1 {
		t.Fatalf("last page = %+v, %v", last, err)
	}
	if _, err := PaginateSlice(items, 4, 2); err == nil {
		t.Fatal("out of range slice page accepted")
	}
}

func TestPaginatedListView(t *testing.T) {
	connection := crudDB(t)
	ctx := context.Background()
	for i := 1; i <= 5; i++ {
		if _, err := connection.Exec(ctx, `INSERT INTO view_posts (title, body, published) VALUES (?, ?, ?)`,
			"Post "+strconv.Itoa(i), "", false); err != nil {
			t.Fatal(err)
		}
	}
	engine := testEngine(t)
	engine.Parse("list.html", `{{ page_obj.Number }}/{{ paginator.NumPages }}|{% for post in object_list %}{{ post.Title }};{% endfor %}`)
	handler := PaginatedListView("list.html", func(*web.Request) *orm.QuerySet[viewPost] {
		return orm.Objects[viewPost]()
	}, 2)
	request := testRequest(http.MethodGet, "/posts/?page=2")
	recorder := httptest.NewRecorder()
	handler(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d", recorder.Code)
	}
	if got := recorder.Body.String(); got != "2/3|Post 3;Post 4;" {
		t.Fatalf("body = %q", got)
	}
	recorder = httptest.NewRecorder()
	handler(recorder, testRequest(http.MethodGet, "/posts/?page=9"))
	if recorder.Code != http.StatusNotFound {
		t.Fatalf("out of range status = %d", recorder.Code)
	}
}

func TestCreateView(t *testing.T) {
	_ = crudDB(t)
	engine := testEngine(t)
	engine.Parse("create.html", `{{ form.AsDiv|safe }}`)
	handler := CreateView(CreateViewOptions[viewPost]{
		Template: "create.html",
		Form:     func() (*forms.ModelForm[viewPost], error) { return forms.NewModelForm[viewPost]() },
		SuccessURL: func(*web.Request, *viewPost) string {
			return "/posts/"
		},
	})

	recorder := httptest.NewRecorder()
	handler(recorder, testRequest(http.MethodGet, "/posts/new/"))
	if recorder.Code != http.StatusOK || !strings.Contains(recorder.Body.String(), `name="Title"`) {
		t.Fatalf("get status=%d body=%q", recorder.Code, recorder.Body.String())
	}

	recorder = httptest.NewRecorder()
	handler(recorder, postRequest("/posts/new/", url.Values{"Title": {"Hello"}, "Body": {"World"}}))
	if recorder.Code != http.StatusSeeOther && recorder.Code != http.StatusFound {
		t.Fatalf("post status = %d body=%q", recorder.Code, recorder.Body.String())
	}
	if got := recorder.Header().Get("Location"); got != "/posts/" {
		t.Fatalf("location = %q", got)
	}
	count, err := orm.Objects[viewPost]().Count(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("rows = %d", count)
	}

	recorder = httptest.NewRecorder()
	handler(recorder, postRequest("/posts/new/", url.Values{"Title": {""}}))
	if recorder.Code != http.StatusOK || !strings.Contains(recorder.Body.String(), "required") {
		t.Fatalf("invalid status=%d body=%q", recorder.Code, recorder.Body.String())
	}
}

func TestUpdateView(t *testing.T) {
	connection := crudDB(t)
	ctx := context.Background()
	if _, err := connection.Exec(ctx, `INSERT INTO view_posts (title, body, published) VALUES ('Before', 'body', 0)`); err != nil {
		t.Fatal(err)
	}
	engine := testEngine(t)
	engine.Parse("update.html", `{{ object.Title }}|{{ form.AsDiv|safe }}`)
	handler := UpdateView(UpdateViewOptions[viewPost]{
		Template: "update.html",
		Fetch: func(*web.Request) (*viewPost, error) {
			return orm.Objects[viewPost]().Get(ctx, "ID", 1)
		},
		Form: func() (*forms.ModelForm[viewPost], error) { return forms.NewModelForm[viewPost]() },
		SuccessURL: func(*web.Request, *viewPost) string {
			return "/posts/1/"
		},
	})

	recorder := httptest.NewRecorder()
	handler(recorder, testRequest(http.MethodGet, "/posts/1/edit/"))
	if recorder.Code != http.StatusOK || !strings.Contains(recorder.Body.String(), "Before") {
		t.Fatalf("get status=%d body=%q", recorder.Code, recorder.Body.String())
	}

	recorder = httptest.NewRecorder()
	handler(recorder, postRequest("/posts/1/edit/", url.Values{"Title": {"After"}, "Body": {"changed"}}))
	if recorder.Code != http.StatusSeeOther && recorder.Code != http.StatusFound {
		t.Fatalf("post status = %d body=%q", recorder.Code, recorder.Body.String())
	}
	updated, err := orm.Objects[viewPost]().Get(ctx, "ID", 1)
	if err != nil {
		t.Fatal(err)
	}
	if updated.Title != "After" || updated.Body != "changed" {
		t.Fatalf("updated = %+v", updated)
	}
}

func TestDeleteView(t *testing.T) {
	connection := crudDB(t)
	ctx := context.Background()
	if _, err := connection.Exec(ctx, `INSERT INTO view_posts (title, body, published) VALUES ('Gone', '', 0)`); err != nil {
		t.Fatal(err)
	}
	engine := testEngine(t)
	engine.Parse("delete.html", `Delete {{ object.Title }}?`)
	handler := DeleteView(DeleteViewOptions[viewPost]{
		Template: "delete.html",
		Fetch: func(*web.Request) (*viewPost, error) {
			return orm.Objects[viewPost]().Get(ctx, "ID", 1)
		},
		SuccessURL: func(*web.Request, *viewPost) string { return "/posts/" },
	})
	recorder := httptest.NewRecorder()
	handler(recorder, testRequest(http.MethodGet, "/posts/1/delete/"))
	if !strings.Contains(recorder.Body.String(), "Delete Gone?") {
		t.Fatalf("body = %q", recorder.Body.String())
	}
	recorder = httptest.NewRecorder()
	handler(recorder, postRequest("/posts/1/delete/", url.Values{}))
	if recorder.Code != http.StatusSeeOther && recorder.Code != http.StatusFound {
		t.Fatalf("post status = %d", recorder.Code)
	}
	if _, err := orm.Objects[viewPost]().Get(ctx, "ID", 1); err == nil {
		t.Fatal("object still exists")
	}
}

func TestFormView(t *testing.T) {
	engine := testEngine(t)
	engine.Parse("form.html", `{{ form.AsDiv }}{{ submitted }}`)
	var cleaned string
	handler := FormView(FormViewOptions{
		Template: "form.html",
		Form: func() *forms.Form {
			return forms.New(forms.Char("Name", forms.Required()))
		},
		OnValid: func(_ context.Context, form *forms.Form) error {
			cleaned = form.CleanedData()["Name"].(string)
			return nil
		},
		SuccessURL: func(*web.Request) string { return "/done/" },
	})
	recorder := httptest.NewRecorder()
	handler(recorder, postRequest("/form/", url.Values{"Name": {"Ada"}}))
	if recorder.Code != http.StatusSeeOther && recorder.Code != http.StatusFound {
		t.Fatalf("status = %d", recorder.Code)
	}
	if cleaned != "Ada" {
		t.Fatalf("cleaned = %q", cleaned)
	}
}

func TestCreateViewOversizedBodyReturns413(t *testing.T) {
	_ = crudDB(t)
	engine := testEngine(t)
	engine.Parse("create.html", `{{ form.AsDiv|safe }}`)
	handler := CreateView(CreateViewOptions[viewPost]{
		Template:   "create.html",
		Form:       func() (*forms.ModelForm[viewPost], error) { return forms.NewModelForm[viewPost]() },
		SuccessURL: func(*web.Request, *viewPost) string { return "/posts/" },
	})
	request := httptest.NewRequest(http.MethodPost, "/posts/new/", strings.NewReader(strings.Repeat("x", 2048)))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	recorder := httptest.NewRecorder()
	request.Body = http.MaxBytesReader(recorder, request.Body, 128)
	handler(recorder, &web.Request{Request: request, Params: map[string]string{}})
	if recorder.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d, want 413; body=%q", recorder.Code, recorder.Body.String())
	}
}

type viewNote struct {
	orm.Model
	Title string `foundry:"CharField,max_length=100"`
}

func (viewNote) Meta() orm.Meta {
	return orm.Meta{TableName: "view_notes", Validators: map[string][]orm.Validator{"Title": {
		func(value any) error {
			if value == "taken" {
				return errors.New("Already taken.")
			}
			return nil
		},
	}}}
}

func TestCreateViewShowsModelValidation(t *testing.T) {
	_ = orm.TryRegister[viewNote]()
	crudDB(t)
	directory := t.TempDir()
	if err := os.WriteFile(filepath.Join(directory, "f.html"), []byte(`{{ form }}`), 0o600); err != nil {
		t.Fatal(err)
	}
	previous := Engine
	Engine = templates.New(directory)
	defer func() { Engine = previous }()
	view := CreateView(CreateViewOptions[viewNote]{
		Template:   "f.html",
		Form:       func() (*forms.ModelForm[viewNote], error) { return forms.NewModelForm[viewNote]() },
		SuccessURL: func(*web.Request, *viewNote) string { return "/" },
	})
	recorder := httptest.NewRecorder()
	view(recorder, postRequest("/", url.Values{"Title": {"taken"}}))
	if recorder.Code != http.StatusOK || !strings.Contains(recorder.Body.String(), "Already taken.") {
		t.Fatalf("%d %s", recorder.Code, recorder.Body.String())
	}
}
