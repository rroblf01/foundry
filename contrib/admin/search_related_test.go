package admin

import (
	"net/http"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3/orm"
)

func TestSearchThroughRelations(t *testing.T) {
	handler, cookie, ctx := newAdmin(t)
	tags := []*adminTag{{Name: "golang"}, {Name: "gopher"}}
	for _, tag := range tags {
		if err := orm.Create(ctx, tag); err != nil {
			t.Fatal(err)
		}
	}
	post := &adminPost{Title: "Tagged post"}
	other := &adminPost{Title: "Other post"}
	for _, item := range []*adminPost{post, other} {
		if err := orm.Create(ctx, item); err != nil {
			t.Fatal(err)
		}
	}
	for _, tag := range tags {
		if err := post.Tags.Add(ctx, tag); err != nil {
			t.Fatal(err)
		}
	}
	item := createItem(t, ctx, "Related item", true)
	note := &adminNote{Body: "a note"}
	if err := note.Item.Set(item); err != nil {
		t.Fatal(err)
	}
	if err := orm.Create(ctx, note); err != nil {
		t.Fatal(err)
	}

	for _, test := range []struct {
		search       []string
		model        string
		term         string
		want, absent string
	}{
		{[]string{"Tags__Name"}, "adminpost", "go", "Tagged post", "Other post"},
		{[]string{"^Item__Name"}, "adminnote", "relat", "a note", ""},
		{[]string{"=Item__Name"}, "adminnote", "nothing", "0 object(s)", "a note"},
	} {
		admin, _ := Lookup("admin", test.model)
		previous := admin.Options.SearchFields
		admin.Options.SearchFields = test.search
		body := do(handler, http.MethodGet, "/admin/admin/"+test.model+"/?q="+test.term, cookie, nil).Body.String()
		admin.Options.SearchFields = previous
		if !strings.Contains(body, test.want) || test.absent != "" && strings.Contains(body, test.absent) {
			t.Errorf("search %v: %s", test.search, body)
		}
		// Matching two tags must not list the post twice.
		if test.model == "adminpost" && !strings.Contains(body, "1 object(s)") {
			t.Errorf("duplicated rows: %s", body)
		}
	}

	site := NewSite("paths")
	for path, valid := range map[string]bool{"Item__Name": true, "Item__Missing": false, "Body__Name": false, "Item__icontains": false} {
		err := RegisterOn[adminNote](site, Options{SearchFields: []string{path}})
		if (err == nil) != valid {
			t.Errorf("%s: %v", path, err)
		}
		if err == nil {
			schema, _ := orm.SchemaFor[adminNote]()
			site.Unregister(schema.AppLabel, "adminnote")
		}
	}
}
