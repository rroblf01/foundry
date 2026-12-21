package admin

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3/contrib/auth"
	"github.com/rroblf01/foundry/v3/orm"
)

func modelAdminForTest(t *testing.T, model string) *ModelAdmin {
	t.Helper()
	admin, ok := DefaultSite.Lookup("admin", strings.ToLower(model))
	if !ok {
		t.Fatalf("admin for %s not registered", model)
	}
	return admin
}

func TestActionDryRun(t *testing.T) {
	handler, cookie, ctx := newAdmin(t)
	item := createItem(t, ctx, "Dry", true)
	admin := modelAdminForTest(t, "adminItem")
	original := append([]Action(nil), admin.Options.Actions...)
	defer func() { admin.Options.Actions = original }()
	runs := 0
	previews := 0
	admin.Options.Actions = append(admin.Options.Actions, Action{
		Name:                 "dryrun",
		Label:                "Dry run action",
		RequiresConfirmation: true,
		Preview: func(_ context.Context, ids []int64) (string, error) {
			previews++
			return "would affect " + strconv.Itoa(len(ids)) + " object(s)", nil
		},
		Run: func(context.Context, []int64) error {
			runs++
			return nil
		},
	})
	form := url.Values{
		"action":    {"dryrun"},
		"_selected": {strconv.FormatInt(item.ID, 10)},
		"_dryrun":   {"yes"},
	}
	response := do(handler, http.MethodPost, "/admin/admin/adminitem/", cookie, form)
	if response.Code != http.StatusOK {
		t.Fatalf("dry run status = %d: %s", response.Code, response.Body.String())
	}
	if !strings.Contains(response.Body.String(), "would affect 1 object(s)") ||
		!strings.Contains(response.Body.String(), "No changes were made") {
		t.Fatalf("dry run page:\n%s", response.Body.String())
	}
	if runs != 0 || previews != 1 {
		t.Fatalf("runs=%d previews=%d", runs, previews)
	}
	entryCount, err := orm.Objects[LogEntry]().Count(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if entryCount != 0 {
		t.Fatalf("dry run wrote %d history entries", entryCount)
	}

	delete(form, "_dryrun")
	form.Set("confirm", "yes")
	response = do(handler, http.MethodPost, "/admin/admin/adminitem/", cookie, form)
	if response.Code != http.StatusFound || runs != 1 {
		t.Fatalf("real run status=%d runs=%d", response.Code, runs)
	}
}

func TestHistoryRevertChangeAddDelete(t *testing.T) {
	handler, cookie, ctx := newAdmin(t)
	user, err := (auth.UserManager{}).GetByUsername(ctx, "root")
	if err != nil {
		t.Fatal(err)
	}
	admin := modelAdminForTest(t, "adminItem")

	item := createItem(t, ctx, "Before", true)
	before, err := admin.rowValues(ctx, item.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := orm.Objects[adminItem]().Filter("ID", item.ID).Update(ctx, "Name", "After"); err != nil {
		t.Fatal(err)
	}
	if err := admin.logChange(ctx, user, item.ID, objectRepr(admin, item.ID), "changed", before); err != nil {
		t.Fatal(err)
	}
	entry, err := orm.Objects[LogEntry]().Filter("ObjectID", item.ID).OrderBy("-ID").First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	path := "/admin/" + admin.AppLabel + "/" + strings.ToLower(admin.Name) + "/" +
		strconv.FormatInt(item.ID, 10) + "/history/" + strconv.FormatInt(entry.ID, 10) + "/revert/"
	response := do(handler, http.MethodPost, path, cookie, url.Values{})
	if response.Code != http.StatusFound {
		t.Fatalf("revert change status = %d: %s", response.Code, response.Body.String())
	}
	reloaded, err := orm.Objects[adminItem]().Get(ctx, "ID", item.ID)
	if err != nil || reloaded.Name != "Before" {
		t.Fatalf("reverted change = %+v, %v", reloaded, err)
	}

	added := createItem(t, ctx, "Added", true)
	snapshot, err := admin.rowValues(ctx, added.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := admin.logAddition(ctx, user, added.ID, objectRepr(admin, added.ID), snapshot); err != nil {
		t.Fatal(err)
	}
	entry, err = orm.Objects[LogEntry]().Filter("ObjectID", added.ID).Filter("Action", "add").OrderBy("-ID").First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	path = "/admin/" + admin.AppLabel + "/" + strings.ToLower(admin.Name) + "/" +
		strconv.FormatInt(added.ID, 10) + "/history/" + strconv.FormatInt(entry.ID, 10) + "/revert/"
	response = do(handler, http.MethodPost, path, cookie, url.Values{})
	if response.Code != http.StatusFound {
		t.Fatalf("revert add status = %d: %s", response.Code, response.Body.String())
	}
	if _, err := orm.Objects[adminItem]().Get(ctx, "ID", added.ID); err == nil {
		t.Fatal("revert add did not delete the object")
	}
	if deletedHistory := do(handler, http.MethodGet, response.Header().Get("Location"), cookie, nil); deletedHistory.Code != http.StatusOK {
		t.Fatalf("history after revert add = %d", deletedHistory.Code)
	}

	deleted := createItem(t, ctx, "Deleted", true)
	snapshot, err = admin.rowValues(ctx, deleted.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := orm.Objects[adminItem]().Filter("ID", deleted.ID).Delete(ctx); err != nil {
		t.Fatal(err)
	}
	if err := admin.logDeletion(ctx, user, deleted.ID, objectRepr(admin, deleted.ID), snapshot); err != nil {
		t.Fatal(err)
	}
	entry, err = orm.Objects[LogEntry]().Filter("ObjectID", deleted.ID).Filter("Action", "delete").OrderBy("-ID").First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	historyPath := "/admin/" + admin.AppLabel + "/" + strings.ToLower(admin.Name) + "/" +
		strconv.FormatInt(deleted.ID, 10) + "/history/"
	deletedHistory := do(handler, http.MethodGet, historyPath, cookie, nil)
	if deletedHistory.Code != http.StatusOK {
		t.Fatalf("deleted object history = %d: %s", deletedHistory.Code, deletedHistory.Body.String())
	}
	if !strings.Contains(deletedHistory.Body.String(), "Revert") {
		t.Fatal("deleted object history has no Revert button")
	}
	path = historyPath + strconv.FormatInt(entry.ID, 10) + "/revert/"
	response = do(handler, http.MethodPost, path, cookie, url.Values{})
	if response.Code != http.StatusFound {
		t.Fatalf("revert delete status = %d: %s", response.Code, response.Body.String())
	}
	restored, err := orm.Objects[adminItem]().Get(ctx, "ID", deleted.ID)
	if err != nil || restored.Name != "Deleted" || !restored.Active {
		t.Fatalf("restored = %+v, %v", restored, err)
	}
}
