package admin

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3/orm"
)

type autoAuthor struct {
	orm.Model
	Name string `foundry:"CharField,max_length=100"`
}

func (autoAuthor) Meta() orm.Meta {
	return orm.Meta{TableName: "auto_authors", Ordering: []string{"id"}}
}

type autoTag struct {
	orm.Model
	Name string `foundry:"CharField,max_length=100"`
}

func (autoTag) Meta() orm.Meta { return orm.Meta{TableName: "auto_tags", Ordering: []string{"id"}} }

type autoPost struct {
	orm.Model
	Title  string             `foundry:"CharField,max_length=100"`
	Author orm.FK[autoAuthor] `foundry:"ForeignKey,on_delete=CASCADE"`
	Tags   orm.M2M[autoTag]   `foundry:"ManyToMany"`
}

func (autoPost) Meta() orm.Meta { return orm.Meta{TableName: "auto_posts", Ordering: []string{"id"}} }

func init() {
	_ = orm.TryRegister[autoAuthor]()
	_ = orm.TryRegister[autoTag]()
	_ = orm.TryRegister[autoPost]()
	if err := Register[autoAuthor](Options{
		VerboseName: "Auto authors", ListDisplay: []string{"Name"}, SearchFields: []string{"Name"},
	}); err != nil {
		panic(err)
	}
	if err := Register[autoTag](Options{
		VerboseName: "Auto tags", ListDisplay: []string{"Name"}, SearchFields: []string{"Name"},
	}); err != nil {
		panic(err)
	}
	if err := Register[autoPost](Options{
		VerboseName:        "Auto posts",
		ListDisplay:        []string{"Title", "Author"},
		AutocompleteFields: []string{"Author", "Tags"},
	}); err != nil {
		panic(err)
	}
}

func TestAutocompleteEndpoint(t *testing.T) {
	handler, cookie, ctx := newAdmin(t)
	alice := &autoAuthor{Name: "Alice"}
	bob := &autoAuthor{Name: "Bob"}
	for _, author := range []*autoAuthor{alice, bob} {
		if err := orm.Create(ctx, author); err != nil {
			t.Fatal(err)
		}
	}
	goTag := &autoTag{Name: "golang"}
	rustTag := &autoTag{Name: "rust"}
	for _, tag := range []*autoTag{goTag, rustTag} {
		if err := orm.Create(ctx, tag); err != nil {
			t.Fatal(err)
		}
	}

	check := func(field, term string, wantIDs ...int64) {
		t.Helper()
		target := "/admin/autocomplete/?app=admin&model=autopost&field=" + field + "&term=" + url.QueryEscape(term)
		recorder := do(handler, http.MethodGet, target, cookie, nil)
		if recorder.Code != http.StatusOK {
			t.Fatalf("%s = %d: %s", target, recorder.Code, recorder.Body.String())
		}
		var response autocompleteResponse
		if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
			t.Fatalf("decode %q: %v", recorder.Body.String(), err)
		}
		got := make(map[int64]bool)
		for _, result := range response.Results {
			id, _ := strconv.ParseInt(result.ID, 10, 64)
			got[id] = true
			if result.Text == "" {
				t.Errorf("empty text for %d", id)
			}
		}
		for _, id := range wantIDs {
			if !got[id] {
				t.Errorf("%s term %q missing id %d: %s", field, term, id, recorder.Body.String())
			}
		}
	}

	check("Author", "Ali", alice.ID)
	check("Author", "zzz")
	check("Tags", "go", goTag.ID)
	check("Tags", "rust", rustTag.ID)

	invalid := do(handler, http.MethodGet, "/admin/autocomplete/?app=admin&model=autopost&field=Title&term=x", cookie, nil)
	if invalid.Code != http.StatusBadRequest {
		t.Fatalf("invalid field = %d", invalid.Code)
	}
	unknown := do(handler, http.MethodGet, "/admin/autocomplete/?app=admin&model=nope&field=Author&term=x", cookie, nil)
	if unknown.Code != http.StatusNotFound {
		t.Fatalf("unknown model = %d", unknown.Code)
	}
}

func TestAutocompleteWidgetAndSaving(t *testing.T) {
	handler, cookie, ctx := newAdmin(t)
	alice := &autoAuthor{Name: "Alice"}
	if err := orm.Create(ctx, alice); err != nil {
		t.Fatal(err)
	}
	tag := &autoTag{Name: "golang"}
	if err := orm.Create(ctx, tag); err != nil {
		t.Fatal(err)
	}

	add := do(handler, http.MethodGet, "/admin/admin/autopost/add/", cookie, nil)
	body := add.Body.String()
	for _, want := range []string{
		`class="autocomplete"`,
		`data-multiple="0"`,
		`data-multiple="1"`,
		`field=Author`,
		`field=Tags`,
		`role="combobox"`,
		`aria-autocomplete="list"`,
		`role="listbox"`,
		`role="status"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("add widget missing %q", want)
		}
	}
	if strings.Contains(body, `<select id="id_Author"`) {
		t.Error("autocomplete FK rendered as a plain select")
	}

	saved := do(handler, http.MethodPost, "/admin/admin/autopost/add/", cookie, url.Values{
		"Title":  {"Widget"},
		"Author": {strconv.FormatInt(alice.ID, 10)},
		"Tags":   {strconv.FormatInt(tag.ID, 10)},
	})
	if saved.Code != http.StatusFound {
		t.Fatalf("save = %d: %s", saved.Code, saved.Body.String())
	}
	post, err := orm.Objects[autoPost]().Filter("Title", "Widget").First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if post.Author.ID != alice.ID {
		t.Fatalf("author = %d", post.Author.ID)
	}
	tags, err := post.Tags.All(ctx)
	if err != nil || len(tags) != 1 || tags[0].ID != tag.ID {
		t.Fatalf("tags = %+v, %v", tags, err)
	}

	change := do(handler, http.MethodGet, "/admin/admin/autopost/"+strconv.FormatInt(post.ID, 10)+"/change/", cookie, nil)
	body = change.Body.String()
	if !strings.Contains(body, `<span>Alice</span><input type="hidden" name="Author" value="`+strconv.FormatInt(alice.ID, 10)+`">`) {
		t.Error("selected FK label or hidden id missing")
	}
	if !strings.Contains(body, `aria-label="Remove Alice"`) {
		t.Error("autocomplete remove button is missing its accessible label")
	}
	if !strings.Contains(body, `<span>golang</span><input type="hidden" name="Tags" value="`+strconv.FormatInt(tag.ID, 10)+`">`) {
		t.Error("selected M2M label or hidden id missing")
	}
}

type invalidAutoItem struct {
	orm.Model
	Title string `foundry:"CharField,max_length=10"`
}

func (invalidAutoItem) Meta() orm.Meta { return orm.Meta{TableName: "invalid_auto_items"} }

func init() { _ = orm.TryRegister[invalidAutoItem]() }

func TestAutocompleteValidation(t *testing.T) {
	cases := []struct {
		options Options
		want    string
	}{
		{Options{AutocompleteFields: []string{"Missing"}}, "unknown field"},
		{Options{AutocompleteFields: []string{"Title"}}, "is not a relation"},
	}
	for _, test := range cases {
		err := Register[invalidAutoItem](test.options)
		if err == nil || !strings.Contains(err.Error(), test.want) {
			t.Errorf("Register(%+v) error = %v, want %q", test.options, err, test.want)
		}
	}
}
