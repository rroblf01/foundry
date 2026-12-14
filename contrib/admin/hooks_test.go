package admin

import (
	"context"
	"testing"

	"github.com/rroblf01/foundry/v2/orm"
)

func TestTypedQuerysetHooks(t *testing.T) {
	_, _, ctx := newAdmin(t)
	active := createItem(t, ctx, "Visible", true)
	createItem(t, ctx, "Hidden", false)

	filtered := NewSite("Filtered")
	if err := RegisterWith[adminItem](filtered, Options{
		ListDisplay: []string{"Name"},
	}, TypedHooks[adminItem]{
		GetQueryset: func(_ context.Context, qs *orm.QuerySet[adminItem]) *orm.QuerySet[adminItem] {
			return qs.Filter("Name", "Visible")
		},
	}); err != nil {
		t.Fatal(err)
	}
	admin, _ := filtered.Lookup("admin", "adminitem")
	rows, total, err := admin.listRows(ctx, listQuery{Limit: 10, Columns: []string{"Name"}})
	if err != nil {
		t.Fatal(err)
	}
	if total != 1 || len(rows) != 1 || rows[0]["Name"] != "Visible" {
		t.Fatalf("filtered rows = %v, total = %d (active id %d)", rows, total, active.ID)
	}

	searched := NewSite("Searched")
	if err := RegisterWith[adminItem](searched, Options{
		ListDisplay:  []string{"Name"},
		SearchFields: []string{"Name"},
	}, TypedHooks[adminItem]{
		GetSearchResults: func(_ context.Context, qs *orm.QuerySet[adminItem], term string) *orm.QuerySet[adminItem] {
			return qs.Filter("Name", term)
		},
	}); err != nil {
		t.Fatal(err)
	}
	admin, _ = searched.Lookup("admin", "adminitem")
	rows, total, err = admin.listRows(ctx, listQuery{Search: "Hidden", Limit: 10, Columns: []string{"Name"}})
	if err != nil {
		t.Fatal(err)
	}
	if total != 1 || len(rows) != 1 || rows[0]["Name"] != "Hidden" {
		t.Fatalf("searched rows = %v, total = %d", rows, total)
	}
}
