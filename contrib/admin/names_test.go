package admin

import (
	"net/http"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3/orm"
)

func TestVerboseNames(t *testing.T) {
	for _, test := range []struct {
		schema           orm.SchemaModel
		singular, plural string
		wantOne, wantAll string
	}{
		{orm.SchemaModel{Name: "Post"}, "", "", "Post", "Posts"},
		{orm.SchemaModel{Name: "Cat", VerboseName: "category", VerboseNamePlural: "categories"}, "", "", "category", "categories"},
		{orm.SchemaModel{Name: "Post", VerboseName: "post"}, "Entry", "", "Entry", "Entrys"},
		{orm.SchemaModel{Name: "Post"}, "Posts", "", "Posts", "Posts"},
		{orm.SchemaModel{Name: "Post"}, "", "Entries", "Post", "Entries"},
	} {
		one, all := verboseNames(test.schema, test.singular, test.plural)
		if one != test.wantOne || all != test.wantAll {
			t.Errorf("verboseNames(%+v, %q, %q) = %q, %q", test.schema, test.singular, test.plural, one, all)
		}
	}
	if got := lowerFirst("URL"); got != "URL" {
		t.Errorf("lowerFirst(URL) = %q", got)
	}
}

func TestSuccessMessageNamesTheObject(t *testing.T) {
	admin := &ModelAdmin{VerboseName: "Post"}
	if got := admin.successMessage("Hello", "added"); got != "The post “Hello” was added successfully." {
		t.Errorf("message = %q", got)
	}
}

func TestChangelistUsesPluralName(t *testing.T) {
	handler, cookie, _ := newAdmin(t)
	admin, ok := Lookup("admin", "adminitem")
	if !ok {
		t.Fatal("adminItem is not registered")
	}
	body := do(handler, http.MethodGet, "/admin/admin/adminitem/", cookie, nil).Body.String()
	if !strings.Contains(body, capFirst(admin.VerboseNamePlural)) {
		t.Errorf("changelist does not mention %q", admin.VerboseNamePlural)
	}
}
