package graphql

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3/orm"
)

type Author struct {
	ID   int64
	Name string
}

func TestSchemaQueryVariablesFragmentsDirectives(t *testing.T) {
	schema := NewSchema()
	authorType := Object("Author",
		Field{Name: "name", Type: String},
		Field{Name: "books", Type: List(String), Args: []Argument{{Name: "limit", Type: Int, DefaultValue: int64(10)}}, Resolve: func(ctx context.Context, source any, args map[string]any, info ResolveInfo) (any, error) {
			books := []string{"A", "B", "C"}
			limit := int(args["limit"].(int64))
			if limit < len(books) {
				books = books[:limit]
			}
			return books, nil
		}},
	)
	schema.RegisterType(authorType)
	schema.QueryField("author", authorType, func(ctx context.Context, source any, args map[string]any, info ResolveInfo) (any, error) {
		return map[string]any{"name": "Ada", "typename": info.ParentType}, nil
	}, Argument{Name: "id", Type: NonNull(ID)})
	schema.MutationField("rename", String, func(ctx context.Context, source any, args map[string]any, info ResolveInfo) (any, error) {
		return args["name"], nil
	}, Argument{Name: "name", Type: NonNull(String)})

	query := `query GetAuthor($id: ID!, $withBooks: Boolean = true) {
		__typename
		a: author(id: $id) {
			...AuthorFields
			books(limit: 2) @include(if: $withBooks)
			hidden: name @skip(if: true)
		}
	}
	fragment AuthorFields on Author { name }`
	variables := map[string]any{"id": 42}
	result := schema.Execute(context.Background(), query, variables, "GetAuthor")
	if len(result.Errors) > 0 {
		t.Fatalf("errors = %+v", result.Errors)
	}
	data := result.Data.(map[string]any)
	if data["__typename"] != "Query" {
		t.Fatalf("typename = %v", data["__typename"])
	}
	author := data["a"].(map[string]any)
	if author["name"] != "Ada" {
		t.Fatalf("author = %+v", author)
	}
	books, ok := author["books"].([]any)
	if !ok || len(books) != 2 || books[0] != "A" || books[1] != "B" {
		t.Fatalf("books = %#v", author["books"])
	}
	if _, present := author["hidden"]; present {
		t.Fatalf("skipped field present: %+v", author)
	}

	// Variables and default values on mutations.
	result = schema.Execute(context.Background(), `mutation Rename($name: String!) { rename(name: $name) }`, map[string]any{"name": "Grace"}, "Rename")
	if len(result.Errors) > 0 || result.Data.(map[string]any)["rename"] != "Grace" {
		t.Fatalf("mutation result = %+v", result)
	}

	// Missing required variable and invalid field produce structured errors.
	result = schema.Execute(context.Background(), `query Q($id: ID!) { author(id: $id) { name } }`, nil, "Q")
	if len(result.Errors) == 0 || !strings.Contains(result.Errors[0].Message, "required") {
		t.Fatalf("missing variable result = %+v", result)
	}
	result = schema.Execute(context.Background(), `{ author(id: 1) { missing } }`, nil, "")
	if len(result.Errors) == 0 || !strings.Contains(result.Errors[0].Message, "Cannot query field") {
		t.Fatalf("unknown field result = %+v", result)
	}
	result = schema.Execute(context.Background(), `{ author(id: 1) { boom } }`, nil, "")
	_ = result

	// Resolver errors and non-null propagation.
	failing := NewSchema()
	failing.RegisterType(Object("Thing", Field{Name: "name", Type: String}))
	failing.QueryField("thing", NonNull(&namedType{"Thing"}), func(ctx context.Context, source any, args map[string]any, info ResolveInfo) (any, error) {
		return nil, errors.New("resolver failed")
	})
	result = failing.Execute(context.Background(), `{ thing { name } }`, nil, "")
	if result.Data.(map[string]any)["thing"] != nil || len(result.Errors) == 0 {
		t.Fatalf("resolver error result = %+v", result)
	}
}

func TestSchemaSyntaxErrors(t *testing.T) {
	schema := NewSchema()
	result := schema.Execute(context.Background(), `{ broken(`, nil, "")
	if len(result.Errors) == 0 {
		t.Fatal("expected parse error")
	}
	result = schema.Execute(context.Background(), ``, nil, "")
	if len(result.Errors) == 0 {
		t.Fatal("expected empty query error")
	}
}

type modelAuthor struct {
	orm.Model
	Name string `foundry:"CharField,max_length=80"`
}

func (modelAuthor) Meta() orm.Meta { return orm.Meta{TableName: "graphql_authors"} }

func init() { _ = orm.TryRegister[modelAuthor]() }

func TestModelObject(t *testing.T) {
	authorType := ModelObject[modelAuthor]("ModelAuthor")
	if _, ok := authorType.Lookup("id"); !ok {
		t.Fatalf("fields = %+v", authorType.Fields)
	}
	if field, ok := authorType.Lookup("name"); !ok || field.Type.String() != "String" {
		t.Fatalf("name field = %+v", field)
	}
	schema := NewSchema()
	schema.RegisterType(authorType)
	schema.QueryField("author", authorType, func(ctx context.Context, source any, args map[string]any, info ResolveInfo) (any, error) {
		return &modelAuthor{Model: orm.Model{ID: 7}, Name: "Ursula"}, nil
	})
	result := schema.Execute(context.Background(), `{ author { id name } }`, nil, "")
	if len(result.Errors) > 0 {
		t.Fatalf("errors = %+v", result.Errors)
	}
	author := result.Data.(map[string]any)["author"].(map[string]any)
	if author["id"] != "7" || author["name"] != "Ursula" {
		t.Fatalf("author = %+v", author)
	}
}

func TestHTTPHandlerThroughServeHTTP(t *testing.T) {
	schema := NewSchema()
	schema.QueryField("echo", String, func(ctx context.Context, source any, args map[string]any, info ResolveInfo) (any, error) {
		return args["text"], nil
	}, Argument{Name: "text", Type: String})

	request := httptest.NewRequest(http.MethodPost, "/graphql", strings.NewReader(`{"query":"query Echo($t: String) { echo(text: $t) }","variables":{"t":"hi"}}`))
	request.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	schema.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", recorder.Code, recorder.Body.String())
	}
	var payload struct {
		Data   map[string]any `json:"data"`
		Errors []FieldError   `json:"errors"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Data["echo"] != "hi" || len(payload.Errors) != 0 {
		t.Fatalf("payload = %+v", payload)
	}

	getRequest := httptest.NewRequest(http.MethodGet, "/graphql?query="+`%7B%20echo(text%3A%20%22get%22)%20%7D`, nil)
	getRecorder := httptest.NewRecorder()
	schema.ServeHTTP(getRecorder, getRequest)
	if getRecorder.Code != http.StatusOK || !strings.Contains(getRecorder.Body.String(), `"echo":"get"`) {
		t.Fatalf("GET response = %d %s", getRecorder.Code, getRecorder.Body.String())
	}
}
