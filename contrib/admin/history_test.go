package admin

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3/contrib/auth"
	"github.com/rroblf01/foundry/v3/orm"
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

func TestBulkActionHistory(t *testing.T) {
	handler, cookie, ctx := newAdmin(t)
	first := createItem(t, ctx, "Bulk one", true)
	second := createItem(t, ctx, "Bulk two", true)
	schema, _ := orm.SchemaFor[adminItem]()
	base := "/admin/" + schema.AppLabel + "/" + strings.ToLower(schema.Name) + "/"
	response := do(handler, http.MethodPost, base, cookie, url.Values{
		"action":    {"delete_selected"},
		"confirm":   {"yes"},
		"_selected": {strconv.FormatInt(first.ID, 10), strconv.FormatInt(second.ID, 10)},
	})
	if response.Code != http.StatusFound {
		t.Fatalf("bulk action = %d: %s", response.Code, response.Body.String())
	}
	if count, err := orm.Objects[adminItem]().Count(ctx); err != nil || count != 0 {
		t.Fatalf("items after bulk delete = %d, %v", count, err)
	}
	entries, err := orm.Objects[LogEntry]().OrderBy("ID").All(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 {
		t.Fatalf("bulk logs = %+v", entries)
	}
	for _, entry := range entries {
		if entry.Action != "delete" || entry.Actor != "root" {
			t.Errorf("entry = %+v", entry)
		}
		if !strings.Contains(entry.ChangeMessage, "Delete selected") ||
			!strings.Contains(entry.ChangeMessage, "selected IDs") {
			t.Errorf("message = %q", entry.ChangeMessage)
		}
	}
}

func TestBulkActionHistoryRollsBack(t *testing.T) {
	handler, cookie, ctx := newAdmin(t)
	first := createItem(t, ctx, "Rollback one", true)
	second := createItem(t, ctx, "Rollback two", true)
	connection, err := orm.Connection(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := connection.Exec(ctx, "DROP TABLE admin_log_entry"); err != nil {
		t.Fatal(err)
	}
	schema, _ := orm.SchemaFor[adminItem]()
	base := "/admin/" + schema.AppLabel + "/" + strings.ToLower(schema.Name) + "/"
	response := do(handler, http.MethodPost, base, cookie, url.Values{
		"action":    {"delete_selected"},
		"confirm":   {"yes"},
		"_selected": {strconv.FormatInt(first.ID, 10), strconv.FormatInt(second.ID, 10)},
	})
	if response.Code != http.StatusInternalServerError {
		t.Fatalf("expected a server error, got %d", response.Code)
	}
	if count, err := orm.Objects[adminItem]().Count(ctx); err != nil || count != 2 {
		t.Fatalf("bulk action was not rolled back: %d, %v", count, err)
	}
}

func TestHistoryDiffValues(t *testing.T) {
	handler, cookie, ctx := newAdmin(t)
	schema, err := orm.SchemaFor[adminItem]()
	if err != nil {
		t.Fatal(err)
	}
	base := "/admin/" + schema.AppLabel + "/" + strings.ToLower(schema.Name) + "/"
	add := do(handler, http.MethodPost, base+"add/", cookie, url.Values{"Name": {"Alpha"}, "Active": {"on"}})
	if add.Code != http.StatusFound {
		t.Fatalf("add = %d", add.Code)
	}
	item, err := orm.Objects[adminItem]().Filter("Name", "Alpha").First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	change := do(handler, http.MethodPost, base+strconv.FormatInt(item.ID, 10)+"/change/", cookie,
		url.Values{"Name": {"Beta"}, "Active": {"on"}})
	if change.Code != http.StatusFound {
		t.Fatalf("change = %d", change.Code)
	}
	entries, err := orm.Objects[LogEntry]().Filter("ObjectID", item.ID).OrderBy("-ID").All(ctx)
	if err != nil || len(entries) == 0 {
		t.Fatalf("entries = %+v, %v", entries, err)
	}
	message := entries[0].ChangeMessage
	if !strings.Contains(message, `Name (Alpha -> Beta)`) {
		t.Fatalf("diff = %q", message)
	}
}

func TestAdminGlobalHistory(t *testing.T) {
	handler, cookie, ctx := newAdmin(t)
	item := createItem(t, ctx, "History item", true)
	user, err := orm.Objects[auth.User]().Filter("Username", "root").First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	admin, ok := Lookup("admin", "adminitem")
	if !ok {
		t.Fatal("admin model missing")
	}
	if err := recordLog(ctx, user, admin, "add", item.ID, "History item", ""); err != nil {
		t.Fatal(err)
	}
	page := do(handler, http.MethodGet, "/admin/history/", cookie, nil)
	if page.Code != http.StatusOK {
		t.Fatalf("history = %d", page.Code)
	}
	if !strings.Contains(page.Body.String(), "History item") || !strings.Contains(page.Body.String(), "Filter") {
		t.Fatalf("history body = %s", page.Body.String())
	}
	filtered := do(handler, http.MethodGet, "/admin/history/?action=delete&q=History", cookie, nil)
	if filtered.Code != http.StatusOK || !strings.Contains(filtered.Body.String(), "No history entries.") {
		t.Fatalf("filtered history = %d: %s", filtered.Code, filtered.Body.String())
	}
}
