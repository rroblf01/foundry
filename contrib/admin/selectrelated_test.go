package admin

import (
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3/orm"
)

type relatedAuthor struct {
	orm.Model
	Name  string `foundry:"CharField,max_length=100"`
	Email string `foundry:"EmailField"`
}

func (relatedAuthor) Meta() orm.Meta {
	return orm.Meta{TableName: "related_authors", Ordering: []string{"id"}}
}

type relatedPost struct {
	orm.Model
	Title  string                `foundry:"CharField,max_length=100"`
	Author orm.FK[relatedAuthor] `foundry:"ForeignKey,on_delete=CASCADE"`
}

func (relatedPost) Meta() orm.Meta {
	return orm.Meta{TableName: "related_posts", Ordering: []string{"id"}}
}

func init() {
	_ = orm.TryRegister[relatedAuthor]()
	_ = orm.TryRegister[relatedPost]()
	if err := Register[relatedAuthor](Options{
		VerboseName: "Authors",
		ListDisplay: []string{"Name", "Email"},
	}); err != nil {
		panic(err)
	}
	if err := Register[relatedPost](Options{
		VerboseName:       "Related posts",
		ListDisplay:       []string{"Title", "Author"},
		ListSelectRelated: []string{"Author"},
	}); err != nil {
		panic(err)
	}
}

func TestListSelectRelatedDisplaysLabels(t *testing.T) {
	handler, cookie, ctx := newAdmin(t)
	alice := &relatedAuthor{Name: "Alice", Email: "alice@example.com"}
	bob := &relatedAuthor{Name: "Bob", Email: "bob@example.com"}
	for _, author := range []*relatedAuthor{alice, bob} {
		if err := orm.Create(ctx, author); err != nil {
			t.Fatal(err)
		}
	}
	posts := []*relatedPost{
		{Title: "First", Author: orm.FK[relatedAuthor]{Value: alice, ID: alice.ID}},
		{Title: "Second", Author: orm.FK[relatedAuthor]{Value: bob, ID: bob.ID}},
	}
	for _, post := range posts {
		if err := orm.Create(ctx, post); err != nil {
			t.Fatal(err)
		}
	}
	list := do(handler, http.MethodGet, "/admin/admin/relatedpost/", cookie, nil)
	if list.Code != http.StatusOK {
		t.Fatalf("list status = %d", list.Code)
	}
	body := list.Body.String()
	if !strings.Contains(body, "<td>Alice</td>") || !strings.Contains(body, "<td>Bob</td>") {
		t.Fatalf("related labels missing: %q", body)
	}
	if strings.Contains(body, "<td>"+strconv.FormatInt(alice.ID, 10)+"</td>") {
		t.Error("raw author id was rendered")
	}
}

type invalidRelatedItem struct {
	orm.Model
	Title string `foundry:"CharField,max_length=10"`
}

func (invalidRelatedItem) Meta() orm.Meta { return orm.Meta{TableName: "invalid_related_items"} }

func init() { _ = orm.TryRegister[invalidRelatedItem]() }

func TestListSelectRelatedValidation(t *testing.T) {
	cases := []struct {
		options Options
		want    string
	}{
		{Options{ListSelectRelated: []string{"Missing"}}, "unknown field"},
		{Options{ListSelectRelated: []string{"Title"}}, "is not a relation"},
	}
	for _, test := range cases {
		err := Register[invalidRelatedItem](test.options)
		if err == nil || !strings.Contains(err.Error(), test.want) {
			t.Errorf("Register(%+v) error = %v, want %q", test.options, err, test.want)
		}
	}
}
