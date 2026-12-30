package admin

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3/errs"
	"github.com/rroblf01/foundry/v3/orm"
)

func TestModelAdminHooks(t *testing.T) {
	handler, cookie, ctx := newAdmin(t)
	var deleted []int64
	site := NewSite("Hooks")
	site.BasePath = "/hooks/"
	site.Namespace = "hooks"
	err := RegisterWith(site, Options{
		ListDisplay: []string{"Name", "Shout"},
		ListFilter:  []string{"Active"},
	}, TypedHooks[adminItem]{
		Columns: map[string]func(context.Context, *adminItem) string{
			"Shout": func(_ context.Context, item *adminItem) string { return strings.ToUpper(item.Name) + "!" },
		},
		BeforeSave: func(ctx context.Context, item *adminItem, change bool) error {
			if item.Name == "veto" {
				return errs.NewValidationError("not that name")
			}
			if !change {
				item.Name += " by " + RequestUser(ctx).Username
			}
			return nil
		},
		BeforeDelete: func(_ context.Context, ids []int64) error {
			deleted = append(deleted, ids...)
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	handler, cookie = customAdminHandler(t, site, ctx)
	base := "/hooks/admin/adminitem/"

	vetoed := do(handler, http.MethodPost, base+"add/", cookie, url.Values{"Name": {"veto"}})
	if vetoed.Code != http.StatusOK || !strings.Contains(vetoed.Body.String(), "not that name") {
		t.Fatalf("veto = %d: %s", vetoed.Code, vetoed.Body.String())
	}
	filters := "?" + url.Values{"_changelist_filters": {"Active=1"}}.Encode()
	saved := do(handler, http.MethodPost, base+"add/"+filters, cookie, url.Values{"Name": {"memo"}, "Active": {"on"}})
	if saved.Code != http.StatusFound || saved.Header().Get("Location") != base+"?Active=1" {
		t.Fatalf("add = %d %q", saved.Code, saved.Header().Get("Location"))
	}
	item, err := orm.Objects[adminItem]().Filter("Name", "memo by root").First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	id := strconv.FormatInt(item.ID, 10)
	list := do(handler, http.MethodGet, base+"?Active=1", cookie, nil).Body.String()
	for _, want := range []string{"MEMO BY ROOT!", base + id + "/change/?_changelist_filters=Active%3D1"} {
		if !strings.Contains(list, want) {
			t.Errorf("changelist misses %q", want)
		}
	}
	removed := do(handler, http.MethodPost, base+id+"/delete/"+filters, cookie, url.Values{})
	if removed.Code != http.StatusFound || removed.Header().Get("Location") != base+"?Active=1" {
		t.Fatalf("delete = %d %q", removed.Code, removed.Header().Get("Location"))
	}
	if len(deleted) != 1 || deleted[0] != item.ID {
		t.Fatalf("BeforeDelete ids = %v", deleted)
	}
}
