package graphql

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v3/db/sqlite"
	"github.com/rroblf01/foundry/v3/orm"
)

func regressionSchema() *Schema {
	s := NewSchema()
	user := Object("User", Field{Name: "id", Type: ID}, Field{Name: "name", Type: String}, Field{Name: "req", Type: NonNull(String)})
	s.RegisterType(user)
	s.QueryField("user", user, func(context.Context, any, map[string]any, ResolveInfo) (any, error) {
		return map[string]any{"id": "1", "name": "ada"}, nil
	})
	s.QueryField("ok", String, func(context.Context, any, map[string]any, ResolveInfo) (any, error) { return "ok", nil })
	s.QueryField("lim", String, func(_ context.Context, _ any, args map[string]any, _ ResolveInfo) (any, error) {
		return fmt.Sprint(args["n"]), nil
	}, Argument{Name: "n", Type: Int, DefaultValue: int64(10)})
	return s
}

func resultJSON(t *testing.T, result *Result) string {
	t.Helper()
	encoded, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	return string(encoded)
}

func TestExecutionSemantics(t *testing.T) {
	schema := regressionSchema()
	nonNull := `"errors":[{"message":"Cannot return null for non-nullable field at user.req.","path":["user","req"]}]`
	for name, c := range map[string]struct{ query, want string }{
		"merged fields":                     {`{ user { id } ...F } fragment F on Query { user { name } }`, `{"data":{"user":{"id":"1","name":"ada"}}}`},
		"skipped spread":                    {`{ ok ...F @include(if:false) } fragment F on Query { user { id } }`, `{"data":{"ok":"ok"}}`},
		"non-null in fragment":              {`{ user { id ...G } } fragment G on User { req }`, `{"data":{"user":null},` + nonNull + `}`},
		"non-null stops at nullable parent": {`{ ok user { req } }`, `{"data":{"ok":"ok","user":null},` + nonNull + `}`},
		"unset variable keeps default":      {`query($n:Int){ lim(n:$n) }`, `{"data":{"lim":"10"}}`},
		"surrogate pair":                    {`{ a: lim(n: 1) @include(if: true) __typename }`, `{"data":{"__typename":"Query","a":"1"}}`},
	} {
		if got := resultJSON(t, schema.Execute(context.Background(), c.query, nil, "")); got != c.want {
			t.Errorf("%s:\n got %s\nwant %s", name, got, c.want)
		}
	}
	lex := &lexer{input: `"\uD83D\uDE00"`}
	if tok, err := lex.next(); err != nil || tok.text != "\U0001F600" {
		t.Errorf("surrogate pair = %q, %v", tok.text, err)
	}
	conflict := schema.Execute(context.Background(), `{ a: ok a: lim }`, nil, "")
	if len(conflict.Errors) != 1 {
		t.Errorf("conflicting aliases: %+v", conflict)
	}
}

func TestQueryCostIsBounded(t *testing.T) {
	schema := regressionSchema()
	var bomb strings.Builder
	bomb.WriteString("{ ...F0 }")
	for i := 0; i < 40; i++ {
		fmt.Fprintf(&bomb, " fragment F%d on Query { ...F%d ...F%d }", i, i+1, i+1)
	}
	bomb.WriteString(" fragment F40 on Query { ok }")
	if got := resultJSON(t, schema.Execute(context.Background(), bomb.String(), nil, "")); got != `{"data":{"ok":"ok"}}` {
		t.Errorf("repeated spreads = %.200s", got)
	}
	cycle := schema.Execute(context.Background(), `{ ...A } fragment A on Query { ok ...A ...A }`, nil, "")
	if cycle.Data != nil || len(cycle.Errors) != 1 {
		t.Errorf("cycle = %.200s", resultJSON(t, cycle))
	}
	var unknown strings.Builder
	unknown.WriteString("{")
	for i := 0; i < 5000; i++ {
		fmt.Fprintf(&unknown, " nope%d", i)
	}
	unknown.WriteString("}")
	if got := schema.Execute(context.Background(), unknown.String(), nil, ""); len(got.Errors) != maxGraphQLErrors {
		t.Errorf("errors = %d", len(got.Errors))
	}
	list := NewSchema()
	item := Object("Item", Field{Name: "n", Type: Int})
	list.QueryField("items", List(item), func(context.Context, any, map[string]any, ResolveInfo) (any, error) {
		return make([]map[string]any, maxGraphQLFields+1), nil
	})
	over := list.Execute(context.Background(), `{ items { n } }`, nil, "")
	if data, _ := over.Data.(map[string]any); data != nil || len(over.Errors) != 1 || over.Errors[0].Message != "Query is too complex." {
		t.Errorf("over budget = %.200s", resultJSON(t, over))
	}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if got := schema.Execute(cancelled, `{ ok }`, nil, ""); len(got.Errors) != 1 || !strings.Contains(got.Errors[0].Message, "cancelled") {
		t.Errorf("cancelled = %+v", got)
	}
	deep := schema.Execute(context.Background(), "{ lim(n: "+strings.Repeat("[", 100000), nil, "")
	if len(deep.Errors) != 1 || !strings.Contains(deep.Errors[0].Message, "nesting too deep") {
		t.Errorf("deep value = %+v", deep.Errors)
	}
}

