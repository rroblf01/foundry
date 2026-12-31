package admin

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3/orm"
)

func TestAddFormInitialValues(t *testing.T) {
	handler, cookie, ctx := newAdmin(t)
	first, second := &adminTag{Name: "first"}, &adminTag{Name: "second"}
	for _, tag := range []*adminTag{first, second} {
		if err := orm.Create(ctx, tag); err != nil {
			t.Fatal(err)
		}
	}
	admin, _ := Lookup("admin", "adminpost")
	admin.Options.GetInitial = func(context.Context) map[string]any { return map[string]any{"Title": "from hook"} }
	defer func() { admin.Options.GetInitial = nil }()

	body := do(handler, http.MethodGet, "/admin/admin/adminpost/add/", cookie, nil).Body.String()
	if !strings.Contains(body, `value="from hook"`) {
		t.Fatalf("GetInitial ignored: %s", body)
	}
	ids := strconv.FormatInt(first.ID, 10) + "," + strconv.FormatInt(second.ID, 10)
	body = do(handler, http.MethodGet, "/admin/admin/adminpost/add/?Title=from+query&Tags="+ids, cookie, nil).Body.String()
	if !strings.Contains(body, `value="from query"`) || strings.Count(body, " selected>") != 2 {
		t.Fatalf("query values ignored: %s", body)
	}
}
