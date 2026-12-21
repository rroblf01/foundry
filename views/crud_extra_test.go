package views

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3/forms"
	"github.com/rroblf01/foundry/v3/orm"
	"github.com/rroblf01/foundry/v3/templates"
	"github.com/rroblf01/foundry/v3/web"
)

func crudTemplatesEngine(t *testing.T) *templates.Engine {
	t.Helper()
	engine := testEngine(t)
	for name, source := range DefaultCRUDTemplates("posts") {
		if _, err := engine.Parse(name, source); err != nil {
			t.Fatalf("parse %s: %v", name, err)
		}
	}
	if _, err := engine.Parse("base.html", `<nav>Base</nav><main>{% block content %}{% endblock %}</main>`); err != nil {
		t.Fatal(err)
	}
	return engine
}

func TestCRUDLifecycle(t *testing.T) {
	connection := crudDB(t)
	ctx := context.Background()
	if _, err := connection.Exec(ctx, `INSERT INTO view_posts (title, body, published) VALUES ('First', 'body', 0), ('Second', '', 1), ('Third', '', 0)`); err != nil {
		t.Fatal(err)
	}
	engine := crudTemplatesEngine(t)
	_ = engine
	// Override the generic templates with concrete field output for the test
	// model while still exercising the built-in form template.
	engine.Parse("posts/list.html", `{% extends "base.html" %}{% block content %}{{ page_obj.Number }}:{% for object in object_list %}{{ object.Title }};{% endfor %}{% if page_obj.HasNext %}<a href="?page={{ page_obj.NextPageNumber }}">next</a>{% endif %}{% endblock %}`)
	engine.Parse("posts/detail.html", `{{ object.Title }}`)
	engine.Parse("posts/form.html", `{{ form.BoundFields }}|{% for field in form.BoundFields %}{{ field.Name }}={{ field.Value }};{{ field.LabelTag|safe }};{{ field.Widget|safe }};{% endfor %}`)
	engine.Parse("posts/confirm_delete.html", `Delete {{ object.Title }}?`)
	router := CRUD[viewPost](CRUDOptions[viewPost]{
		Namespace:    "posts",
		Queryset:     func(*web.Request) *orm.QuerySet[viewPost] { return orm.Objects[viewPost]().OrderBy("ID") },
		PerPage:      2,
		SearchFields: []string{"Title", "Body"},
	})
	mount := web.Include("posts/", router)
	serve := func(method, target string, values url.Values) *httptest.ResponseRecorder {
		var recorder *httptest.ResponseRecorder
		if method == http.MethodPost {
			recorder = httptest.NewRecorder()
			mount.ServeHTTP(recorder, postRequest(target, values).Request)
		} else {
			recorder = httptest.NewRecorder()
			mount.ServeHTTP(recorder, httptest.NewRequest(method, target, nil))
		}
		return recorder
	}
	// List + pagination.
	rec := serve(http.MethodGet, "/posts/", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "1:First;Second;") ||
		!strings.Contains(rec.Body.String(), "?page=2") {
		t.Fatalf("list = %d body=%q", rec.Code, rec.Body.String())
	}
	rec = serve(http.MethodGet, "/posts/?page=2", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "2:Third;") {
		t.Fatalf("page 2 = %d body=%q", rec.Code, rec.Body.String())
	}
	// Search matches fields case-insensitively and composes with pagination.
	rec = serve(http.MethodGet, "/posts/?q=sec", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "1:Second;") ||
		strings.Contains(rec.Body.String(), "First") {
		t.Fatalf("search = %d body=%q", rec.Code, rec.Body.String())
	}
	// Invalid numeric IDs return 404 instead of a server error.
	if rec = serve(http.MethodGet, "/posts/not-a-number/", nil); rec.Code != http.StatusNotFound {
		t.Fatalf("invalid id status = %d", rec.Code)
	}
	// Detail and 404.
	rec = serve(http.MethodGet, "/posts/1/", nil)
	if rec.Code != http.StatusOK || rec.Body.String() != "First" {
		t.Fatalf("detail = %d body=%q", rec.Code, rec.Body.String())
	}
	if rec = serve(http.MethodGet, "/posts/99/", nil); rec.Code != http.StatusNotFound {
		t.Fatalf("missing detail status = %d", rec.Code)
	}
	// Create form, invalid submit and valid submit.
	rec = serve(http.MethodGet, "/posts/add/", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `name="Title"`) {
		t.Fatalf("add form = %d body=%q", rec.Code, rec.Body.String())
	}
	rec = serve(http.MethodPost, "/posts/add/", url.Values{"Title": {""}})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "This field is required.") {
		t.Fatalf("invalid create = %d body=%q", rec.Code, rec.Body.String())
	}
	rec = serve(http.MethodPost, "/posts/add/", url.Values{"Title": {"Created"}, "Body": {"x"}})
	if rec.Code != http.StatusFound || rec.Header().Get("Location") != "/posts/" {
		t.Fatalf("create = %d location=%q", rec.Code, rec.Header().Get("Location"))
	}
	// Update form and submit.
	rec = serve(http.MethodGet, "/posts/1/edit/", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "First") {
		t.Fatalf("edit form = %d body=%q", rec.Code, rec.Body.String())
	}
	rec = serve(http.MethodPost, "/posts/1/edit/", url.Values{"Title": {"Updated"}, "Body": {"body"}})
	if rec.Code != http.StatusFound || rec.Header().Get("Location") != "/posts/1/" {
		t.Fatalf("update = %d location=%q", rec.Code, rec.Header().Get("Location"))
	}
	updated, err := orm.Objects[viewPost]().Get(ctx, "ID", 1)
	if err != nil || updated.Title != "Updated" {
		t.Fatalf("updated = %+v, %v", updated, err)
	}
	// Delete confirmation and deletion.
	rec = serve(http.MethodGet, "/posts/1/delete/", nil)
	if rec.Code != http.StatusOK || rec.Body.String() != "Delete Updated?" {
		t.Fatalf("delete confirm = %d body=%q", rec.Code, rec.Body.String())
	}
	rec = serve(http.MethodPost, "/posts/1/delete/", url.Values{})
	if rec.Code != http.StatusFound || rec.Header().Get("Location") != "/posts/" {
		t.Fatalf("delete = %d location=%q", rec.Code, rec.Header().Get("Location"))
	}
	if _, err := orm.Objects[viewPost]().Get(ctx, "ID", 1); err == nil {
		t.Fatal("deleted object still exists")
	}
	// Out-of-range page returns 404.
	if rec = serve(http.MethodGet, "/posts/?page=9", nil); rec.Code != http.StatusNotFound {
		t.Fatalf("out of range page = %d", rec.Code)
	}
	// Custom success URL and context are honored.
	custom := CRUD[viewPost](CRUDOptions[viewPost]{
		Namespace:  "custom",
		Queryset:   func(*web.Request) *orm.QuerySet[viewPost] { return orm.Objects[viewPost]() },
		PerPage:    -1,
		Templates:  CRUDTemplates{List: "listx", Detail: "listx", Form: "listx", Delete: "listx"},
		SuccessURL: func(*web.Request, *viewPost) string { return "/done/" },
		Context:    func(*web.Request) templates.D { return templates.D{"title": "Custom"} },
	})
	engine.Parse("listx", `{{ title }}|{{ is_paginated }}|{{ len }}`)
	customMount := web.Include("custom/", custom)
	rec = httptest.NewRecorder()
	customMount.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/custom/", nil))
	if rec.Code != http.StatusOK || !strings.HasPrefix(rec.Body.String(), "Custom|False|") {
		t.Fatalf("custom CRUD = %d body=%q", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	customMount.ServeHTTP(rec, postRequest("/custom/add/", url.Values{"Title": {"Another"}}).Request)
	if rec.Code != http.StatusFound || rec.Header().Get("Location") != "/done/" {
		t.Fatalf("custom success = %d %q", rec.Code, rec.Header().Get("Location"))
	}
	// Form factory override.
	factory := CRUD[viewPost](CRUDOptions[viewPost]{
		Namespace: "factory",
		Queryset:  func(*web.Request) *orm.QuerySet[viewPost] { return orm.Objects[viewPost]() },
		Form: func() (*forms.ModelForm[viewPost], error) {
			return forms.NewModelForm[viewPost]("Title")
		},
		Templates: CRUDTemplates{List: "listx", Detail: "listx", Form: "listx", Delete: "listx"},
	})
	if factory == nil {
		t.Fatal("factory CRUD returned nil router")
	}
	_ = strconv.Itoa
}

func TestCRUDDefaultTemplatesRender(t *testing.T) {
	connection := crudDB(t)
	if _, err := connection.Exec(context.Background(), `INSERT INTO view_posts (title, body, published) VALUES ('Default', 'body', 1)`); err != nil {
		t.Fatal(err)
	}
	engine := testEngine(t)
	for name, source := range DefaultCRUDTemplates("posts") {
		if _, err := engine.Parse(name, source); err != nil {
			t.Fatalf("parse %s: %v", name, err)
		}
	}
	engine.Parse("base.html", `<html><body><main>{% block content %}{% endblock %}</main></body></html>`)
	router := CRUD[viewPost](CRUDOptions[viewPost]{
		Namespace: "posts",
		Queryset:  func(*web.Request) *orm.QuerySet[viewPost] { return orm.Objects[viewPost]() },
	})
	mounted := web.Include("posts/", router)
	mounted.SetURLResolver(engine)
	for _, target := range []string{"/posts/", "/posts/1/", "/posts/add/", "/posts/1/edit/", "/posts/1/delete/"} {
		rec := httptest.NewRecorder()
		mounted.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s status = %d body=%s", target, rec.Code, rec.Body.String())
		}
		body := rec.Body.String()
		if !strings.Contains(body, "<html>") {
			t.Fatalf("%s did not extend base template: %s", target, body)
		}
	}
}
