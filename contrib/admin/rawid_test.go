package admin

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3/orm"
)

type rawAuthor struct {
	orm.Model
	Name string `foundry:"CharField,max_length=100"`
}

func (rawAuthor) Meta() orm.Meta { return orm.Meta{TableName: "raw_authors", Ordering: []string{"id"}} }

type rawPost struct {
	orm.Model
	Title  string            `foundry:"CharField,max_length=100"`
	Author orm.FK[rawAuthor] `foundry:"ForeignKey,on_delete=CASCADE"`
}

func (rawPost) Meta() orm.Meta { return orm.Meta{TableName: "raw_posts", Ordering: []string{"id"}} }

func init() {
	_ = orm.TryRegister[rawAuthor]()
	_ = orm.TryRegister[rawPost]()
	if err := Register[rawAuthor](Options{VerboseName: "Raw authors", ListDisplay: []string{"Name"}}); err != nil {
		panic(err)
	}
	if err := Register[rawPost](Options{
		VerboseName: "Raw posts",
		ListDisplay: []string{"Title", "Author"},
		RawIdFields: []string{"Author"},
	}); err != nil {
		panic(err)
	}
}

func TestRawIdFieldRendersAndSaves(t *testing.T) {
	handler, cookie, ctx := newAdmin(t)
	author := &rawAuthor{Name: "Alice"}
	if err := orm.Create(ctx, author); err != nil {
		t.Fatal(err)
	}
	add := do(handler, http.MethodGet, "/admin/admin/rawpost/add/", cookie, nil)
	if add.Code != http.StatusOK {
		t.Fatalf("add = %d", add.Code)
	}
	body := add.Body.String()
	if !strings.Contains(body, `type="text" id="id_Author" name="Author" value=""`) {
		t.Fatalf("raw id input missing: %q", body)
	}
	if strings.Contains(body, `<select id="id_Author" name="Author">`) {
		t.Error("raw id field still rendered as a select")
	}

	saved := do(handler, http.MethodPost, "/admin/admin/rawpost/add/", cookie, url.Values{
		"Title": {"Raw"}, "Author": {strconv.FormatInt(author.ID, 10)},
	})
	if saved.Code != http.StatusFound {
		t.Fatalf("save = %d: %s", saved.Code, saved.Body.String())
	}
	post, err := orm.Objects[rawPost]().Filter("Title", "Raw").First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if post.Author.ID != author.ID {
		t.Fatalf("author = %d", post.Author.ID)
	}

	invalid := do(handler, http.MethodPost, "/admin/admin/rawpost/add/", cookie, url.Values{
		"Title": {"Broken"}, "Author": {"99999"},
	})
	if invalid.Code != http.StatusOK || !strings.Contains(invalid.Body.String(), "errorlist") {
		t.Fatalf("invalid raw id = %d %q", invalid.Code, invalid.Body.String())
	}
	count, err := orm.Objects[rawPost]().Filter("Title", "Broken").Count(ctx)
	if err != nil || count != 0 {
		t.Fatalf("invalid post saved: %d, %v", count, err)
	}
}

type invalidRawItem struct {
	orm.Model
	Title string `foundry:"CharField,max_length=10"`
}

func (invalidRawItem) Meta() orm.Meta { return orm.Meta{TableName: "invalid_raw_items"} }

func init() { _ = orm.TryRegister[invalidRawItem]() }

func TestRawIdFieldValidation(t *testing.T) {
	cases := []struct {
		options Options
		want    string
	}{
		{Options{RawIdFields: []string{"Missing"}}, "unknown field"},
		{Options{RawIdFields: []string{"Title"}}, "is not a relation"},
	}
	for _, test := range cases {
		err := Register[invalidRawItem](test.options)
		if err == nil || !strings.Contains(err.Error(), test.want) {
			t.Errorf("Register(%+v) error = %v, want %q", test.options, err, test.want)
		}
	}
}
