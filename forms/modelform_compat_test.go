package forms

import (
	"context"
	"net/url"
	"path/filepath"
	"testing"

	"github.com/rroblf01/foundry/v3/db/sqlite"
	"github.com/rroblf01/foundry/v3/orm"
)

type compatProfile struct {
	orm.Model
	Active bool           `foundry:"BooleanField"`
	Age    *int64         `foundry:"IntegerField,null,blank"`
	Home   string         `foundry:"URLField,blank,max_length=200"`
	Meta2  map[string]any `foundry:"JSONField,blank,null"`
}

func (compatProfile) Meta() orm.Meta { return orm.Meta{TableName: "compat_profiles"} }

func TestModelFormDjangoDefaults(t *testing.T) {
	_ = orm.TryRegister[compatProfile]()
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "profile.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	defer orm.SetDatabase(connection)()
	ctx := context.Background()
	if _, err := connection.Exec(ctx, `CREATE TABLE compat_profiles (id INTEGER PRIMARY KEY, active BOOLEAN NOT NULL, age INTEGER, home TEXT NOT NULL, meta2 TEXT)`); err != nil {
		t.Fatal(err)
	}
	save := func(model *compatProfile, values url.Values) {
		t.Helper()
		form, err := NewModelForm[compatProfile]()
		if err != nil {
			t.Fatal(err)
		}
		form.Bind(values)
		if err := form.Save(ctx, model); err != nil {
			t.Fatal(err)
		}
	}
	model := &compatProfile{}
	save(model, url.Values{"Age": {"30"}, "Home": {"https://example.com"}, "Meta2": {`{"k":"v"}`}})
	if model.Active || model.Age == nil || *model.Age != 30 || model.Home != "https://example.com" || model.Meta2["k"] != "v" {
		t.Fatalf("model = %+v", model)
	}
	save(model, url.Values{"Age": {""}, "Home": {""}, "Meta2": {""}, "Active": {"on"}})
	if !model.Active || model.Age != nil || model.Home != "" || model.Meta2 != nil {
		t.Fatalf("cleared model = %+v", model)
	}
}
