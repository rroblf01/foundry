package admin

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/rroblf01/foundry/v2/db/sqlite"
	"github.com/rroblf01/foundry/v2/orm"
)

type dynamicItem struct {
	orm.Model
	Name   string `foundry:"CharField,max_length=100"`
	Active bool   `foundry:"BooleanField,default=true"`
}

func (dynamicItem) Meta() orm.Meta { return orm.Meta{TableName: "dynamic_items"} }

func init() { _ = orm.TryRegister[dynamicItem]() }

type dynamicKey struct{}

func dynamicContext() context.Context {
	return context.WithValue(context.Background(), dynamicKey{}, true)
}

func TestDynamicChangelistHooks(t *testing.T) {
	site := NewSite("dynamic")
	err := RegisterOn[dynamicItem](site, Options{
		ListDisplay:    []string{"ID", "Name", "Active"},
		ListFilter:     []string{"Active"},
		SearchFields:   []string{"=Active"},
		Ordering:       []string{"Name"},
		ReadOnlyFields: []string{"Active"},
		GetListDisplay: func(ctx context.Context) []string {
			if ctx.Value(dynamicKey{}) != nil {
				return []string{"ID", "Name"}
			}
			return nil
		},
		GetListFilter: func(ctx context.Context) []string {
			if ctx.Value(dynamicKey{}) != nil {
				return []string{"Name"}
			}
			return nil
		},
		GetSearchFields: func(ctx context.Context) []string {
			if ctx.Value(dynamicKey{}) != nil {
				return []string{"Name"}
			}
			return nil
		},
		GetOrdering: func(ctx context.Context) []string {
			if ctx.Value(dynamicKey{}) != nil {
				return []string{"-Name"}
			}
			return nil
		},
		GetReadonlyFields: func(ctx context.Context) []string {
			if ctx.Value(dynamicKey{}) != nil {
				return []string{"Name"}
			}
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	admin := site.Registered()[0]
	base := context.Background()
	dynamic := dynamicContext()

	if got := admin.ListDisplayFor(base); len(got) != 3 {
		t.Fatalf("static display = %v", got)
	}
	if got := admin.ListDisplayFor(dynamic); len(got) != 2 || got[1] != "Name" {
		t.Fatalf("dynamic display = %v", got)
	}
	if got := admin.ListFilterFor(dynamic); len(got) != 1 || got[0] != "Name" {
		t.Fatalf("dynamic filter = %v", got)
	}
	if got := admin.SearchFieldsFor(dynamic); len(got) != 1 || got[0] != "Name" {
		t.Fatalf("dynamic search = %v", got)
	}
	if got := admin.OrderingFor(dynamic); len(got) != 1 || got[0] != "-Name" {
		t.Fatalf("dynamic ordering = %v", got)
	}
	if got := admin.ReadonlyFieldsFor(dynamic); len(got) != 1 || got[0] != "Name" {
		t.Fatalf("dynamic readonly = %v", got)
	}

	form, err := admin.newFormFor(dynamic, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range form.Fields() {
		if field.Name == "Name" {
			t.Fatal("dynamic read-only field is still editable")
		}
	}
	staticForm, err := admin.newFormFor(base, nil)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, field := range staticForm.Fields() {
		if field.Name == "Name" {
			found = true
		}
	}
	if !found {
		t.Fatal("static form lost the editable Name field")
	}
}

func TestDynamicChangelistSearchAndOrdering(t *testing.T) {
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "dynamic.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	restore := orm.SetDatabase(connection)
	defer restore()
	ctx := context.Background()
	if _, err := connection.Exec(ctx, `CREATE TABLE dynamic_items (id INTEGER PRIMARY KEY, name TEXT NOT NULL, active INTEGER NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	for _, item := range []*dynamicItem{
		{Name: "Alpha", Active: true},
		{Name: "Beta", Active: false},
	} {
		if err := orm.Create(ctx, item); err != nil {
			t.Fatal(err)
		}
	}
	site := NewSite("dynamic-query")
	err = RegisterOn[dynamicItem](site, Options{
		ListDisplay:  []string{"ID", "Name", "Active"},
		SearchFields: []string{"=Name"},
		GetSearchFields: func(ctx context.Context) []string {
			return []string{"Name"}
		},
		GetOrdering: func(ctx context.Context) []string {
			return []string{"-Name"}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	admin := site.Registered()[0]
	rows, _, err := admin.listRowsResult(ctx, listQuery{Search: "Beta", Columns: []string{"ID", "Name"}, Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0]["Name"] != "Beta" {
		t.Fatalf("search rows = %v", rows)
	}
	rows, _, err = admin.listRowsResult(ctx, listQuery{Columns: []string{"ID", "Name"}, Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || rows[0]["Name"] != "Beta" {
		t.Fatalf("ordered rows = %v", rows)
	}
}
