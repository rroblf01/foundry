package admin

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3/orm"
)

type adminTag struct {
	orm.Model
	Name string `foundry:"CharField,max_length=100"`
}

func (adminTag) Meta() orm.Meta { return orm.Meta{TableName: "admin_tags"} }

type adminPost struct {
	orm.Model
	Title string            `foundry:"CharField,max_length=100"`
	Tags  orm.M2M[adminTag] `foundry:"ManyToMany"`
}

func (adminPost) Meta() orm.Meta { return orm.Meta{TableName: "admin_posts"} }

func init() {
	_ = orm.TryRegister[adminTag]()
	_ = orm.TryRegister[adminPost]()
	_ = Register[adminPost](Options{VerboseName: "Posts", ListDisplay: []string{"Title"}})
	_ = Register[adminTag](Options{VerboseName: "Tags", ListDisplay: []string{"Name"}})
}

func TestAdminEditPreservesInitialM2M(t *testing.T) {
	handler, cookie, ctx := newAdmin(t)
	tag := &adminTag{Name: "go"}
	if err := orm.Create(ctx, tag); err != nil {
		t.Fatal(err)
	}
	post := &adminPost{Title: "Initial"}
	if err := orm.Create(ctx, post); err != nil {
		t.Fatal(err)
	}
	if err := post.Tags.Add(ctx, tag); err != nil {
		t.Fatal(err)
	}
	schema, _ := orm.SchemaFor[adminPost]()
	changeURL := "/admin/" + schema.AppLabel + "/" + strings.ToLower(schema.Name) + "/" + strconv.FormatInt(post.ID, 10) + "/change/"
	page := do(handler, http.MethodGet, changeURL, cookie, nil)
	if page.Code != http.StatusOK {
		t.Fatalf("GET change = %d", page.Code)
	}
	selected := `value="` + strconv.FormatInt(tag.ID, 10) + `" selected`
	if !strings.Contains(page.Body.String(), selected) {
		t.Fatalf("M2M initial value not selected:\n%s", page.Body.String())
	}
	form := url.Values{
		"Title": {"Updated"},
		"Tags":  {strconv.FormatInt(tag.ID, 10)},
	}
	response := do(handler, http.MethodPost, changeURL, cookie, form)
	if response.Code != http.StatusFound {
		t.Fatalf("POST change = %d: %s", response.Code, response.Body.String())
	}
	reloaded, err := orm.Objects[adminPost]().Get(ctx, "ID", post.ID)
	if err != nil || reloaded.Title != "Updated" {
		t.Fatalf("reloaded = %+v, %v", reloaded, err)
	}
	tags, err := reloaded.Tags.All(ctx)
	if err != nil || len(tags) != 1 || tags[0].ID != tag.ID {
		t.Fatalf("tags after edit = %+v, %v", tags, err)
	}
}
