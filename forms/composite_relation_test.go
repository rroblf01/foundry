package forms

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3/db/sqlite"
	"github.com/rroblf01/foundry/v3/orm"
)

type formCompositeTenant struct {
	orm.Model
	Tenant string `foundry:"CharField,max_length=40"`
	Code   string `foundry:"CharField,max_length=40"`
	Name   string `foundry:"CharField,max_length=80"`
}

func (formCompositeTenant) Meta() orm.Meta {
	return orm.Meta{TableName: "form_cfk_tenants", PrimaryKey: []string{"Tenant", "Code"}}
}

type formCompositeChild struct {
	orm.Model
	Ref  orm.FK[formCompositeTenant] `foundry:"ForeignKey,on_delete=CASCADE"`
	Name string                      `foundry:"CharField,max_length=80"`
}

func (formCompositeChild) Meta() orm.Meta {
	return orm.Meta{TableName: "form_cfk_children"}
}

func init() {
	_ = orm.TryRegister[formCompositeTenant]()
	_ = orm.TryRegister[formCompositeChild]()
}

func TestModelFormCompositeForeignKeyChoicesAndSave(t *testing.T) {
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "form-cfk.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	restore := orm.SetDatabase(connection)
	defer restore()
	ctx := context.Background()
	for _, statement := range []string{
		`CREATE TABLE form_cfk_tenants (tenant TEXT NOT NULL, code TEXT NOT NULL, name TEXT NOT NULL, PRIMARY KEY (tenant, code))`,
		`CREATE TABLE form_cfk_children (id INTEGER PRIMARY KEY, ref_id TEXT NOT NULL, name TEXT NOT NULL)`,
	} {
		if _, err := connection.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	tenant := &formCompositeTenant{Tenant: "acme", Code: "a1", Name: "Acme One"}
	if err := orm.Create(ctx, tenant); err != nil {
		t.Fatal(err)
	}
	form, err := NewModelForm[formCompositeChild]()
	if err != nil {
		t.Fatal(err)
	}
	choices := form.Fields()[0].ModelOptions(ctx)
	if len(choices) != 1 || !strings.Contains(choices[0].Value, `"acme"`) || choices[0].Label != "Acme One" {
		t.Fatalf("composite choices = %+v", choices)
	}
	form.Bind(map[string][]string{"Ref": {choices[0].Value}, "Name": {"child"}})
	if !form.IsValid() {
		t.Fatalf("form errors = %+v", form.Errors())
	}
	child := &formCompositeChild{}
	if err := form.Save(ctx, child); err != nil {
		t.Fatal(err)
	}
	if len(child.Ref.Keys) != 2 || child.Ref.Keys[0] != "acme" || child.Ref.Keys[1] != "a1" {
		t.Fatalf("saved composite relation = %+v", child.Ref)
	}
	// SetInitialModel round-trips the encoded key into the initial choice.
	edit, err := NewModelForm[formCompositeChild]()
	if err != nil {
		t.Fatal(err)
	}
	if err := edit.SetInitialModel(ctx, child); err != nil {
		t.Fatal(err)
	}
	if initial := edit.Fields()[0].Initial; initial != choices[0].Value {
		t.Fatalf("initial composite key = %#v, want %q", initial, choices[0].Value)
	}
	// Invalid composite key becomes a validation error.
	bad, _ := NewModelForm[formCompositeChild]()
	bad.Bind(map[string][]string{"Ref": {`["acme","missing"]`}, "Name": {"bad"}})
	if bad.IsValid() {
		t.Fatal("invalid composite choice accepted")
	}
}
