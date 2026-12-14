package admin

import (
	"context"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3/orm"
)

type adminFilterItem struct {
	orm.Model
	Name   string `foundry:"CharField,max_length=100"`
	Active bool   `foundry:"BooleanField,default=true"`
	Status string `foundry:"CharField,max_length=20,choices=draft:Draft|published:Published"`
}

func (adminFilterItem) Meta() orm.Meta { return orm.Meta{TableName: "admin_filter_items"} }

func init() { _ = orm.TryRegister[adminFilterItem]() }

func TestFilterChoices(t *testing.T) {
	site := NewSite("Filters")
	if err := RegisterOn[adminFilterItem](site, Options{
		ListDisplay: []string{"Name", "Active", "Status"},
		ListFilter:  []string{"Active", "Status", "Name"},
	}); err != nil {
		t.Fatal(err)
	}
	admin, ok := site.Lookup("admin", "adminfilteritem")
	if !ok {
		t.Fatal("model not registered")
	}
	boolean := admin.filterChoices(context.Background(), "Active")
	if len(boolean) != 3 || boolean[0].Label != "All" || boolean[1].Value != "true" || boolean[2].Value != "false" {
		t.Fatalf("boolean choices = %+v", boolean)
	}
	choices := admin.filterChoices(context.Background(), "Status")
	if len(choices) != 3 || choices[1].Value != "draft" || choices[2].Label != "Published" {
		t.Fatalf("choice filters = %+v", choices)
	}
	if text := admin.renderFilter(context.Background(), "Active", "true"); !strings.Contains(text, `<select class="filter-select" data-auto-submit="1" name="Active" aria-label="Active">`) ||
		!strings.Contains(text, `value="true" selected`) {
		t.Fatalf("boolean filter = %s", text)
	}
	if text := admin.renderFilter(context.Background(), "Name", ""); !strings.Contains(text, `<input type="text" class="filter-text" name="Name" aria-label="Name"`) {
		t.Fatalf("text filter = %s", text)
	}
}
