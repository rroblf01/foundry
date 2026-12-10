package admin

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/orm"
)

func TestAdminHistory(t *testing.T) {
	handler, cookie, ctx := newAdmin(t)
	schema, err := orm.SchemaFor[adminItem]()
	if err != nil {
		t.Fatal(err)
	}
	base := "/admin/" + schema.AppLabel + "/" + strings.ToLower(schema.Name) + "/"

	add := do(handler, http.MethodPost, base+"add/", cookie, url.Values{
		"Name": {"History item"}, "Active": {"on"},
	})
	if add.Code != http.StatusFound {
		t.Fatalf("add = %d: %s", add.Code, add.Body.String())
	}
	item, err := orm.Objects[adminItem]().Filter("Name", "History item").First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	entries, err := orm.Objects[LogEntry]().Filter("ObjectID", item.ID).OrderBy("ID").All(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Action != "add" || entries[0].Actor != "root" || entries[0].ModelName != schema.Name {
		t.Fatalf("add log = %+v", entries)
	}
	if entries[0].ObjectRepr == "" || entries[0].ActionTime.IsZero() {
		t.Fatalf("incomplete add log = %+v", entries[0])
	}

	changeURL := base + strconv.FormatInt(item.ID, 10) + "/change/"
	change := do(handler, http.MethodPost, changeURL, cookie, url.Values{
		"Name": {"History item changed"}, "Active": {"on"},
	})
	if change.Code != http.StatusFound {
		t.Fatalf("change = %d: %s", change.Code, change.Body.String())
	}
	entries, err = orm.Objects[LogEntry]().Filter("ObjectID", item.ID).OrderBy("ID").All(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 || entries[1].Action != "change" || !strings.Contains(entries[1].ChangeMessage, "Name") {
		t.Fatalf("change log = %+v", entries)
	}

	history := do(handler, http.MethodGet, base+strconv.FormatInt(item.ID, 10)+"/history/", cookie, nil)
	if history.Code != http.StatusOK {
		t.Fatalf("history = %d", history.Code)
	}
	body := history.Body.String()
	for _, want := range []string{"History item changed", "root", "add", "change", "Changed Name"} {
		if !strings.Contains(body, want) {
			t.Errorf("history missing %q:\n%s", want, body)
		}
	}

	deleteURL := base + strconv.FormatInt(item.ID, 10) + "/delete/"
	deleted := do(handler, http.MethodPost, deleteURL, cookie, url.Values{})
	if deleted.Code != http.StatusFound {
		t.Fatalf("delete = %d: %s", deleted.Code, deleted.Body.String())
	}
	if count, err := orm.Objects[adminItem]().Filter("ID", item.ID).Count(ctx); err != nil || count != 0 {
		t.Fatalf("item not deleted: %d, %v", count, err)
	}
	entries, err = orm.Objects[LogEntry]().Filter("ObjectID", item.ID).OrderBy("ID").All(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 3 || entries[2].Action != "delete" {
		t.Fatalf("delete log = %+v", entries)
	}
}

func TestHistoryLink(t *testing.T) {
	handler, cookie, ctx := newAdmin(t)
	item := createItem(t, ctx, "Linked", true)
	schema, _ := orm.SchemaFor[adminItem]()
	page := do(handler, http.MethodGet, "/admin/"+schema.AppLabel+"/"+strings.ToLower(schema.Name)+"/"+strconv.FormatInt(item.ID, 10)+"/change/", cookie, nil)
	if page.Code != http.StatusOK || !strings.Contains(page.Body.String(), "/history/") {
		t.Fatalf("change page has no history link: %d", page.Code)
	}
}