func TestMutationsNeedPost(t *testing.T) {
	schema := NewSchema()
	calls := 0
	schema.MutationField("del", Boolean, func(context.Context, any, map[string]any, ResolveInfo) (any, error) {
		calls++
		return true, nil
	})
	for _, target := range []string{"/graphql?query=mutation%7Bdel%7D", "/graphql?query=query+A%7Bx%7D+mutation+B%7Bdel%7D&operationName=B"} {
		recorder := httptest.NewRecorder()
		schema.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, target, nil))
		if recorder.Code != http.StatusMethodNotAllowed || calls != 0 {
			t.Errorf("%s: status=%d calls=%d", target, recorder.Code, calls)
		}
	}
}

type regressionTag struct {
	orm.Model
	Name string `foundry:"CharField,max_length=50"`
}

type regressionPost struct {
	orm.Model
	Nick  *string                `foundry:"CharField,max_length=50,null"`
	Score *int64                 `foundry:"IntegerField,null"`
	Code  orm.FK[regressionTag]  `foundry:"ForeignKey,on_delete=CASCADE,null"`
	When  time.Time              `foundry:"DateTimeField"`
	Tags  orm.M2M[regressionTag] `foundry:"ManyToMany"`
}

func TestModelObjectValues(t *testing.T) {
	_ = orm.TryRegister[regressionTag]()
	if err := orm.TryRegister[regressionPost](); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "g.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	defer orm.SetDatabase(connection)()
	post, err := orm.SchemaFor[regressionPost]()
	if err != nil {
		t.Fatal(err)
	}
	tags, err := orm.SchemaFor[regressionTag]()
	if err != nil {
		t.Fatal(err)
	}
	relation := post.ManyToMany[0]
	for _, statement := range []string{
		"CREATE TABLE " + tags.Table + " (id INTEGER PRIMARY KEY, name TEXT)",
		"CREATE TABLE " + post.Table + ` (id INTEGER PRIMARY KEY, nick TEXT, score INTEGER, code_id TEXT, "when" DATETIME)`,
		"CREATE TABLE " + relation.Through + " (" + relation.OwnerColumn + " INTEGER, " + relation.TargetColumn + " INTEGER)",
	} {
		if _, err := connection.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	nick, score := "bob", int64(7)
	full := &regressionPost{Nick: &nick, Score: &score, When: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)}
	tag := &regressionTag{Name: "go"}
	if err := orm.Create(ctx, tag); err != nil {
		t.Fatal(err)
	}
	full.Code.ID = tag.ID
	if err := orm.Create(ctx, full); err != nil {
		t.Fatal(err)
	}
	loaded, err := orm.Objects[regressionPost]().Filter("ID", full.ID).Get(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := loaded.Tags.Add(ctx, tag); err != nil {
		t.Fatal(err)
	}
	schema := NewSchema()
	object := ModelObject[regressionPost]("Post")
	schema.RegisterType(object)
	schema.QueryField("list", List(object), func(ctx context.Context, _ any, _ map[string]any, _ ResolveInfo) (any, error) {
		return orm.Objects[regressionPost]().All(ctx)
	})
	schema.QueryField("empty", object, func(context.Context, any, map[string]any, ResolveInfo) (any, error) {
		return regressionPost{}, nil
	})
	got := resultJSON(t, schema.Execute(ctx, `{ list { nick score code when tags } empty { nick score code } }`, nil, ""))
	want := `{"data":{"empty":{"code":null,"nick":null,"score":null},"list":[{"code":"1","nick":"bob","score":7,"tags":["1"],"when":"2026-01-02T03:04:05Z"}]}}`
	if got != want {
		t.Fatalf("\n got %s\nwant %s", got, want)
	}
}

func TestRelationKeyPrefersNonIntegerKey(t *testing.T) {
	for want, relation := range map[any]orm.FK[regressionTag]{
		"go":     {Key: "go"},
		int64(3): {ID: 3},
		nil:      {},
	} {
		if got := relationKey(reflect.ValueOf(relation)); got != want {
			t.Errorf("relationKey(%+v) = %v, want %v", relation, got, want)
		}
	}
}

func TestSimpleContentTypesCannotMutate(t *testing.T) {
	for contentType, want := range map[string]bool{
		"application/json": true, "application/graphql; charset=utf-8": true,
		"": false, "text/plain": false, "multipart/form-data; boundary=x": false,
	} {
		if preflighted(contentType) != want {
			t.Errorf("preflighted(%q) = %v", contentType, !want)
		}
	}
}
