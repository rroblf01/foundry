package graphql

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3/web"
)

func TestGraphQLDepthFragmentCycleAndPanicSafety(t *testing.T) {
	schema := NewSchema()
	item := Object("Item", Field{Name: "name", Type: String})
	item.AddField(Field{Name: "child", Type: item, Resolve: func(ctx context.Context, source any, args map[string]any, info ResolveInfo) (any, error) {
		return map[string]any{"name": "child"}, nil
	}})
	schema.RegisterType(item)
	schema.QueryField("item", item, func(context.Context, any, map[string]any, ResolveInfo) (any, error) {
		return map[string]any{"name": "root"}, nil
	})

	query := strings.Repeat("{ child ", 80) + "{ name }" + strings.Repeat(" }", 80)
	result := schema.Execute(context.Background(), query, nil, "")
	if len(result.Errors) == 0 {
		t.Fatal("deeply nested GraphQL query accepted")
	}

	cycle := `{ item { ...A } } fragment A on Item { ...B } fragment B on Item { ...A }`
	result = schema.Execute(context.Background(), cycle, nil, "")
	if len(result.Errors) == 0 {
		t.Fatal("recursive fragment was not rejected")
	}

	panicking := NewSchema()
	panicking.QueryField("boom", String, func(context.Context, any, map[string]any, ResolveInfo) (any, error) {
		panic("boom")
	})
	result = panicking.Execute(context.Background(), `{ boom }`, nil, "")
	if len(result.Errors) == 0 || !strings.Contains(result.Errors[0].Message, "panic") {
		t.Fatalf("panic result = %+v", result)
	}

	handler := panicking.HandlerWithOptions(HTTPOptions{MaxBodyBytes: 32})
	oversized := httptest.NewRequest(http.MethodPost, "/graphql", strings.NewReader(`{"query":"`+strings.Repeat("a", 100)+`"}`))
	oversized.Header.Set("Content-Type", "application/json")
	httpRecorder := httptest.NewRecorder()
	handler(httpRecorder, &web.Request{Request: oversized})
	if httpRecorder.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized GraphQL status = %d body=%s", httpRecorder.Code, httpRecorder.Body.String())
	}
}

func TestGraphQLIDVariableCoercion(t *testing.T) {
	schema := NewSchema()
	schema.QueryField("echoID", ID, func(_ context.Context, _ any, args map[string]any, _ ResolveInfo) (any, error) {
		return args["id"], nil
	}, Argument{Name: "id", Type: NonNull(ID)})
	// JSON variables decode numbers as float64; ID must accept an integral
	// value and keep it usable by ORM resolvers.
	result := schema.Execute(context.Background(), `query Echo($id: ID!) { echoID(id: $id) }`, map[string]any{"id": float64(42)}, "Echo")
	if len(result.Errors) > 0 {
		t.Fatalf("ID variable errors = %+v", result.Errors)
	}
	if got := result.Data.(map[string]any)["echoID"]; got != "42" {
		t.Fatalf("echoID = %#v", got)
	}
	result = schema.Execute(context.Background(), `{ echoID(id: "abc") }`, nil, "")
	if len(result.Errors) > 0 || result.Data.(map[string]any)["echoID"] != "abc" {
		t.Fatalf("string ID result = %+v", result)
	}
	if result := schema.Execute(context.Background(), `{ echoID(id: 1.5) }`, nil, ""); len(result.Errors) == 0 {
		t.Fatal("fractional ID accepted")
	}
}

func TestGraphQLHTTPBodyLimit(t *testing.T) {
	schema := NewSchema()
	schema.QueryField("ok", String, func(context.Context, any, map[string]any, ResolveInfo) (any, error) { return "ok", nil })
	handler := schema.HandlerWithOptions(HTTPOptions{MaxBodyBytes: 16})
	request := httptest.NewRequest(http.MethodPost, "/graphql", strings.NewReader(`{"query":"{ ok } trailing"}`))
	request.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	handler(recorder, &web.Request{Request: request})
	if recorder.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("body limit status = %d body=%s", recorder.Code, recorder.Body.String())
	}
}

func TestGraphQLHandlerCanDisableGET(t *testing.T) {
	schema := NewSchema()
	schema.QueryField("ok", String, func(context.Context, any, map[string]any, ResolveInfo) (any, error) { return "ok", nil })
	handler := schema.HandlerWithOptions(HTTPOptions{})
	request := httptest.NewRequest(http.MethodGet, "/graphql?query=%7Bok%7D", nil)
	recorder := httptest.NewRecorder()
	handler(recorder, &web.Request{Request: request})
	if recorder.Code != http.StatusMethodNotAllowed || recorder.Header().Get("Allow") != "POST" {
		t.Fatalf("GET disabled status=%d allow=%q", recorder.Code, recorder.Header().Get("Allow"))
	}
}
